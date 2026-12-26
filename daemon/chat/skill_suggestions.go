package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/skills"
)

// Skill suggestions: the operator's two decisions — whether skills are
// offered to the model at all, and whether a local decision model re-ranks
// them (U2). The daemon-owned ~/.zbot/config/skills.json, read on every send
// and applied without a restart; written only through its route.

// SkillSuggestionsFile is the daemon-owned file the decisions live in.
const SkillSuggestionsFile = "skills.json"

// SkillSuggestionsSettings is the operator's decisions. A missing file means
// the zero value's defaults: suggestions on, the built-in ranker alone.
type SkillSuggestionsSettings struct {
	Enabled       bool
	DecisionModel string // "provider/model", served on this device; "" = no decision model
}

// The decision model's status, as the route reports it. Probed when the
// settings are read or saved — never on the send path, which simply falls
// back to the built-in ranker.
const (
	SuggestionStatusOff          = "off"           // suggestions off, or ranking off
	SuggestionStatusNoModel      = "no_model"      // ranking on, no model chosen
	SuggestionStatusNotReachable = "not_reachable" // the endpoint that should serve it does not answer
	SuggestionStatusNotInstalled = "not_installed" // the endpoint answers, and does not have the model
	SuggestionStatusNotLocal     = "not_local"     // a saved model whose provider is no longer on this device
	SuggestionStatusReady        = "ready"
)

type skillSuggestionsDoc struct {
	Enabled       *bool  `json:"enabled,omitempty"`
	DecisionModel string `json:"decision_model,omitempty"`
}

// SkillSuggester is the operator's skill suggestions as the chat keeps them:
// the daemon-owned file, read on every send and written by the route, and a
// decision model resolved to a ranker on this device. It is what the server's
// route and the composer share.
type SkillSuggester struct {
	path           string
	providerLookup func(string) (providers.Provider, error)
	lastWarm       atomic.Value // the time the last warm-up was asked for
}

// warmEvery bounds how often a failing ranker is warmed: a send that found
// the model cold asks for it once, and the next send does not ask again
// within the minute.
const warmEvery = time.Minute

// NewSkillSuggester reads and writes the decisions under the daemon's home,
// resolving a decision model through the providers.
func NewSkillSuggester(home string, providerLookup func(string) (providers.Provider, error)) *SkillSuggester {
	return &SkillSuggester{path: filepath.Join(home, "config", SkillSuggestionsFile), providerLookup: providerLookup}
}

// Offer is the proposer's decision for one message, as the operator decided
// it: none when suggestions are off; the built-in ranker's alone (tier 1)
// with no decision model, or when the model cannot be resolved; the decision
// model's re-ranking (tier 2) otherwise — and the built-in order again
// whenever the model fails or is too slow. Decided before the person's row
// is stored, so the row is born remembering it.
func (s *SkillSuggester) Offer(ctx context.Context, entries []registry.SkillEntry, message string) ([]skills.Suggestion, int) {
	return s.OfferFromRows(ctx, func() []registry.SkillEntry { return entries }, message)
}

// OfferFromRows reads the settings once and scans the live roster only
// when suggestions are enabled. Explicit picks and search stay independent.
func (s *SkillSuggester) OfferFromRows(ctx context.Context, rows func() []registry.SkillEntry, message string) ([]skills.Suggestion, int) {
	settings, err := s.Current()
	if err != nil { // answered as the defaults; said here, so a silent file is never a mystery
		log.Printf("chat: skill suggestions could not be read, using the defaults: %v", err)
	}
	if !settings.Enabled || ctx.Err() != nil {
		return nil, 0
	}
	entries := rows()
	plain := func() ([]skills.Suggestion, int) { return skills.Propose(entries, message), 1 }
	if settings.DecisionModel == "" {
		return plain()
	}
	ranker, err := s.Resolve(settings.DecisionModel)
	if err != nil {
		return plain()
	}
	found, ranked, err := skills.ProposeRanked(ctx, entries, message, ranker)
	if err != nil {
		s.warmSoon(ctx, ranker) // the model was cold, or not answering: give it the time a send cannot
	}
	if !ranked {
		return plain()
	}
	return found, 2
}

// warmSoon loads the ranker's model in the background, at most once a
// warmEvery. A send gives the ranker its 1.5 s and then lets go — and Ollama
// drops a load with the connection that asked for it (measured: a call
// abandoned at 1.5 s leaves the model unloaded, a patient one loads it in
// 25 s) — so the load is asked for where there is patience for it, and no
// send waits on it.
func (s *SkillSuggester) warmSoon(ctx context.Context, ranker skills.Ranker) {
	warmer, ok := ranker.(interface{ Warm(context.Context) error })
	if !ok {
		return
	}
	now := time.Now()
	if last, _ := s.lastWarm.Load().(time.Time); !last.IsZero() && now.Sub(last) < warmEvery {
		return
	}
	s.lastWarm.Store(now)
	go func() { // the send's context, detached from its cancellation: the send is over, the load is not
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), skills.WarmTimeout)
		defer cancel()
		if err := warmer.Warm(ctx); err != nil {
			log.Printf("chat: the decision model could not be warmed: %v", err)
		}
	}()
}

