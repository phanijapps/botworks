package providers

// Model-derived limits (intent-analyst-agent S1): the context window of
// a model comes from (1) the provider itself at refresh — Ollama's
// native /api/show reports `<family>.context_length`, one suffix match
// covers every family; (2) the model-metadata snapshot bound to the
// provider (shards/engine/modelsdev); (3) the residual table for the
// local families it cannot answer, plus the user-editable
// config/providers/model_limits.yaml keyed by model-id prefix — the
// operator's file outranks everything; (4) the 128,000 fallback. No
// model reports a separate output cap through these paths, so one
// number — the window — is the model's
// limit. providers.ResolveWindow is the single chain every consumer
// (the intent wrapper's seam, the settings derivation, the test
// endpoint) walks.

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"zbot/engine/einohand/lib/modelsdev"
)

// WindowSource names where a resolved context window came from.
type WindowSource string

const (
	// WindowOllama — discovered from the provider at refresh.
	WindowOllama WindowSource = "ollama"
	// WindowFile — the operator's model_limits.yaml entry.
	WindowFile WindowSource = "file"
	// WindowTable — the built-in, cited limits table.
	WindowTable WindowSource = "table"
	// WindowCatalog — the model-metadata snapshot, inside the configured
	// provider's binding (scope bound): the vendor's own declaration.
	WindowCatalog WindowSource = "catalog"
	// WindowCatalogMin — the snapshot's cross-vendor minimum (scope
	// cross): the smallest context any vendor publishes for this exact
	// id. Conservative and labelled so.
	WindowCatalogMin WindowSource = "catalog-min"
	// WindowFallback — nobody declares a window: the 128K default.
	WindowFallback WindowSource = "fallback"
)

// DefaultContextWindow is the window assumed when nothing declares one
// (operator decision 2026-12-01: 128K in / 64K out).
const DefaultContextWindow = 128000

// DefaultReserveTokens is the output reserve subtracted from every window
// to yield the input budget, unless a model_limits.yaml entry overrides it.
const DefaultReserveTokens = 64000

// MinInputTokens is the floor below which a resolved budget is a
// configuration error rather than a usable run: a window that cannot fit
// the reserve plus a real request must fail loudly, not clamp to 1.
const MinInputTokens = 8000

// FallbackContextWindow is kept as an alias for callers that predate the
// rename.
const FallbackContextWindow = DefaultContextWindow

// LimitsFileName is the user-editable table under config/providers/.
const LimitsFileName = "model_limits.yaml"

// LimitsStem is the reserved provider-file stem the table occupies
// (never a provider name).
const LimitsStem = "model_limits"

type limitEntry struct {
	prefix string // match: model id starts with prefix
	window int
	// reserve is the per-model output reserve, 0 = use the default. Only
	// file entries set it.
	reserve int
}

// builtinLimits is the residual built-in table (model-id prefix →
// window): local model families and embedding models the models.dev
// catalog does not publish, or cannot answer inside the run floor.
// Deliberately tiny — numbers are recorded only when verified. Every
// cloud row it used to hold — the glm-* table with one materially stale
// entry — is the catalog's now (shards/engine/modelsdev).
// TestResidualTableStaysLocal keeps a row here only while the catalog
// cannot resolve its id.
var builtinLimits = []limitEntry{
	{"qwen3.5:397b", 262144, 0}, // Qwen3.5-397B-A17B (Ollama id qwen3.5:397b-cloud): HF card 262,144 native
	{"gpt-oss", 131072, 0},      // gpt-oss-120b/20b: 131,072 context (OpenAI model card)
	{"llama3.1", 131072, 0},     // Llama 3.1: 128K context
	{"llama3.2", 131072, 0},     // Llama 3.2: 128K context
	{"qwen3:32b", 40960, 0},     // Ollama reports 40960 for the 32b tag specifically
	// Embedding models: tiny windows by design. nomic-embed-text IS in the
	// catalog (8,192, one vendor) — a cross match below the run floor, so
	// it is refused there and answered here.
	{"bge-large", 512, 0}, {"mxbai-embed-large", 512, 0}, {"nomic-embed-text", 2048, 0}, {"snowflake-arctic-embed", 512, 0},
}

