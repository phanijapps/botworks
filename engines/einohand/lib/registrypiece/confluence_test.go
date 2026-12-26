package registrypiece

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/compose"
)

// confluenceWorld is a plate with the registry piece mounted on a config
// tree, plus a way to apply an "edit" (write/remove a file) and a way to
// read the quiescent registry state as a comparable value.
type confluenceWorld struct {
	t     *testing.T
	plate *compose.Plate
	slot  *compose.Slot[*registry.Registry]
	dirs  registry.Dirs
}

func newConfluenceWorld(t *testing.T) *confluenceWorld {
	t.Helper()
	requireInotify(t)
	w := &confluenceWorld{t: t, dirs: fixture(t)}
	// The REAL fsnotify watcher: confluence and bad-file isolation are
	// properties of hot-reload, so they must be proven against it. These
	// two worlds are the package's only real watchers besides the one
	// hot-reload test — three inotify instances in total.
	w.plate = compose.New()
	w.slot = compose.NewSlot[*registry.Registry](w.plate)
	ps := w.plate.Mount(&Registry{Dirs: w.dirs, Slot: w.slot, Watch: nil})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = w.plate.Unmount(ctx, "registry")
	})
	deadline := time.Now().Add(3 * time.Second)
	for ps.State() != compose.Active {
		if time.Now().After(deadline) {
			t.Fatalf("registry never activated: %s (%v)", ps.State(), ps.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
	return w
}

// settle waits until every pending edit has produced its reload. The
// registry notifies one Change per affected entry after the debounce
// window, so quiescence is "no notification for a while", measured from
// the LAST notification — never from the last snapshot read, which can
// observe the pre-edit state and declare victory early.
func (w *confluenceWorld) settle() {
	w.t.Helper()
	reg, _, _ := w.slot.Get()
	quiet := make(chan struct{}, 1)
	reg.Subscribe(func(registry.Change) {
		select {
		case quiet <- struct{}{}:
		default:
		}
	})
	// Drain anything already pending, then require a full quiet window. The
	// window is the registry's own debounce plus a small scheduling margin,
	// derived from the constant rather than guessed — long enough that a
	// burst has always coalesced and landed, short enough to keep the suite
	// under its runtime budget (go-rules 4.3).
	const quietWindow = registry.Debounce + 60*time.Millisecond
	for {
		select {
		case <-quiet:
			// a reload just landed; restart the quiet window
		case <-time.After(quietWindow):
			return
		}
	}
}

// quiescent renders the registry's observable state as the sorted set of
// agent names — paths differ per temp dir, so only names are comparable.
func (w *confluenceWorld) quiescent() string {
	reg, _, _ := w.slot.Get()
	names := make([]string, 0, len(reg.Snapshot().Agents))
	for n := range reg.Snapshot().Agents {
		names = append(names, n)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// edit applies one filesystem change and returns (so the caller controls order).
func (w *confluenceWorld) edit(name, body string) {
	w.t.Helper()
	if body == "" {
		_ = os.Remove(filepath.Join(w.dirs.Agents, name+".yaml"))
		return
	}
	if err := os.WriteFile(filepath.Join(w.dirs.Agents, name+".yaml"), []byte(body), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

// TestConfluenceAgainstRealRegistry: the spec's "edit order cannot change
// the endpoint" scenario, against the real fsnotify watcher and the real
// registry — not fakes. Two edit sequences that reach the same final tree
// must leave the registry holding the same agents.
func TestConfluenceAgainstRealRegistry(t *testing.T) {
	a := "name: a\ndescription: alpha\n"
	b := "name: b\ndescription: beta\n"
	c := "name: c\ndescription: gamma\n"

	w1 := newConfluenceWorld(t)
	w1.edit("a", a)
	w1.edit("b", b)
	w1.edit("c", c)
	w1.edit("b", "") // b added then removed
	w1.settle()
	got1 := w1.quiescent()

	w2 := newConfluenceWorld(t)
	w2.edit("c", c) // different order; b never written at all
	w2.edit("a", a)
	w2.settle()
	got2 := w2.quiescent()

	if got1 != got2 {
		t.Fatalf("edit order changed the endpoint:\n  seq1 (a,b,c,-b) = %s\n  seq2 (c,a)     = %s", got1, got2)
	}
	if !containsAgent(got1, "a") || !containsAgent(got1, "c") {
		t.Fatalf("final tree missing agents: %s", got1)
	}
	if containsAgent(got1, "b") {
		t.Fatalf("removed agent b survived in the registry: %s", got1)
	}
}

// TestBadFileReloadIsIsolatedAndReported: the registry's real reload
// contract, which the plate now guarantees end to end. A file whose new
// content fails to parse is dropped from the kind (disk truth wins: a
// broken file is a removed entry) while every OTHER entry in the kind
// survives, nothing partial from the bad file appears, and the failure is
// reported with the file's path. Reverting the file brings the entry back.
func TestBadFileReloadIsIsolatedAndReported(t *testing.T) {
	w := newConfluenceWorld(t)
	w.edit("other", "name: other\ndescription: fine\n")
	w.settle()
	if got := w.quiescent(); !containsAgent(got, "scout") || !containsAgent(got, "other") {
		t.Fatalf("setup: want scout+other, got %q", got)
	}

	// Corrupt scout in place.
	if err := os.WriteFile(filepath.Join(w.dirs.Agents, "scout.yaml"), []byte("name: [unclosed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w.settle()

	got := w.quiescent()
	if containsAgent(got, "scout") {
		t.Fatalf("broken file still yields an entry: %q", got)
	}
	if !containsAgent(got, "other") {
		t.Fatalf("a bad file took a healthy sibling down with it: %q", got)
	}
	reg, _, _ := w.slot.Get()
	reported := false
	for _, e := range reg.Errors() {
		if filepath.Base(e.Path) == "scout.yaml" {
			reported = true
		}
	}
	if !reported {
		t.Fatalf("bad file not reported: %v", reg.Errors())
	}

	// Revert the file: the entry returns. Recovery is complete.
	w.edit("scout", "name: scout\ndescription: looks around\n")
	w.settle()
	if got := w.quiescent(); !containsAgent(got, "scout") {
		t.Fatalf("reverted file did not restore the entry: %q", got)
	}
}

func containsAgent(names, name string) bool {
	for _, n := range strings.Split(names, ",") {
		if n == name {
			return true
		}
	}
	return false
}
