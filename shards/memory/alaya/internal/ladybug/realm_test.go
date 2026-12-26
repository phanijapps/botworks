package ladybug

import (
	"context"
	"testing"
	"time"

	"zbot/zh/domain"
)

// R1 on the real driver: the v7 columns exist on a fresh database, the
// scope clauses filter records, edges and (private) entities, and the
// backfill reads every unassigned row and writes the decision.
func TestRealmsOnTheRealDriver(t *testing.T) {
	requireLadybug(t)
	d, err := Open(t.TempDir(), 384)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = d.Close() }()
	ctx := context.Background()
	now := time.Now().UTC()
	// Entities: NVIDIA (vocabulary), Codename (private, ward A's).
	if _, err := d.UpsertEntityByName(ctx, "NVIDIA", domain.EntityOrganization, domain.EntityOrganization, nil, nil, now); err != nil {
		t.Fatal(err)
	}
	if _, err := d.upsertEntityLocked(ctx, domain.EntityUpsert{Name: "Codename", Type: domain.EntityOther, Realm: domain.RealmForWard("a")}, now); err != nil { // born in ward A
		t.Fatal(err)
	}
	nv, ok, _ := d.ResolveEntity(ctx, "nvidia", []string{domain.ScopeOperator})
	if !ok || nv.Realm != domain.RealmUser || len(nv.VisibleIn) != 1 {
		t.Fatalf("a fresh entity is born in its realm and visible there: %+v", nv)
	}
	if err := d.exec(ctx, `MATCH (e:Entity {name: 'Codename'}) SET e.private = true`, nil); err != nil {
		t.Fatal(err)
	}
	// A second realm asserts NVIDIA: visible_in grows.
	if _, err := d.UpsertEntityByName(ctx, "NVIDIA", domain.EntityOrganization, domain.EntityOrganization, nil, nil, now); err != nil {
		t.Fatal(err)
	}
	// Ward B's write naming NVIDIA adds B to its visibility.
	if _, err := d.upsertEntityLocked(ctx, domain.EntityUpsert{Name: "NVIDIA", Type: domain.EntityOrganization, Realm: domain.RealmForWard("b")}, now); err != nil {
		t.Fatal(err)
	}
	nv, _, _ = d.ResolveEntity(ctx, "nvidia", []string{domain.ScopeOperator})
	if len(nv.VisibleIn) != 2 || nv.VisibleIn[1] != domain.RealmForWard("b") {
		t.Fatalf("visible_in grows with the asserting realm: %+v", nv)
	}
	// Records in three realms.
	host := func(realm domain.MemoryRealm) domain.AlayaHostContext {
		return domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: "s-" + string(realm), Realm: realm}
	}
	for realm, content := range map[domain.MemoryRealm]string{domain.RealmUser: "prefers concise answers", domain.RealmForWard("a"): "codename aurora budget", domain.RealmLegacy: "almm list two pricing"} {
		rec := &domain.MemoryRecord{ID: "rec-" + string(realm), Kind: domain.MemoryKindFact, Realm: realm, Subject: "user", Content: content, Status: domain.MemoryStatusActive, Confidence: 0.5, Provenance: host(realm).Provenance(), MentionCount: 1, CreatedAt: now, UpdatedAt: now}
		contrib := &domain.MemoryContribution{RecordID: rec.ID, Source: domain.SourceDistiller, SessionID: "s-" + string(realm), ContentHash: "h-" + rec.ID, CreatedAt: now}
		if err := d.ApplyObservations(ctx, []domain.ObservationOp{{Create: rec, Contribution: contrib}}); err != nil {
			t.Fatal(err)
		}
	}
	// Scope filters on records.
	for _, tc := range []struct {
		scopes []string
		want   int
	}{{nil, 1}, {domain.ScopesForWard("a"), 2}, {[]string{domain.ScopeOperator}, 3}} {
		page, err := d.ListRecords(ctx, domain.HistoryRequest{Limit: 10, Scopes: tc.scopes})
		if err != nil || len(page.Items) != tc.want {
			t.Fatalf("ListRecords scopes %v: %d records (%v), want %d", tc.scopes, len(page.Items), err, tc.want)
		}
	}
	// Privacy through the entity clause.
	if _, ok, _ := d.ResolveEntity(ctx, "codename", domain.ReadScopes(host(domain.RealmUser))); ok {
		t.Fatal("a private entity is invisible to chat")
	}
	if e, ok, _ := d.ResolveEntity(ctx, "codename", domain.ReadScopes(host(domain.RealmForWard("a")))); !ok || e.Name != "Codename" {
		t.Fatal("a private entity is visible in its own realm")
	}
	if page, err := d.SearchEntities(ctx, domain.EntitySearchRequest{Scopes: domain.ReadScopes(host(domain.RealmUser))}); err != nil {
		t.Fatal(err)
	} else {
		for _, x := range page.Items {
			if x.Name == "Codename" {
				t.Fatal("SearchEntities leaks a private entity to chat")
			}
		}
	}
	// An edge in ward A's realm; the neighbourhood from chat does not traverse it.
	cd, _, _ := d.ResolveEntity(ctx, "codename", []string{domain.ScopeOperator})
	if err := d.CreateRelationship(ctx, &domain.Relationship{ID: "r1", From: cd.ID, To: nv.ID, Type: "related_to", Realm: domain.RealmForWard("a"), Confidence: 0.7, Provenance: host(domain.RealmForWard("a")).Provenance(), CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if sub, err := d.Neighborhood(ctx, cd.ID, 1, nil, 10, domain.ReadScopes(host(domain.RealmForWard("b")))); err != nil || len(sub.Edges) != 0 {
		t.Fatalf("another ward's edge is not there: %+v %v", sub, err)
	}
	if sub, err := d.Neighborhood(ctx, cd.ID, 1, nil, 10, []string{domain.ScopeOperator}); err != nil || len(sub.Edges) != 1 || sub.Edges[0].Realm != domain.RealmForWard("a") {
		t.Fatalf("the operator traverses it, with its realm: %+v %v", sub, err)
	}
	// Dedup is per realm on the real driver too.
	if rec, _, found, err := d.FindActiveByContent(ctx, "user", domain.MemoryKindFact, "prefers concise answers", domain.RealmUser); err != nil || !found || rec.ID != "rec-user" {
		t.Fatalf("same realm match: %+v %v %v", rec, found, err)
	}
	if _, _, found, _ := d.FindActiveByContent(ctx, "user", domain.MemoryKindFact, "prefers concise answers", domain.RealmForWard("a")); found {
		t.Fatal("another realm is not the same statement")
	}
}

// The backfill's driver half: every row with no realm is reported, and
// the decision is written.
func TestRealmBackfillOnTheRealDriver(t *testing.T) {
	requireLadybug(t)
	d, err := Open(t.TempDir(), 384)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = d.Close() }()
	ctx := context.Background()
	now := time.Now().UTC()
	prov := domain.MemoryProvenance{Source: domain.SourceDistiller, SessionID: "s-gone"}
	old := &domain.MemoryRecord{ID: "old", Kind: domain.MemoryKindFact, Subject: "user", Content: "old row", Status: domain.MemoryStatusActive, Confidence: 0.5, Provenance: prov, MentionCount: 1, CreatedAt: now, UpdatedAt: now}
	if err := d.ApplyObservations(ctx, []domain.ObservationOp{{Create: old, Contribution: &domain.MemoryContribution{RecordID: old.ID, Source: domain.SourceDistiller, SessionID: "s-gone", ContentHash: "h-old", CreatedAt: now}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.UpsertEntityByName(ctx, "OldCo", domain.EntityOrganization, domain.EntityOrganization, nil, nil, now); err != nil {
		t.Fatal(err)
	}
	// Simulate pre-realm rows.
	for _, q := range []string{`MATCH (m:Memory) SET m.realm = ''`, `MATCH (e:Entity) SET e.realm = '', e.visible_in = []`} {
		if err := d.exec(ctx, q, nil); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := d.RealmBackfillRows(ctx)
	if err != nil || len(rows.Records) != 1 || rows.Records[0].ID != "old" || rows.Records[0].SessionID != "s-gone" || len(rows.EntityIDs) != 1 {
		t.Fatalf("the unassigned rows: %+v %v", rows, err)
	}
	if err := d.AssignRealms(ctx, domain.RealmAssignment{Records: map[string]domain.MemoryRealm{"old": domain.RealmLegacy}, Entities: map[string]domain.EntityRealm{rows.EntityIDs[0]: {Realm: domain.RealmLegacy, VisibleIn: []domain.MemoryRealm{domain.RealmLegacy}}}}); err != nil {
		t.Fatal(err)
	}
	if rows, err := d.RealmBackfillRows(ctx); err != nil || len(rows.Records)+len(rows.EntityIDs) != 0 {
		t.Fatalf("nothing left unassigned: %+v %v", rows, err)
	}
	if _, _, found, _ := d.FindActiveByContent(ctx, "user", domain.MemoryKindFact, "old row", domain.RealmLegacy); !found {
		t.Fatal("the record is now legacy")
	}
	if _, ok, _ := d.ResolveEntity(ctx, "oldco", nil); !ok {
		t.Fatal("vocabulary stays visible")
	}
}
