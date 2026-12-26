// Package uiprefs owns the shell's preferences: the daemon-side half of
// ui-preferences. config/ui.yaml under the user's home holds the layout and
// appearance the user chose (the PREFERRED state the shell sends; never a
// measured width); config/ui.epoch holds the write-order reservation
// counter (one integer). The contract (UiPreferences) is the source of
// truth for the document's shape; this package mirrors it as a plain
// struct with the same snake_case keys so the YAML a human reads matches
// the API, validates what it stores, orders overlapping writes without a
// clock, and writes atomically so a crash never leaves a half file. A GET
// never rewrites the document — only the counter file.
package uiprefs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Vocabularies — the contract's enums (contracts/openapi.yaml
// UiPreferences). Validate rejects anything else with the field's name.
var (
	leftModes       = set("expanded", "rail", "hidden")
	leftLastShown   = set("expanded", "rail")
	rightModes      = set("docked", "closed")
	rightTabs       = set("work", "context", "outputs")
	sessionID       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	schemes         = set("system", "light", "dark")
	fontSizes       = set("small", "default", "large", "extra-large")
	leftWidthRange  = [2]int{200, 480}
	rightWidthRange = [2]int{255, 560}
	themeSlug       = regexp.MustCompile(`^[a-z][a-z0-9-]{0,40}$`)
)

