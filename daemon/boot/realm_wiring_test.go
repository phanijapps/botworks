package boot

import (
	"context"
	"strings"
	"testing"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// R1 wiring: the root run's recall reads the ward's realms; the distiller's
// source derives a session's realm from its ward.
func TestRealmWiring(t *testing.T) {
	ctx := context.Background()
	sys, err := alaya.OpenInMemory(eventbus.New())
	if err != nil {
		t.Fatal(err)
	}
	host := func(realm domain.MemoryRealm) domain.AlayaHostContext {
		return domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root", Realm: realm}
	}
	for _, w := range []struct {
		realm domain.MemoryRealm
		text  string
	}{{domain.RealmUser, "prefers concise answers"}, {domain.RealmForWard("market-watcher"), "NFL uses ridge regression"}, {domain.RealmLegacy, "ALMM list two"}} {
		if _, err := sys.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: w.text}}, host(w.realm)); err != nil {
			t.Fatal(err)
		}
	}
	recall := alayaRecallFn(sys)
	sees := func(ward, needle string) bool { // the fake's keyword lane is whole-query containment: one call per needle
		excerpt, err := recall(ctx, ward, needle, 20)
		if err != nil {
			t.Fatal(err)
		}
		for _, fact := range excerpt.Facts {
			if strings.Contains(fact.Content, needle) {
				return true
			}
		}
		return false
	}
	for _, tc := range []struct {
		ward            string
		user, nfl, almm bool
	}{{"", true, false, false}, {"market-watcher", true, true, false}} {
		if got := []bool{sees(tc.ward, "concise"), sees(tc.ward, "NFL"), sees(tc.ward, "ALMM")}; got[0] != tc.user || got[1] != tc.nfl || got[2] != tc.almm {
			t.Fatalf("ward %q: user=%v nfl=%v almm=%v", tc.ward, got[0], got[1], got[2])
		}
	}

	// The distiller's source: a session's ward is its realm.
	db, err := zbotstore.Open(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, id := range []string{"chat-1", "ward-1"} {
		if _, err := db.EnsureSession(id, "research"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Append(zbotstore.Message{ID: "m-" + id, SessionID: id, ExecutionID: "exec-root-" + id, Role: "user", Content: "x"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetSessionWard("ward-1", "pixelforge"); err != nil {
		t.Fatal(err)
	}
	if w, ok, err := db.SessionWard("ward-1"); err != nil || !ok || w != "pixelforge" {
		t.Fatalf("SessionWard: %q %v %v", w, ok, err)
	}
	if w, ok, err := db.SessionWard("gone"); err != nil || ok || w != "" {
		t.Fatalf("a gone session: %q %v %v", w, ok, err)
	}
	sessions, err := (storeSource{db: db}).FinishedSessions(ctx, 10, func(string) bool { return false })
	if err != nil {
		t.Fatal(err)
	}
	realms := map[string]domain.MemoryRealm{}
	for _, s := range sessions {
		realms[s.ID] = s.Realm
	}
	if realms["chat-1"] != domain.RealmUser || realms["ward-1"] != domain.RealmForWard("pixelforge") {
		t.Fatalf("the source derives the realm from the ward: %v", realms)
	}
}
