package domain

import (
	"strings"
	"testing"
)

// R1 — the realm rules every driver applies.

func TestRealmForWardAndScopes(t *testing.T) {
	if RealmForWard("") != RealmUser || RealmForWard("market-watcher") != MemoryRealm("ward:market-watcher") {
		t.Fatalf("RealmForWard: %q %q", RealmForWard(""), RealmForWard("market-watcher"))
	}
	if WardOfRealm("ward:pixelforge") != "pixelforge" || WardOfRealm("user") != "" || WardOfRealm("") != "" {
		t.Fatal("WardOfRealm inverts only a ward realm")
	}
	if got, want := strings.Join(ScopesForWard("market-watcher"), ","), "user,shared,ward:market-watcher"; got != want {
		t.Fatalf("a ward run reads its own, the user's and the shared: %s", got)
	}
	if got := strings.Join(ScopesForWard(""), ","); got != "user,shared" {
		t.Fatalf("chat reads the user's and the shared, never a ward or legacy: %s", got)
	}
	host := AlayaHostContext{Realm: RealmForWard("pixelforge"), Source: SourceAgent}
	if got := strings.Join(ReadScopes(host), ","); got != "user,shared,ward:pixelforge" {
		t.Fatalf("ReadScopes: %s", got)
	}
	if RealmOf(AlayaHostContext{}) != RealmUser {
		t.Fatal("a write with no realm lands in the user's model")
	}
}

func TestResolveScopes(t *testing.T) {
	ent := func(realm MemoryRealm, private bool, visible ...MemoryRealm) *Entity {
		return &Entity{Realm: realm, Private: private, VisibleIn: visible}
	}
	def := ResolveScopes(nil) // the Quick Chat posture
	if !def.SeesRecord(RealmUser) || !def.SeesRecord(RealmShared) || def.SeesRecord(MemoryRealm(RealmWardPrefix+"a")) || def.SeesRecord(RealmLegacy) || def.SeesRecord("") {
		t.Fatal("the default scope is {user, shared} — never a ward, never legacy, never an unassigned row")
	}
	wardA := ResolveScopes(ScopesForWard("a"))
	if !wardA.SeesRecord("ward:a") || wardA.SeesRecord("ward:b") || !wardA.SeesRecord(RealmUser) {
		t.Fatal("a ward sees its own realm, the user's and the shared — not another ward's")
	}
	op := ResolveScopes([]string{ScopeOperator})
	if !op.SeesRecord(RealmLegacy) || !op.SeesRecord("") {
		t.Fatal("the operator sees every realm, unassigned rows included")
	}
	// Entities: names are vocabulary; private confines.
	if !def.SeesEntity(ent("ward:b", false, "ward:b")) {
		t.Fatal("a non-private entity is visible to every realm")
	}
	if def.SeesEntity(ent("ward:b", true, "ward:b")) || wardA.SeesEntity(ent("ward:b", true, "ward:b")) {
		t.Fatal("a private entity is invisible outside its realms")
	}
	if !wardA.SeesEntity(ent("ward:a", true)) || !wardA.SeesEntity(ent("ward:b", true, "shared", "ward:a")) {
		t.Fatal("a private entity is visible through its own realm or one it is visible in")
	}
	if !op.SeesEntity(ent("ward:b", true)) {
		t.Fatal("the operator sees a private entity")
	}
	// The Cypher clauses.
	clause, args := wardA.RecordClause("m", "scopes")
	if clause != " AND m.realm IN $scopes" || len(args["scopes"].([]string)) != 3 {
		t.Fatalf("record clause: %q %v", clause, args)
	}
	if c, a := op.RecordClause("m", "scopes"); c != "" || a != nil {
		t.Fatal("no clause for the operator")
	}
	eclause, eargs := def.EntityClause("e", "scopes")
	if !strings.HasPrefix(eclause, " AND (NOT coalesce(e.private, false) OR e.realm IN $scopes OR ") || !strings.Contains(eclause, "e.visible_in CONTAINS $scopes_0") || eargs["scopes_0"] != "shared" {
		t.Fatalf("entity clause: %q %v", eclause, eargs)
	}
}

func TestValidSubjectAndTopicTag(t *testing.T) {
	for _, ok := range []string{"", "user", "agent", "environment"} {
		if !ValidSubject(ok) {
			t.Fatalf("%q is a subject", ok)
		}
	}
	if ValidSubject("Oil bonds") {
		t.Fatal("a topic is not a subject")
	}
	if TopicTag("  UPA vs NDA fact-check ") != "topic:UPA vs NDA fact-check" {
		t.Fatal("the topic tag")
	}
}