// Limits is an immutable prefix → window table (longest match wins).
type Limits struct {
	entries []limitEntry
	// filePrefixes marks entries that came from model_limits.yaml, so
	// resolution can name the source ("file" vs "table").
	filePrefixes map[string]bool
}

// NewLimits merges entries into one table; later entries with the same
// prefix override earlier ones (file over built-in).
func NewLimits(builtin, file []limitEntry) *Limits {
	// A user's model_limits.yaml entry beats the built-in table even when a
	// built-in entry is MORE specific: an operator override of "glm-5.3*"
	// must take effect for glm-5.3-flash too. So file entries shadow every
	// built-in entry they are a prefix of.
	var kept []limitEntry
	for _, b := range builtin {
		shadowed := false
		for _, f := range file {
			if strings.HasPrefix(b.prefix, f.prefix) {
				shadowed = true
				break
			}
		}
		if !shadowed {
			kept = append(kept, b)
		}
	}
	entries := append([]limitEntry{}, file...)
	entries = append(entries, kept...)
	// Longest prefix first so the most specific match wins among equals.
	sort.Slice(entries, func(i, j int) bool {
		if len(entries[i].prefix) != len(entries[j].prefix) {
			return len(entries[i].prefix) > len(entries[j].prefix)
		}
		return entries[i].prefix < entries[j].prefix
	})
	fp := make(map[string]bool, len(file))
	for _, e := range file {
		fp[e.prefix] = true
	}
	return &Limits{entries: entries, filePrefixes: fp}
}

// lookupEntry finds the longest matching entry and reports whether it came
// from the operator's file.
func (l *Limits) lookupEntry(modelID string) (window, reserve int, fromFile bool) {
	if l == nil {
		return 0, 0, false
	}
	for _, e := range l.entries {
		if e.window > 0 && len(e.prefix) > 0 && len(modelID) >= len(e.prefix) && modelID[:len(e.prefix)] == e.prefix {
			return e.window, e.reserve, l.filePrefixes[e.prefix]
		}
	}
	return 0, 0, false
}

// BuiltinLimits returns the shipped table.
func BuiltinLimits() *Limits { return NewLimits(builtinLimits, nil) }

// Lookup resolves a model id against the table.
func (l *Limits) Lookup(modelID string) (int, bool) {
	w, _, _ := l.lookupEntry(modelID)
	return w, w > 0
}

// limitsFile is the on-disk shape (strict: unknown keys rejected).
// limitsFile is model_limits.yaml. Each model key maps either to a bare
// window (int) or to a structured entry with an optional output reserve:
//
//	models:
//	  "glm-5.3*": 1048576
//	  "qwen3:32b": {window: 40960, reserve_output: 8192}
type limitsFile struct {
	Models map[string]limitsValue `yaml:"models"`
}

type limitsValue struct {
	window        int
	reserveOutput int
}

func (v *limitsValue) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		var w int
		if err := node.Decode(&w); err != nil {
			return fmt.Errorf("model_limits: want an integer window or {window, reserve_output}: %w", err)
		}
		v.window = w
		return nil
	}
	var raw struct {
		Window        int `yaml:"window"`
		ReserveOutput int `yaml:"reserve_output"`
	}
	if err := node.Decode(&raw); err != nil {
		return err
	}
	if raw.Window <= 0 {
		return fmt.Errorf("model_limits: structured entry needs a positive window")
	}
	v.window, v.reserveOutput = raw.Window, raw.ReserveOutput
	return nil
}

