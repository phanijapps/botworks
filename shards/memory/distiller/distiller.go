// Package distiller closes the evolution loop's write path: finished
// sessions from the conversation store are distilled (LLM extraction
// through the provider plane) into alaya through the trusted seam —
// source: distiller, transcripts never persisted, re-runs idempotent.
//
// Boundaries (the root AGENTS.md): a plugin-zone
// composition component — imports kernel seams (store reads, eventbus,
// providers, config paths) AND the alaya public surface; nothing
// imports it but the composition root. alaya never imports the store; the store
// never imports alaya; the loop closes here.
//
// knowledge-ontology: the extraction is typed against the ontology —
// the prompt carries the registry, the model reuses or proposes types,
// an undeclared label gets ONE correction completion before the attempt
// fails, and the whole session commits through ApplyDistillation in one
// transaction.
package distiller

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// Session is one finished conversation offered to the distiller.
type Session struct {
	ID          string
	ExecutionID string
	Messages    []SessionMessage // newest-last
	// Finished reports whether the session is idle long enough to
	// distill (activity-based; no explicit ended notion).
	Finished bool
}

// SessionMessage is one turn of the transcript.
type SessionMessage struct {
	Role    string // "user" | "assistant" | "tool"
	Content string
}

// LLMCaller performs one completion (provider plane adapter).
type LLMCaller interface {
	Complete(ctx context.Context, provider, model, systemPrompt, userPrompt string) (string, error)
}

// Alaya is the alaya surface the distiller needs (subset of the
// public System — keeps the dependency explicit).
type Alaya interface {
	// OntologySnapshot is the registry as the prompt sees it.
	OntologySnapshot(ctx context.Context) (alaya.OntologySnapshot, error)
	// ApplyDistillation validates and commits one session's extraction
	// in one transaction; an undeclared type is a *domain.UndeclaredTypes
	// before any write.
	ApplyDistillation(ctx context.Context, session string, x alaya.DistillationExtraction, host domain.AlayaHostContext) (domain.DistillationOutcome, error)
	MarkDistilled(ctx context.Context, sessionID string, attempts int, deadLetter bool) error
	DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error)
}

// SessionSource lists finished sessions for distillation (kernel store
// adapter in cmd).
type SessionSource interface {
	FinishedSessions(ctx context.Context, limit int) ([]Session, error)
}

// Settings are the live distillation settings (Settings → Advanced).
type Settings struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Prompt   string `json:"prompt,omitempty"`
}

// SettingsReader returns the current settings each pass.
type SettingsReader interface {
	Read(ctx context.Context) (Settings, error)
}

// FileSettings reads the daemon-managed distillation.json each pass;
// prompt resolution: json prompt > distillation-prompt.md > embedded.
// The resolved prompt is the USER's part; the server-owned output
// contract and the registry snapshot are appended by ComposePrompt.
type FileSettings struct {
	Dir string // config dir
}

func (f *FileSettings) Read(ctx context.Context) (Settings, error) {
	s := Settings{}
	raw, err := os.ReadFile(filepath.Join(f.Dir, "distillation.json"))
	if err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	if strings.TrimSpace(s.Prompt) == "" {
		if b, err := os.ReadFile(filepath.Join(f.Dir, "distillation-prompt.md")); err == nil {
			s.Prompt = string(b)
		}
	}
	if strings.TrimSpace(s.Prompt) == "" {
		s.Prompt = DefaultPrompt()
	}
	return s, nil
}

// Distiller is the serial background worker.
type Distiller struct {
	alaya    Alaya
	source   SessionSource
	llm      LLMCaller
	settings SettingsReader
	log      func(format string, args ...any)
	interval time.Duration
	attempts int
}

// New builds the worker (wired by daemon/boot; Run starts the loop).
func New(c Alaya, src SessionSource, llm LLMCaller, settings SettingsReader, log func(string, ...any)) *Distiller {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &Distiller{alaya: c, source: src, llm: llm, settings: settings, log: log,
		interval: 5 * time.Minute, attempts: 3}
}

// Run loops until ctx is cancelled.
func (d *Distiller) Run(ctx context.Context) {
	t := time.NewTicker(d.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			d.Pass(ctx)
		}
	}
}

// idleThreshold is how long a session must be quiet before it counts
// as "finished" (no explicit ended notion exists on the sessions
// table; activity-based filtering is the honest v1).
var idleThreshold = 10 * time.Minute

// IdleThreshold reports the activity-based "finished" cutoff.
func IdleThreshold() time.Duration { return idleThreshold }

// Pass runs one selection→extract→write→mark cycle.
func (d *Distiller) Pass(ctx context.Context) {
	settings, err := d.settings.Read(ctx)
	if err != nil {
		d.log("distiller: settings: %v", err)
		return
	}
	if settings.Provider == "" || settings.Model == "" {
		d.log("distiller: no provider/model configured; skipping pass")
		return
	}
	sessions, err := d.source.FinishedSessions(ctx, 50)
	if err != nil {
		d.log("distiller: sessions: %v", err)
		return
	}
	markers, err := d.alaya.DistillationMarkers(ctx)
	if err != nil {
		d.log("distiller: markers: %v", err)
		return
	}
	distilled, failed, dead := 0, 0, 0
	for _, sess := range sessions {
		if !sess.Finished {
			continue // still active (not idle long enough)
		}
		if m, ok := markers[sess.ID]; ok {
			if m.DeadLetter {
				dead++
				continue // dead-lettered
			}
			if m.Attempts == 0 {
				continue // successfully distilled
			}
			// attempts > 0 but not dead: retry (distillOne carries the count)
		}
		if err := d.distillOne(ctx, sess, settings, markers); err != nil {
			failed++
			d.log("distiller: session %s: %v", sess.ID, err)
			continue
		}
		distilled++
	}
	d.log("distiller: pass complete: %d distilled, %d failed, %d dead-lettered", distilled, failed, dead)
}

