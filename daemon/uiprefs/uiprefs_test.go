package uiprefs

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func str(s string) *string { return &s }
func num(n int) *int       { return &n }

func full() Preferences {
	return Preferences{
		WriteEpoch: 2,
		WriteSeq:   7,
		Layout:     &Layout{LeftMode: str("rail"), LeftWidth: num(480), LeftLastShown: str("expanded"), RightMode: str("docked"), RightWidth: num(560), RightTab: str("work")},
		Appearance: &Appearance{Theme: str("violet"), Scheme: str("dark")},
	}
}

func TestLoadMissingIsNoPreferences(t *testing.T) {
	home := t.TempDir()
	p, err := Load(home)
	if err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if p.Layout != nil || p.Appearance != nil || p.WriteEpoch != 0 || p.WriteSeq != 0 {
		t.Fatalf("want zero preferences, got %+v", p)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	home := t.TempDir()
	want := full()
	if err := Save(home, want); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, key := range []string{"write_epoch: 2", "write_seq: 7", "left_mode: rail", "left_width: 480", "left_last_shown: expanded", "right_mode: docked", "right_width: 560", "right_tab: work", "theme: violet", "scheme: dark"} {
		if !strings.Contains(text, key) {
			t.Errorf("file lacks %q:\n%s", key, text)
		}
	}
	if !strings.HasPrefix(text, "# Karta shell preferences") {
		t.Errorf("no header comment:\n%s", text)
	}
	info, err := os.Stat(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("perm %v, want 0600", info.Mode().Perm())
	}
	got, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if got.WriteEpoch != 2 || got.WriteSeq != 7 || *got.Layout.LeftMode != "rail" || *got.Layout.LeftWidth != 480 || *got.Layout.RightTab != "work" || *got.Appearance.Theme != "violet" || *got.Appearance.Scheme != "dark" {
		t.Errorf("round trip mismatch: %+v", got)
	}
	// Absent fields stay absent (never defaulted by the daemon).
	if err := Save(home, Preferences{Appearance: &Appearance{Theme: str("amber")}}); err != nil {
		t.Fatal(err)
	}
	got, err = Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if got.Layout != nil || got.Appearance.Scheme != nil || *got.Appearance.Theme != "amber" || got.WriteEpoch != 0 {
		t.Errorf("partial document mismatch: %+v", got)
	}
}

func TestLoadUnparseable(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"garbage":     "layout: [unclosed",
		"wrong type":  "layout:\n  left_width: wide\n",
		"scalar":      "42\n",
		"not mapping": "- a\n- b\n",
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(Path(home), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			p, err := Load(home)
			var unparseable *ErrUnparseable
			if !errors.As(err, &unparseable) {
				t.Fatalf("want *ErrUnparseable, got %v", err)
			}
			if p.Layout != nil || p.Appearance != nil {
				t.Errorf("want zero preferences alongside the error, got %+v", p)
			}
		})
	}
	// A hand edit that ADDS a key is read (unknown keys are ignored), not rejected.
	if err := os.WriteFile(Path(home), []byte("layout:\n  left_mode: rail\n  future_key: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Load(home)
	if err != nil || p.Layout == nil || *p.Layout.LeftMode != "rail" {
		t.Fatalf("unknown key must not lose the file: %+v %v", p, err)
	}
}

func TestValidate(t *testing.T) {
	stamped := Write{Epoch: 2, Seq: 1}
	ok := full()
	if err := Validate(ok, stamped); err != nil {
		t.Fatalf("full document rejected: %v", err)
	}
	cases := map[string]struct {
		p Preferences
		w Write
	}{
		"epoch missing":    {Preferences{}, Write{Seq: 1}},
		"seq missing":      {Preferences{}, Write{Epoch: 1}},
		"left_mode":        {Preferences{Layout: &Layout{LeftMode: str("wide")}}, stamped},
		"left_last_shown":  {Preferences{Layout: &Layout{LeftLastShown: str("hidden")}}, stamped},
		"left_width low":   {Preferences{Layout: &Layout{LeftWidth: num(199)}}, stamped},
		"left_width high":  {Preferences{Layout: &Layout{LeftWidth: num(481)}}, stamped},
		"right_mode":       {Preferences{Layout: &Layout{RightMode: str("rail")}}, stamped},
		"right_width low":  {Preferences{Layout: &Layout{RightWidth: num(254)}}, stamped},
		"right_width high": {Preferences{Layout: &Layout{RightWidth: num(561)}}, stamped},
		"right_tab":        {Preferences{Layout: &Layout{RightTab: str("wards")}}, stamped},
		"theme":            {Preferences{Appearance: &Appearance{Theme: str("Violet!")}}, stamped},
		"scheme":           {Preferences{Appearance: &Appearance{Scheme: str("blue")}}, stamped},
	}
	for name, c := range cases {
		err := Validate(c.p, c.w)
		if err == nil {
			t.Errorf("%s: accepted %+v", name, c)
			continue
		}
		want := strings.Split(name, " ")[0]
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %q does not name the field %q", name, err, want)
		}
	}
}

