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
	"sync"
	"time"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// Session is one finished conversation offered to the distiller.
type Session struct {
	ID          string
	ExecutionID string
	// Realm is the namespace this session's memory lands in (R1): the
	// source derives it from the session's ward (domain.RealmForWard);
	// empty means the user's own model.
	Realm    domain.MemoryRealm
	Messages []SessionMessage // newest-last
	// Finished reports whether the session is idle long enough to
	// distill (activity-based; no explicit ended notion).
	Finished bool
}

// SessionMessage is one turn of the transcript.
type SessionMessage struct {
	Role    string // "user" | "assistant" | "tool"
	Content string
	// Seq is the store's message sequence, rendered beside the message as
	// `[seq]` so the model can cite it (knowledge-graph A6) — 0 = unknown.
	Seq int64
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
	// Distilled is one session's marker as it is NOW (marked, attempts, dead).
	Distilled(ctx context.Context, sessionID string) (bool, int, bool, error)
	// MarkDistillationFailure is MarkDistilled with WHY (A3).
	MarkDistillationFailure(ctx context.Context, sessionID string, attempts int, deadLetter bool, reason, errorCode string) error
	DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error)
}

// SessionSource lists the sessions the distiller may still work on (kernel
// store adapter in cmd): the newest `limit` finished sessions that `skip`
// does not rule out. The distiller passes the terminal markers (a success
// or a dead-letter), so a burst of sessions cannot push an unprocessed one
// out of the window (A5) — the source looks past the skipped ones.
type SessionSource interface {
	FinishedSessions(ctx context.Context, limit int, skip func(sessionID string) bool) ([]Session, error)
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

	kick     chan struct{} // one buffered nudge: a re-queue fires the pass early (A4)
	kickMu   sync.Mutex    // guards lastKick
	lastKick time.Time     // the floor between nudges
	passMu   sync.Mutex    // guards last
	last     *PassSummary  // the last cycle's summary, in memory only
}

// PassSummary is one selection→extract→write→mark cycle's tally.
type PassSummary struct {
	At        time.Time
	Distilled int
	Failed    int
	Dead      int
}

// kickFloor bounds how often a nudge can fire a pass.
const kickFloor = time.Minute

// New builds the worker (wired by daemon/boot; Run starts the loop).
func New(c Alaya, src SessionSource, llm LLMCaller, settings SettingsReader, log func(string, ...any)) *Distiller {
	if log == nil {
		log = func(string, ...any) {}
	}
	return &Distiller{alaya: c, source: src, llm: llm, settings: settings, log: log,
		interval: 5 * time.Minute, attempts: 3, kick: make(chan struct{}, 1)}
}

// Kick wakes the worker for a pass now instead of at the next tick (the
// operator's re-queue, A4). It reports whether the worker was woken: a
// nudge within kickFloor of the last one is absorbed — the next tick picks
// the work up regardless.
func (d *Distiller) Kick() bool {
	d.kickMu.Lock()
	if time.Since(d.lastKick) < kickFloor {
		d.kickMu.Unlock()
		return false
	}
	d.lastKick = time.Now()
	d.kickMu.Unlock()
	select {
	case d.kick <- struct{}{}:
	default: // a nudge is already waiting
	}
	return true
}