// Warm loads the configured decision model now, for a caller at startup, so
// the first message does not find it cold. Nothing to do — and no error —
// with suggestions off or no model chosen.
func (s *SkillSuggester) Warm(ctx context.Context) error {
	settings, err := s.Current()
	if err != nil || !settings.Enabled || settings.DecisionModel == "" {
		return err
	}
	ranker, err := s.Resolve(settings.DecisionModel)
	if err != nil {
		return err
	}
	warmer, ok := ranker.(interface{ Warm(context.Context) error })
	if !ok {
		return nil
	}
	s.lastWarm.Store(time.Now())
	return warmer.Warm(ctx)
}

// Current reads the file as it is now — on every send, so a change applies
// with no restart and nothing cached goes stale. A file that cannot be read
// is an error, and is answered as the defaults: a broken file never
// silences a send.
func (s *SkillSuggester) Current() (SkillSuggestionsSettings, error) {
	settings := SkillSuggestionsSettings{Enabled: true}
	raw, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	if err != nil {
		return settings, fmt.Errorf("skill suggestions: read: %w", err)
	}
	var doc skillSuggestionsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return settings, fmt.Errorf("skill suggestions: %s: %w", s.path, err)
	}
	if doc.Enabled != nil {
		settings.Enabled = *doc.Enabled
	}
	settings.DecisionModel = strings.TrimSpace(doc.DecisionModel)
	return settings, nil
}

// Save writes both decisions, atomically: a temp file and a rename, so a
// send never reads a torn document.
func (s *SkillSuggester) Save(settings SkillSuggestionsSettings) error {
	raw, err := json.MarshalIndent(skillSuggestionsDoc{Enabled: &settings.Enabled, DecisionModel: settings.DecisionModel}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("skill suggestions: mkdir: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return fmt.Errorf("skill suggestions: write: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("skill suggestions: rename: %w", err)
	}
	return nil
}

// ErrNotLocal is the refusal a decision model off this device gets.
var ErrNotLocal = errors.New("the decision model must be served on this device, because it reads your messages: choose a model of a provider whose address is local")

// Resolve splits `provider/model`, finds the provider, and refuses one whose
// base URL is not loopback.
func (s *SkillSuggester) Resolve(decisionModel string) (skills.Ranker, error) {
	provider, model, ok := strings.Cut(strings.TrimSpace(decisionModel), "/")
	if !ok || provider == "" || model == "" {
		return nil, fmt.Errorf("skill suggestions: %q is not a model of a provider, as provider/model", decisionModel)
	}
	p, err := s.providerLookup(provider)
	if err != nil {
		return nil, fmt.Errorf("skill suggestions: the decision model's provider: %w", err)
	}
	if !IsLoopbackURL(p.BaseURL) {
		return nil, fmt.Errorf("%w (%s is at %s)", ErrNotLocal, provider, p.BaseURL)
	}
	return &skills.Systemone{BaseURL: p.BaseURL, Model: model, Client: skills.RankerClient(skills.RankTimeout)}, nil
}

// IsLoopbackURL says whether a URL's host is this machine: localhost or a
// loopback address, in any of a URL's spellings. An address on the local
// network is another machine, and does not count.
func IsLoopbackURL(raw string) bool {
	host := strings.TrimSpace(raw)
	if u, err := url.Parse(host); err == nil && u.Host != "" {
		host = u.Hostname() // a URL: userinfo, port and brackets already dropped
	} else {
		if i := strings.IndexAny(host, "/?"); i >= 0 {
			host = host[:i] // a bare host[:port][/path], with no scheme
		}
		if i := strings.LastIndex(host, "@"); i >= 0 {
			host = host[i+1:] // userinfo before a bare host is not the host
		}
		if strings.HasPrefix(host, "[") {
			host = strings.TrimSuffix(host, "]")
		} else if i := strings.LastIndex(host, ":"); i >= 0 {
			host = host[:i]
		}
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Status is the decision model's, for the settings given.
func (s *SkillSuggester) Status(ctx context.Context, settings SkillSuggestionsSettings) string {
	if !settings.Enabled || settings.DecisionModel == "" {
		if settings.Enabled {
			return SuggestionStatusNoModel
		}
		return SuggestionStatusOff
	}
	ranker, err := s.Resolve(settings.DecisionModel)
	if err != nil {
		if errors.Is(err, ErrNotLocal) {
			return SuggestionStatusNotLocal // said by name: the card tells the operator to choose again
		}
		return SuggestionStatusNotReachable
	}
	local, ok := ranker.(*skills.Systemone)
	if !ok {
		return SuggestionStatusReady
	}
	// the endpoint's own list of models: one small GET, a short patience
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probe, http.MethodGet, skills.OllamaRoot(local.BaseURL)+"/api/tags", nil) // the root: a provider file may carry the `/v1`
	if err != nil {
		return SuggestionStatusNotReachable
	}
	res, err := skills.RankerClient(3 * time.Second).Do(req) // the same pinned client: no redirect, no proxy
	if err != nil {
		return SuggestionStatusNotReachable
	}
	defer res.Body.Close() //nolint:errcheck // read-only
	if res.StatusCode != http.StatusOK {
		return SuggestionStatusNotReachable
	}
	var tags struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if json.NewDecoder(res.Body).Decode(&tags) != nil {
		return SuggestionStatusNotReachable
	}
	want := modelID(local.Model)
	for _, m := range tags.Models {
		if modelID(m.Name) == want {
			return SuggestionStatusReady
		}
	}
	return SuggestionStatusNotInstalled
}

// modelID is a model's name without its tag: `x:latest` is `x`.
func modelID(name string) string {
	id, _, _ := strings.Cut(name, ":")
	return id
}