func set(values ...string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// Layout mirrors UiPreferences.layout (nil = absent = the shell's default).
type Layout struct {
	LeftMode                 *string                    `yaml:"left_mode,omitempty" json:"left_mode,omitempty"`
	LeftWidth                *int                       `yaml:"left_width,omitempty" json:"left_width,omitempty"`
	LeftLastShown            *string                    `yaml:"left_last_shown,omitempty" json:"left_last_shown,omitempty"`
	RightMode                *string                    `yaml:"right_mode,omitempty" json:"right_mode,omitempty"`
	RightWidth               *int                       `yaml:"right_width,omitempty" json:"right_width,omitempty"`
	RightTab                 *string                    `yaml:"right_tab,omitempty" json:"right_tab,omitempty"`
	PinnedSessions           *[]string                  `yaml:"pinned_sessions,omitempty" json:"pinned_sessions,omitempty"`
	ChatModelPreferences     *[]ChatModelPreference     `yaml:"chat_model_preferences,omitempty" json:"chat_model_preferences,omitempty"`
	ChatReasoningPreferences *[]ChatReasoningPreference `yaml:"chat_reasoning_preferences,omitempty" json:"chat_reasoning_preferences,omitempty"`
	RecentChatModels         *[]string                  `yaml:"recent_chat_models,omitempty" json:"recent_chat_models,omitempty"`
}

// ChatModelPreference persists an explicit model for one conversation.
type ChatModelPreference struct {
	SessionId string `yaml:"session_id" json:"session_id"`
	Model     string `yaml:"model" json:"model"`
}

func validateModelPreferences(entries []ChatModelPreference) error {
	if len(entries) > 100 {
		return fmt.Errorf("layout.chat_model_preferences: at most 100 choices")
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		provider, id, ok := strings.Cut(entry.Model, "/")
		validModel := entry.Model == "" || (ok && sessionID.MatchString(provider) && id != "" &&
			utf8.RuneCountInString(entry.Model) <= 384 && strings.TrimSpace(entry.Model) == entry.Model &&
			strings.IndexFunc(entry.Model, unicode.IsControl) < 0)
		if !sessionID.MatchString(entry.SessionId) || !validModel || seen[entry.SessionId] {
			return fmt.Errorf("layout.chat_model_preferences: invalid or duplicate choice")
		}
		seen[entry.SessionId] = true
	}
	return nil
}

// ChatReasoningPreference is one conversation-model choice owned by the shell.
type ChatReasoningPreference struct {
	SessionId string `yaml:"session_id" json:"session_id"`
	Model     string `yaml:"model" json:"model"`
	Effort    string `yaml:"effort" json:"effort"`
}

func validateReasoningPreferences(entries []ChatReasoningPreference) error {
	if len(entries) > 100 {
		return fmt.Errorf("layout.chat_reasoning_preferences: at most 100 choices")
	}
	seen := make(map[[2]string]bool)
	for _, entry := range entries {
		provider, id, ok := strings.Cut(entry.Model, "/")
		key := [2]string{entry.SessionId, entry.Model}
		if !sessionID.MatchString(entry.SessionId) || !ok || !sessionID.MatchString(provider) || id == "" || len(entry.Model) > 384 || strings.IndexFunc(entry.Model, unicode.IsControl) >= 0 || len(entry.Effort) > 32 || strings.IndexFunc(entry.Effort, unicode.IsControl) >= 0 || seen[key] {
			return fmt.Errorf("layout.chat_reasoning_preferences: invalid or duplicate choice")
		}
		seen[key] = true
	}
	return nil
}

// Appearance mirrors UiPreferences.appearance.
type Appearance struct {
	Theme             *string `yaml:"theme,omitempty" json:"theme,omitempty"`
	Scheme            *string `yaml:"scheme,omitempty" json:"scheme,omitempty"`
	FontFamily        *string `yaml:"font_family,omitempty" json:"font_family,omitempty"`
	FontSize          *string `yaml:"font_size,omitempty" json:"font_size,omitempty"`
	ComposerAnimation *bool   `yaml:"composer_animation,omitempty" json:"composer_animation,omitempty"`
}

// Preferences mirrors UiPreferences' stored form. Write ORDER is
// clock-free: every GET reserves the calling page the next epoch (the
// counter in ui.epoch, strictly above every epoch reserved or accepted);
// `WriteEpoch`/`WriteSeq` is the last accepted write's (epoch, seq). A PUT
// carries the page's (epoch, seq) and is accepted only when that pair is
// greater than the last accepted one — a newer page always outranks an
// older one, a page's own writes keep their order, whatever the clock does.
type Preferences struct {
	WriteEpoch int64       `yaml:"write_epoch,omitempty" json:"-"`
	WriteSeq   int64       `yaml:"write_seq,omitempty" json:"-"`
	Layout     *Layout     `yaml:"layout,omitempty" json:"layout,omitempty"`
	Appearance *Appearance `yaml:"appearance,omitempty" json:"appearance,omitempty"`
}

// Write is a PUT's ordering pair: the page's reserved epoch and its
// strictly increasing sequence number.
type Write struct {
	Epoch int64
	Seq   int64
}

// IsStale reports whether w orders before (or equal to) the last accepted
// write of p — such a PUT is stale.
func (p Preferences) IsStale(w Write) bool {
	if p.WriteEpoch == 0 && p.WriteSeq == 0 {
		return false // nothing accepted yet
	}
	if w.Epoch != p.WriteEpoch {
		return w.Epoch < p.WriteEpoch
	}
	return w.Seq <= p.WriteSeq
}

// Accept records w as the last accepted write.
func (p *Preferences) Accept(w Write) {
	p.WriteEpoch, p.WriteSeq = w.Epoch, w.Seq
}

// Path is the preferences document under a home root.
func Path(home string) string {
	return filepath.Join(home, "config", "ui.yaml")
}

// EpochPath is the write-order reservation counter under a home root.
func EpochPath(home string) string {
	return filepath.Join(home, "config", "ui.epoch")
}

// NextEpoch reserves the calling page the next epoch and persists the
// counter: strictly above every epoch reserved before AND every epoch of
// an accepted write. A MISSING counter starts at the document's last
// accepted epoch (a hand-deleted counter can therefore re-hand out an
// epoch a live page reserved but has not written yet — unsupported, and
// never an epoch a stored write used); an UNREADABLE or MALFORMED counter
// fails the reservation instead of silently resetting it (a reset could
// hand a live page's epoch to another page). The caller holds the
// preferences lock. The document itself is never written here — a GET must
// not rewrite (or replace) the user's file.
func NextEpoch(home string) (int64, error) {
	reserved, err := readCounter(home)
	if err != nil {
		return 0, err
	}
	accepted := Preferences{}
	if p, err := Load(home); err == nil {
		accepted = p
	}
	next := max(reserved, accepted.WriteEpoch) + 1
	if err := writeFileAtomic(EpochPath(home), []byte(strconv.FormatInt(next, 10)+"\n"), 0o600); err != nil {
		return 0, err
	}
	return next, nil
}

// ErrUnparseable wraps a YAML failure: the file exists but cannot be read
// as preferences. Callers treat it as "no preferences" (never fatal).
type ErrUnparseable struct {
	Path string
	Err  error
}

func (e *ErrUnparseable) Error() string {
	return fmt.Sprintf("ui preferences %s: %v", e.Path, e.Err)
}
func (e *ErrUnparseable) Unwrap() error { return e.Err }

// Load reads the file. A MISSING file is (zero, nil) — no preferences,
// which is the normal first-run state; a present but unreadable or
// unparseable file is (zero, *ErrUnparseable). Unknown keys are ignored
// (a hand edit that adds a key must not lose the file); a wrong type is
// a parse error.
func Load(home string) (Preferences, error) {
	var p Preferences
	raw, err := os.ReadFile(Path(home))
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, &ErrUnparseable{Path: Path(home), Err: err}
	}
	if err := yaml.Unmarshal(raw, &p); err != nil {
		return Preferences{}, &ErrUnparseable{Path: Path(home), Err: err}
	}
	return p, nil
}