// LoadLimitsFile reads config/providers/model_limits.yaml. An absent
// file is an empty table; a present file must decode strictly.
func LoadLimitsFile(dir string) ([]limitEntry, error) {
	raw, err := os.ReadFile(filepath.Join(dir, LimitsFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var f limitsFile
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	entries := make([]limitEntry, 0, len(f.Models))
	for pattern, v := range f.Models {
		// A trailing `*` is the documented glob form; both it and the
		// bare prefix match the same way.
		prefix := strings.TrimSuffix(pattern, "*")
		if prefix == "" || v.window <= 0 {
			continue
		}
		if v.reserveOutput < 0 {
			v.reserveOutput = 0
		}
		entries = append(entries, limitEntry{prefix: prefix, window: v.window, reserve: v.reserveOutput})
	}
	return entries, nil
}

// reloadLimitsLocked re-reads the limits table (hot-reloaded with the
// directory). A broken table keeps the last good one serving and is
// logged — unlike a broken provider file it never blocks the set.
func (s *Store) reloadLimitsLocked() {
	file, err := LoadLimitsFile(s.dir)
	if err != nil {
		log.Printf("providers: %s: %v (last good limits table serving)", LimitsFileName, err)
		return
	}
	s.limits.Store(NewLimits(builtinLimits, file))
}

// Limits returns the current model-limits table (never nil).
func (s *Store) Limits() *Limits {
	if l := s.limits.Load(); l != nil {
		return l
	}
	return BuiltinLimits()
}

// ResolveWindow walks the chain for one catalog model: file →
// discovered → catalog → table → catalog-min → fallback.
func ResolveWindow(m Model, limits *Limits) (int, WindowSource) {
	window, _, src := Resolve(m, limits)
	return window, src
}

// Resolve returns the model's window, the output reserve that applies to
// it, and where the window came from. The reserve is non-zero only when a
// file entry declared one; callers apply DefaultReserveTokens otherwise.
func Resolve(m Model, limits *Limits) (window, reserve int, src WindowSource) {
	// The operator's file is the first word on a model's window; the
	// provider's own report is next (it is the running model's metadata,
	// but a tag can under- or over-report and the operator may know
	// better); then the catalog vendor the provider is bound to declares;
	// then the residual table (a cited row for an exact id outranks a
	// cross-vendor minimum); then that minimum; then the default.
	if w, r, fromFile := limits.lookupEntry(m.ID); w > 0 && fromFile {
		return w, r, WindowFile
	}
	if m.ContextWindow > 0 {
		return m.ContextWindow, 0, WindowOllama
	}
	if m.CatalogScope == modelsdev.ScopeBound && m.CatalogContext > 0 {
		return m.CatalogContext, 0, WindowCatalog
	}
	if w, r, _ := limits.lookupEntry(m.ID); w > 0 {
		return w, r, WindowTable
	}
	if m.CatalogScope == modelsdev.ScopeCross && m.CatalogContextMin > 0 {
		return m.CatalogContextMin, 0, WindowCatalogMin
	}
	return DefaultContextWindow, 0, WindowFallback
}

// WriteLimitsFile writes a model_limits.yaml for tests and tooling. Each
// entry becomes a structured model key; reserve 0 omits the reserve.
func WriteLimitsFile(dir string, entries map[string]LimitEntry) error {
	var b strings.Builder
	b.WriteString("models:\n")
	for pattern, e := range entries {
		if e.Reserve > 0 {
			fmt.Fprintf(&b, "  %q: {window: %d, reserve_output: %d}\n", pattern, e.Window, e.Reserve)
		} else {
			fmt.Fprintf(&b, "  %q: %d\n", pattern, e.Window)
		}
	}
	return os.WriteFile(filepath.Join(dir, LimitsFileName), []byte(b.String()), 0o644)
}

// LimitEntry is one model_limits.yaml entry: a window and an optional reserve.
type LimitEntry struct {
	Window  int
	Reserve int
}