// LastPass reports the last cycle's summary; false until one has run
// since the worker started (in memory only — a restart forgets it).
func (d *Distiller) LastPass() (PassSummary, bool) {
	d.passMu.Lock()
	defer d.passMu.Unlock()
	if d.last == nil {
		return PassSummary{}, false
	}
	return *d.last, true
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
		case <-d.kick:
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
	markers, err := d.alaya.DistillationMarkers(ctx)
	if err != nil {
		d.log("distiller: markers: %v", err)
		return
	}
	dead := 0 // the dead-lettered markers the source skipped on its way in
	sessions, err := d.source.FinishedSessions(ctx, 50, func(id string) bool {
		m, ok := markers[id]
		if !ok {
			return false
		}
		if m.DeadLetter {
			dead++
			return true // dead-lettered: terminal
		}
		return m.Attempts == 0 // successfully distilled: terminal
		// attempts > 0 but not dead: retryable — the source keeps it, distillOne carries the count
	})
	if err != nil {
		d.log("distiller: sessions: %v", err)
		return
	}
	distilled, failed := 0, 0
	for _, sess := range sessions {
		if !sess.Finished {
			continue // still active (not idle long enough)
		}
		if err := d.distillOne(ctx, sess, settings, markers); err != nil {
			if errors.Is(err, errTerminal) { // finished or given up on after the snapshot: no completion, not a failure
				d.log("distiller: session %s: skipped — %v", sess.ID, err)
				continue
			}
			failed++
			d.log("distiller: session %s: %v", sess.ID, err)
			continue
		}
		distilled++
	}
	d.passMu.Lock()
	d.last = &PassSummary{At: time.Now(), Distilled: distilled, Failed: failed, Dead: dead}
	d.passMu.Unlock()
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
	// The marker as it is NOW, not as the pass's snapshot had it. A session alaya
	// finished (or gave up on) after the snapshot must not pay an extraction — and
	// the line below is what makes the next disagreement name its two states.
	if marked, live, dead, err := d.alaya.Distilled(ctx, sess.ID); err == nil && marked && (live == 0 || dead) {
		return fmt.Errorf("%w: session %s (snapshot attempts=%d, live attempts=%d dead=%v)", errTerminal, sess.ID, attempts, live, dead)
	}
	snapshot, err := d.alaya.OntologySnapshot(ctx)
	if err != nil {
		return fmt.Errorf("ontology snapshot: %w", err)
	}
	prompt := ComposePrompt(settings.Prompt, snapshot)
	transcript := renderTranscript(sess.Messages, 200)
	out, err := d.extract(ctx, settings, prompt, transcript)
	if err != nil {
		var pe *ParseError
		if errors.As(err, &pe) { // ONE corrective completion for a reply that is not the JSON object (A2)
			out, err = d.extract(ctx, settings, prompt, parseCorrection(pe)+"\n\n"+transcript)
			if err == nil {
				d.log("distiller: session %s: read after one parse correction", sess.ID)
			}
		}
		if err != nil {
			return d.failAttempt(ctx, sess, attempts, err)
		}
	}
	for _, n := range out.notes { // every coercion and drop the lenient decode made (A1)
		d.log("distiller: session %s: %s", sess.ID, n)
	}
	host := domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: sess.ID, ExecutionID: sess.ExecutionID, AgentID: "distiller", Realm: sess.Realm}
	x := out.toExtraction(sess)
	applied, err := d.alaya.ApplyDistillation(ctx, sess.ID, x, host)
	if err == nil {
		d.logBatch(sess.ID, applied)
	}
	if alreadyDistilled(err) {
		return d.distilledAlready(ctx, sess.ID, attempts)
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
		if alreadyDistilled(err) {
			return d.distilledAlready(ctx, sess.ID, attempts)
		}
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

// alreadyDistilled reports alaya's conflict for a session it already holds a
// distillation for — the ONLY conflict the apply path raises. Its marker says
// done, whatever the pass's snapshot said when it began. The work IS done:
// the session is counted as distilled and never as an attempt, because an
// attempt here writes a retry marker over a done one and dead-letters a
// finished session (live: `attempt 1: session … is already distilled`).
func alreadyDistilled(err error) bool {
	var ce *domain.AlayaError
	return errors.As(err, &ce) && ce.Code == domain.ErrConflict
}

// distilledAlready is the pass's verdict for that conflict: success, said so —
// with the snapshot's view beside alaya's, so a recurring disagreement shows
// its two states in the log instead of costing a forensic pass.
func (d *Distiller) distilledAlready(ctx context.Context, session string, snapshotAttempts int) error {
	_, live, dead, err := d.alaya.Distilled(ctx, session) // a failed read is reported, never hidden behind the count
	if err != nil {
		d.log("distiller: session %s: already distilled (snapshot attempts=%d; live marker unreadable: %v)", session, snapshotAttempts, err)
		return nil
	}
	d.log("distiller: session %s: already distilled — counted as distilled, no attempt (snapshot attempts=%d, live attempts=%d dead=%v)", session, snapshotAttempts, live, dead)
	return nil
}

// errTerminal is distillOne's word for "this session was finished (or given
// up on) between the pass's snapshot and now": neither distilled nor failed.
var errTerminal = errors.New("terminal at extraction time")

// failAttempt counts the attempt and records WHY (A3); the limit
// dead-letters the session.
func (d *Distiller) failAttempt(ctx context.Context, sess Session, attempts int, err error) error {
	attempts++
	code := ""
	var ce *domain.AlayaError
	if errors.As(err, &ce) {
		code = string(ce.Code)
	}
	if attempts >= d.attempts {
		if merr := d.alaya.MarkDistillationFailure(ctx, sess.ID, attempts, true, err.Error(), code); merr != nil {
			return errors.Join(fmt.Errorf("dead-letter marker: %w", merr), err)
		}
		return fmt.Errorf("dead-lettered after %d attempts: %w", attempts, err)
	}
	if merr := d.alaya.MarkDistillationFailure(ctx, sess.ID, attempts, false, err.Error(), code); merr != nil {
		// An attempt that is not recorded is retried from the same count next
		// pass — never silently (the original discarded this error).
		return errors.Join(fmt.Errorf("attempt %d: %w", attempts, err), fmt.Errorf("attempt marker: %w", merr))
	}
	return fmt.Errorf("attempt %d: %w", attempts, err)
}

// parseCorrection is the completion that follows a reply the parser could
// not read as the JSON object (A2): what was wrong, at which path, and
// what is required — the transcript follows it.
func parseCorrection(pe *ParseError) string {
	return "CORRECTION: your previous reply could not be read as the required JSON object (" + pe.Path + ": " + pe.Msg +
		"). Return ONLY one valid JSON object with EXACTLY the four top-level arrays — observations, entities, relationships, proposed_types — " +
		"each an array of objects; every observation's content is a string. Return the COMPLETE object for the transcript below."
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