// Validate reports the first field outside its vocabulary or range, by
// name, so the handler can return it as a 400. The ordering pair is
// required (the page got its epoch from GET and numbers its writes).
func Validate(p Preferences, w Write) error {
	if w.Epoch < 1 {
		return errors.New("epoch: required (the page's reserved epoch, from GET)")
	}
	if w.Seq < 1 {
		return errors.New("seq: required (the page's strictly increasing write number)")
	}
	if p.Layout != nil {
		l := p.Layout
		if l.LeftMode != nil && !leftModes[*l.LeftMode] {
			return fmt.Errorf("layout.left_mode: %q is not one of expanded, rail, hidden", *l.LeftMode)
		}
		if l.LeftLastShown != nil && !leftLastShown[*l.LeftLastShown] {
			return fmt.Errorf("layout.left_last_shown: %q is not one of expanded, rail", *l.LeftLastShown)
		}
		if l.LeftWidth != nil && (*l.LeftWidth < leftWidthRange[0] || *l.LeftWidth > leftWidthRange[1]) {
			return fmt.Errorf("layout.left_width: %d is outside %d–%d", *l.LeftWidth, leftWidthRange[0], leftWidthRange[1])
		}
		if l.RightMode != nil && !rightModes[*l.RightMode] {
			return fmt.Errorf("layout.right_mode: %q is not one of docked, closed", *l.RightMode)
		}
		if l.RightWidth != nil && (*l.RightWidth < rightWidthRange[0] || *l.RightWidth > rightWidthRange[1]) {
			return fmt.Errorf("layout.right_width: %d is outside %d–%d", *l.RightWidth, rightWidthRange[0], rightWidthRange[1])
		}
		if l.RightTab != nil && !rightTabs[*l.RightTab] {
			return fmt.Errorf("layout.right_tab: %q is not one of work, context, outputs", *l.RightTab)
		}
		if l.RecentChatModels != nil {
			if len(*l.RecentChatModels) > 4 {
				return fmt.Errorf("layout.recent_chat_models: at most 4 models")
			}
			seen := make(map[string]bool)
			for _, model := range *l.RecentChatModels {
				provider, id, ok := strings.Cut(model, "/")
				if !ok || !sessionID.MatchString(provider) || id == "" || utf8.RuneCountInString(id) > 256 || utf8.RuneCountInString(model) > 385 || strings.TrimSpace(model) != model || strings.IndexFunc(model, unicode.IsControl) >= 0 || seen[model] {
					return fmt.Errorf("layout.recent_chat_models: invalid or duplicate model")
				}
				seen[model] = true
			}
		}
		if l.ChatModelPreferences != nil {
			if err := validateModelPreferences(*l.ChatModelPreferences); err != nil {
				return err
			}
		}
		if l.ChatReasoningPreferences != nil {
			if err := validateReasoningPreferences(*l.ChatReasoningPreferences); err != nil {
				return err
			}
		}
		if l.PinnedSessions != nil {
			if len(*l.PinnedSessions) > 100 {
				return fmt.Errorf("layout.pinned_sessions: at most 100 pins")
			}
			seen := make(map[string]bool)
			for _, id := range *l.PinnedSessions {
				if !sessionID.MatchString(id) || seen[id] {
					return fmt.Errorf("layout.pinned_sessions: invalid or duplicate session ID")
				}
				seen[id] = true
			}
		}
	}
	if p.Appearance != nil {
		a := p.Appearance
		if a.Theme != nil && !themeSlug.MatchString(*a.Theme) {
			return fmt.Errorf("appearance.theme: %q is not a theme slug", *a.Theme)
		}
		if a.Scheme != nil && !schemes[*a.Scheme] {
			return fmt.Errorf("appearance.scheme: %q is not one of system, light, dark", *a.Scheme)
		}
		if a.FontFamily != nil && !themeSlug.MatchString(*a.FontFamily) {
			return fmt.Errorf("appearance.font_family: %q is not a font slug", *a.FontFamily)
		}
		if a.FontSize != nil && !fontSizes[*a.FontSize] {
			return fmt.Errorf("appearance.font_size: %q is not one of small, default, large, extra-large", *a.FontSize)
		}
	}
	return nil
}

const header = `# Karta shell preferences — the layout and appearance the user chose.
# Written by the daemon (PUT /api/ui/preferences); hand edits are read on
# the next start. Every layout/appearance key is optional; absent means the
# shell's default. write_epoch / write_seq order the shell's writes (not a
# clock) — leave them alone.
`

// Save writes the document atomically (its header comment prepended).
func Save(home string, p Preferences) error {
	body, err := yaml.Marshal(p)
	if err != nil {
		return fmt.Errorf("uiprefs: marshal: %w", err)
	}
	return writeFileAtomic(Path(home), append([]byte(header), body...), 0o600)
}

// readCounter reads ui.epoch: missing → (0, nil); anything else that is
// not one non-negative integer → an error.
func readCounter(home string) (int64, error) {
	return readCounterAt(EpochPath(home))
}

func readCounterAt(path string) (int64, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("uiprefs: epoch counter: %w", err)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("uiprefs: epoch counter %s: malformed %q", path, strings.TrimSpace(string(raw)))
	}
	return n, nil
}

// writeFileAtomic: a temp file in the target's directory (0600), fsync,
// rename. A failure leaves the previous file untouched.
func writeFileAtomic(path string, body []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("uiprefs: mkdir: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return fmt.Errorf("uiprefs: temp: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename
	if _, err := tmp.Write(body); err != nil {
		tmp.Close()
		return fmt.Errorf("uiprefs: write: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("uiprefs: fsync: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("uiprefs: close: %w", err)
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return fmt.Errorf("uiprefs: chmod: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("uiprefs: rename: %w", err)
	}
	return nil
}