// Write order is (epoch, seq), lexicographic, with no clock anywhere.
func TestWriteOrder(t *testing.T) {
	accepted := Preferences{WriteEpoch: 5, WriteSeq: 3}
	for name, c := range map[string]struct {
		w     Write
		stale bool
	}{
		"older page, higher seq": {Write{Epoch: 4, Seq: 100}, true},
		"same page, older seq":   {Write{Epoch: 5, Seq: 2}, true},
		"same page, same seq":    {Write{Epoch: 5, Seq: 3}, true},
		"same page, next seq":    {Write{Epoch: 5, Seq: 4}, false},
		"newer page, seq 1":      {Write{Epoch: 6, Seq: 1}, false},
		"newer page, any seq":    {Write{Epoch: 9, Seq: 1}, false},
		"epoch 0 is not a write": {Write{Epoch: 0, Seq: 9}, true},
	} {
		if got := accepted.IsStale(c.w); got != c.stale {
			t.Errorf("%s: IsStale=%v want %v", name, got, c.stale)
		}
	}
	if (Preferences{}).IsStale(Write{Epoch: 1, Seq: 1}) {
		t.Errorf("nothing accepted yet: the first write is never stale")
	}
}

// NextEpoch is strictly monotonic over the counter file AND the last
// accepted write's epoch, and never writes the document.
func TestNextEpoch(t *testing.T) {
	home := t.TempDir()
	seen := map[int64]bool{}
	var last int64
	for i := 0; i < 5; i++ {
		e, err := NextEpoch(home)
		if err != nil {
			t.Fatal(err)
		}
		if seen[e] || e < 1 {
			t.Fatalf("epoch %d repeated or zero", e)
		}
		seen[e] = true
		last = e
		if i == 2 {
			// A write from a page that reserved later lands (epoch = last + 10): the counter must overtake it.
			if err := Save(home, Preferences{WriteEpoch: last + 10, WriteSeq: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if last != 13+2 { // epochs 1, 2, 3, then 14, 15
		t.Errorf("counter must stay above the last accepted epoch: got %d", last)
	}
	// A hand-deleted counter file is not a supported operation, but it must
	// never hand out an epoch a STORED write already used (13): the
	// document's last accepted epoch floors the counter.
	if err := os.Remove(EpochPath(home)); err != nil {
		t.Fatal(err)
	}
	e, err := NextEpoch(home)
	if err != nil || e != 14 {
		t.Errorf("after deleting the counter: epoch %d err %v, want 14", e, err)
	}
	// An unreadable or malformed counter FAILS the reservation (a silent reset
	// could hand a live page's reserved epoch to another page) and is left as found.
	for name, content := range map[string]string{"malformed": "two", "negative": "-1", "empty": ""} {
		if err := os.WriteFile(EpochPath(home), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if e, err := NextEpoch(home); err == nil || e != 0 {
			t.Errorf("%s counter: want an error and no epoch, got %d %v", name, e, err)
		}
		if raw, _ := os.ReadFile(EpochPath(home)); string(raw) != content {
			t.Errorf("%s counter: rewritten: %q", name, raw)
		}
	}
	// An unreadable counter — a DIRECTORY at the counter path fails every read
	// regardless of privileges (mode bits would be bypassed by a privileged
	// runner) — fails the reservation and is left as found.
	if err := os.Remove(EpochPath(home)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(EpochPath(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(EpochPath(home)); err == nil {
		t.Fatal("setup: reading the counter path must fail")
	}
	if e, err := NextEpoch(home); err == nil || e != 0 {
		t.Errorf("an unreadable counter must fail the reservation: %d %v", e, err)
	}
	if info, err := os.Stat(EpochPath(home)); err != nil || !info.IsDir() {
		t.Errorf("the unreadable counter must be left as found: %v", err)
	}
	if err := os.Remove(EpochPath(home)); err != nil {
		t.Fatal(err)
	}
	// The document is never written by a reservation.
	doc, _ := os.ReadFile(Path(home))
	before := string(doc)
	_, _ = NextEpoch(home)
	doc, _ = os.ReadFile(Path(home))
	if string(doc) != before {
		t.Errorf("NextEpoch rewrote the document")
	}
}

func TestSaveIsAtomic(t *testing.T) {
	home := t.TempDir()
	if err := Save(home, full()); err != nil {
		t.Fatal(err)
	}
	if _, err := NextEpoch(home); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	// A failed write: the config directory becomes read-only, so no temp file can be created.
	dir := filepath.Join(home, "config")
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if err := Save(home, Preferences{}); err == nil {
		t.Fatal("write into a read-only directory must fail")
	}
	if _, err := NextEpoch(home); err == nil {
		t.Fatal("a reservation into a read-only directory must fail too")
	}
	after, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("previous file changed after a failed write")
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.Contains(e.Name(), "tmp") {
			t.Errorf("temp file left behind: %s", e.Name())
		}
	}
}

func TestRecentChatModels(t *testing.T) {
	home := t.TempDir()
	models := []string{"ollama/glm-5.3:cloud", "openrouter/vendor/model", "local/one", "local/two"}
	prefs := Preferences{Layout: &Layout{RecentChatModels: &models}}
	if err := Validate(prefs, Write{Epoch: 1, Seq: 1}); err != nil {
		t.Fatal(err)
	}
	if err := Save(home, prefs); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home)
	if err != nil || loaded.Layout == nil || loaded.Layout.RecentChatModels == nil || strings.Join(*loaded.Layout.RecentChatModels, ",") != strings.Join(models, ",") {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	for _, invalid := range [][]string{{"local/model", "local/model"}, {"no-provider"}, {"local/one", "local/two", "local/three", "local/four", "local/five"}} {
		if err := Validate(Preferences{Layout: &Layout{RecentChatModels: &invalid}}, Write{Epoch: 1, Seq: 1}); err == nil {
			t.Fatalf("accepted %+v", invalid)
		}
	}
}

func TestChatReasoningPreferences(t *testing.T) {
	choices := []ChatReasoningPreference{{SessionId: "default", Model: "ollama/gpt-oss", Effort: "low"}}
	p := Preferences{Layout: &Layout{ChatReasoningPreferences: &choices}}
	if err := Validate(p, Write{Epoch: 1, Seq: 1}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := Save(home, p); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home)
	if err != nil || loaded.Layout == nil || loaded.Layout.ChatReasoningPreferences == nil || len(*loaded.Layout.ChatReasoningPreferences) != 1 || (*loaded.Layout.ChatReasoningPreferences)[0] != choices[0] {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	choices = append(choices, choices[0])
	if err := Validate(p, Write{Epoch: 1, Seq: 1}); err == nil {
		t.Fatal("duplicate choice accepted")
	}
}

func TestChatModelPreferences(t *testing.T) {
	choices := []ChatModelPreference{{SessionId: "default", Model: "zai/glm-5.3"}, {SessionId: "other", Model: ""}}
	p := Preferences{Layout: &Layout{ChatModelPreferences: &choices}}
	if err := Validate(p, Write{Epoch: 1, Seq: 1}); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if err := Save(home, p); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home)
	if err != nil || loaded.Layout == nil || loaded.Layout.ChatModelPreferences == nil || len(*loaded.Layout.ChatModelPreferences) != 2 || (*loaded.Layout.ChatModelPreferences)[0] != choices[0] || (*loaded.Layout.ChatModelPreferences)[1] != choices[1] {
		t.Fatalf("round trip: %+v %v", loaded, err)
	}
	choices = append(choices, ChatModelPreference{SessionId: "default", Model: "openrouter/model"})
	if err := Validate(p, Write{Epoch: 1, Seq: 1}); err == nil {
		t.Fatal("duplicate conversation accepted")
	}
}
