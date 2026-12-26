package boot

import (
	"io"
	"log"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/wardtest"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func wardWorld(t *testing.T) (*wardHosts, *store.Store, *domain.CapabilityRegistry, string) {
	t.Helper()
	ctx := t.Context()
	home := t.TempDir()
	if err := mkdirAll(home); err != nil {
		t.Fatal(err)
	}
	mounted, err := mountAll(ctx, registry.Dirs{}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("mountAll: %v", err)
	}
	t.Cleanup(func() { _ = mounted.Shutdown(ctx) })
	db, err := store.Open(filepath.Join(home, "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	paths := config.NewPaths(home)
	if err := mkdirAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	if err := mkdirAll(filepath.Join(home, "wards")); err != nil {
		t.Fatal(err)
	}
	wards, err := wardtest.New(filepath.Join(home, "wards"))
	if err != nil {
		t.Fatal(err)
	}
	bus := eventbus.New()
	t.Cleanup(bus.Close)
	return newWardHosts(wards, db, bus, home), db, mounted.caps, home
}

// TestEngineOffersShellAndWardTools (20): a research run's capabilities
// on the engine are the research plane's plus the session host's — the
// shell, the ward tools and the ward index.
func TestEngineOffersShellAndWardTools(t *testing.T) {
	hosts, _, caps, home := wardWorld(t)
	var names []string
	for _, tl := range hosts.toolsFor(caps)("s1").Tools() {
		names = append(names, tl.Def().Name)
	}
	joined := strings.Join(names, " ")
	for _, want := range []string{"shell", "ward_use", "ward_create", "ward_list", "read", "write"} { // the test host has no ward index; the product's host adds `wards`
		if !strings.Contains(" "+joined+" ", " "+want+" ") {
			t.Fatalf("the run's capabilities lack %q: %v (the test host names its file tools read/write)", want, names)
		}
	}
	// the product's host adds the ward index (`wards`, `karta ward list`'s
	// target); the test host here has none — the conformance scenario
	// research.shell-by-default proves it on the real product
	if got := hosts.runDir("s1"); got != filepath.Join(home, "runs", "s1") {
		t.Fatalf("run dir = %q", got)
	}
}

// TestWardUseBindsTheSession (20): an enter through the session host
// — what `karta ward use` dispatches to — binds the session row and emits
// the ward event; a new process re-enters the bound ward from the row.
func TestWardUseBindsTheSession(t *testing.T) {
	ctx := t.Context()
	hosts, db, _, _ := wardWorld(t)
	const sid = "s-bind"
	if _, err := db.EnsureSession(sid, "research"); err != nil {
		t.Fatal(err)
	}
	// `karta ward create homework` then `karta ward use homework`: the
	// session host's tools, which is what the verbs dispatch to
	h := hosts.host(sid)
	if res := h.Tools().Create.Exec(ctx, `{"name":"homework","archetype":"generic"}`); res.Err != nil {
		t.Fatalf("ward_create: %v", res.Err)
	}
	h.Leave()
	if res := h.Tools().Use.Exec(ctx, `{"name":"homework"}`); res.Err != nil {
		t.Fatalf("ward_use: %v", res.Err)
	}
	sess, err := db.Session(sid)
	if err != nil || sess == nil || sess.Ward != "homework" {
		t.Fatalf("the session is not bound to the ward: %+v %v", sess, err)
	}
	evs, _ := db.Events(sid, "", 20)
	var entered bool
	for _, e := range evs {
		if e.Kind == string(domain.EventWardEntered) {
			entered = true
		}
	}
	if !entered {
		t.Fatalf("no ward_entered event: %+v", evs)
	}
	if hosts.active(sid) != "homework" {
		t.Fatalf("active = %q", hosts.active(sid))
	}
	// a restart: a fresh manager re-enters from the binding
	hosts2 := newWardHosts(hosts.provider, db, hosts.bus, hosts.home)
	if hosts2.active(sid) != "" {
		t.Fatal("a fresh host starts unhosted")
	}
	if err := hosts2.ensure(ctx, sid, sess.Ward); err != nil {
		t.Fatal(err)
	}
	if hosts2.active(sid) != "homework" {
		t.Fatalf("after the restart active = %q", hosts2.active(sid))
	}
}

// TestWardHostsDropAndEvict (30, reviewer round 1): the session hosts
// answer the two routes the eino engine's droppers used to — leaving a
// ward drops it from the session's host (the next run starts unhosted),
// and deleting a ward evicts every host sitting in it.
func TestWardHostsDropAndEvict(t *testing.T) {
	ctx := t.Context()
	hosts, db, _, _ := wardWorld(t)
	// `karta ward create thesis` once, then every session enters it
	if res := hosts.host("s-a").Tools().Create.Exec(ctx, `{"name":"thesis","archetype":"generic"}`); res.Err != nil {
		t.Fatalf("ward_create: %v", res.Err)
	}
	enter := func(sid string) {
		if _, err := db.EnsureSession(sid, "research"); err != nil {
			t.Fatal(err)
		}
		if res := hosts.host(sid).Tools().Use.Exec(ctx, `{"name":"thesis"}`); res.Err != nil {
			t.Fatalf("ward_use: %v", res.Err)
		}
	}
	enter("s-a")
	enter("s-b")
	if _, err := db.EnsureSession("s-c", "research"); err != nil {
		t.Fatal(err)
	}
	if err := hosts.ensure(ctx, "s-c", "thesis"); err != nil {
		t.Fatal(err)
	}
	hosts.drop("s-a")
	if v := hosts.host("s-a").Active(); v != nil {
		t.Fatalf("after drop the host still sits in %q", v.Name)
	}
	for _, sid := range []string{"s-b", "s-c"} {
		if v := hosts.host(sid).Active(); v == nil || v.Name != "thesis" {
			t.Fatalf("%s lost its ward: %+v", sid, v)
		}
	}
	hosts.evict("thesis")
	for _, sid := range []string{"s-a", "s-b", "s-c"} {
		if v := hosts.host(sid).Active(); v != nil {
			t.Fatalf("after evict %s still sits in %q", sid, v.Name)
		}
	}
	// a session that never hosted keeps no host
	hosts.drop("never-seen")
	hosts.mu.Lock()
	n := len(hosts.hosts)
	hosts.mu.Unlock()
	if n != 3 {
		t.Fatalf("hosts = %d after dropping a session that never hosted, want 3", n)
	}
}

// TestWardHostsViewUnderConcurrency (34, reviewer round 1 P0): the view
// lookup reads the hosts map under the lock while other sessions create
// their hosts — a race the detector reports as a fatal map read.
func TestWardHostsViewUnderConcurrency(t *testing.T) {
	hosts, _, _, _ := wardWorld(t)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sid := "s-" + t.Name() + "-" + strconv.Itoa(i%4)
			for n := 0; n < 200; n++ {
				if n%3 == 0 {
					_ = hosts.host(sid)
				} else {
					_ = hosts.view(sid)
					_ = hosts.active(sid)
				}
			}
		}(i)
	}
	wg.Wait()
}