// distillOne extracts and commits one session. The extraction may be
// corrected ONCE for undeclared types; a second refusal fails the
// attempt naming the labels. The success marker is written INSIDE
// ApplyDistillation's transaction; failures count attempts and
// dead-letter at the limit.
func (d *Distiller) distillOne(ctx context.Context, sess Session, settings Settings, markers map[string]domain.DistillationMarker) error {
	attempts := 0
	if m, ok := markers[sess.ID]; ok {
		attempts = m.Attempts
	}
	snapshot, err := d.alaya.OntologySnapshot(ctx)
	if err != nil {
		return fmt.Errorf("ontology snapshot: %w", err)
	}
	prompt := ComposePrompt(settings.Prompt, snapshot)
	transcript := renderTranscript(sess.Messages, 200)
	out, err := d.extract(ctx, settings, prompt, transcript)
	if err != nil {
		return d.failAttempt(ctx, sess, attempts, err)
	}
	host := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: sess.ID, ExecutionID: sess.ExecutionID, AgentID: "distiller"}
	x := out.toExtraction(sess)
	applied, err := d.alaya.ApplyDistillation(ctx, sess.ID, x, host)
	if err == nil {
		d.logBatch(sess.ID, applied)
	}
	var undeclared *domain.UndeclaredTypes
	var applied2 domain.DistillationOutcome
	if errors.As(err, &undeclared) {
		// one correction completion within this attempt: the labels, the choices
		out, err = d.extract(ctx, settings, prompt, correctionInstruction(undeclared)+"\n\n"+transcript)
		if err != nil {
			return d.failAttempt(ctx, sess, attempts, err)
		}
		applied2, err = d.alaya.ApplyDistillation(ctx, sess.ID, out.toExtraction(sess), host)
		if err != nil {
			return d.failAttempt(ctx, sess, attempts, err)
		}
		if err == nil {
			d.log("distiller: session %s: committed after one correction", sess.ID)
			d.logBatch(sess.ID, applied2)
		}
		return nil
	}
	if err != nil {
		return d.failAttempt(ctx, sess, attempts, err)
	}
	return nil
}

// logBatch reports what the batch decided beyond its writes: refused,
// capped and skipped items are logged, never silent.
func (d *Distiller) logBatch(session string, out domain.DistillationOutcome) {
	for _, line := range out.Proposals {
		d.log("distiller: session %s: %s", session, line)
	}
	if out.Votes > 0 {
		d.log("distiller: session %s: %d proposal vote(s), %d type(s) promoted", session, out.Votes, len(out.Accepted))
	}
}

// failAttempt counts the attempt; the limit dead-letters the session.
func (d *Distiller) failAttempt(ctx context.Context, sess Session, attempts int, err error) error {
	attempts++
	if attempts >= d.attempts {
		if merr := d.alaya.MarkDistilled(ctx, sess.ID, attempts, true); merr != nil {
			return errors.Join(fmt.Errorf("dead-letter marker: %w", merr), err)
		}
		return fmt.Errorf("dead-lettered after %d attempts: %w", attempts, err)
	}
	_ = d.alaya.MarkDistilled(ctx, sess.ID, attempts, false)
	return fmt.Errorf("attempt %d: %w", attempts, err)
}

// correctionInstruction is the second completion's instruction: what
// was wrong and what is allowed — the transcript follows it.
// correctionInstruction names BOTH label sets (distill-relations D-R2a):
// the entity types and the verbs that are not accepted — a retired verb
// says so ("the user can accept it again") — with the accepted choices.
func correctionInstruction(u *domain.UndeclaredTypes) string {
	b := strings.Builder{}
	b.WriteString("CORRECTION: your previous extraction used types that are not in the ontology.")
	if len(u.Names) > 0 {
		b.WriteString(" Entity types: " + strings.Join(u.Names, ", ") + ". Use one of the accepted entity types instead (" + strings.Join(u.Accepted, ", ") +
			"), or propose the type in proposed_types with a definition and an accepted parent, and use that proposed name consistently.")
	}
	if len(u.Relations) > 0 || len(u.Retired) > 0 {
		b.WriteString(" Relation types (verbs): " + strings.Join(append(append([]string(nil), u.Relations...), u.Retired...), ", ") + ".")
		if len(u.Relations) > 0 {
			b.WriteString(" Use one of the accepted relation types instead (" + strings.Join(u.AcceptedRelations, ", ") +
				") or propose it in proposed_types with kind \"relation\", a definition and an accepted relation parent.")
		}
		if len(u.Retired) > 0 {
			b.WriteString(" RETIRED verbs (" + strings.Join(u.Retired, ", ") + ") are refused until the user accepts them again — drop or retype those relationships.")
		}
	}
	b.WriteString(" Return the COMPLETE corrected JSON object for the transcript below.")
	return b.String()
}
