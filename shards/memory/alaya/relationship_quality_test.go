package alaya

import (
	"context"
	"errors"
	"strings"
	"testing"

	"zbot/zh/domain"
)

// B9 — evidence by content. A miscounted integer citation is rescued by the
// observation naming both endpoints (basis implied); no citation at all and
// a garbage citation are not; a citation naming neither endpoint is not
// evidence.
func TestEvidenceByContent(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	seed := func(session string, obs []domain.Observation, rel DistillationRelationship) (domain.DistillationOutcome, error) {
		return s.ApplyDistillation(ctx, session, DistillationExtraction{
			Entities:     []DistillationEntity{{Name: "Acme", Type: "organization"}, {Name: "Gizmo", Type: "tool"}},
			Observations: obs, Relationships: []DistillationRelationship{rel},
		}, hostFor(session))
	}
	var acme, gizmo string
	ents := func() (string, string) {
		a, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
		g, _, _ := s.storeSnapshot().ResolveEntity(ctx, "gizmo", []string{domain.ScopeOperator})
		return a.ID, g.ID
	}
	edgeBetween := func() *domain.Relationship {
		sub, _ := s.storeSnapshot().Neighborhood(ctx, acme, 1, []string{"uses"}, 10, []string{domain.ScopeOperator})
		for i := range sub.Edges {
			if (sub.Edges[i].From == acme && sub.Edges[i].To == gizmo) || (sub.Edges[i].From == gizmo && sub.Edges[i].To == acme) {
				return &sub.Edges[i]
			}
		}
		return nil
	}
	obs := []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme shipped the gizmo"}, {Kind: domain.MemoryKindFact, Content: "Acme uses the gizmo in production"}}

	// 1. A miscounted integer (slot 7 of 2) is rescued by the observation naming both endpoints, basis implied.
	out, err := seed("rescued", obs, DistillationRelationship{From: "Acme", To: "Gizmo", Type: "uses", EvidenceSlots: []int{7}, Basis: domain.BasisStated})
	if err != nil || len(out.Relationships) != 1 {
		t.Fatalf("the miscounted citation is rescued: %+v %v", out, err)
	}
	acme, gizmo = ents()
	if e := edgeBetween(); e == nil || e.Confidence != domain.BasisConfidence(domain.BasisImplied) {
		t.Fatalf("rescued at the implied confidence: %+v", e)
	}
	if !hasLine(out.Proposals, "basis implied") {
		t.Fatalf("the rescue is reported: %v", out.Proposals)
	}
	// 2. No citation at all is unsupported — the model offered no evidence.
	if out, err := seed("nocite", obs, DistillationRelationship{From: "Acme", To: "Gizmo", Type: "uses", Basis: domain.BasisStated}); err != nil || len(out.Relationships) != 0 || !hasLine(out.Proposals, "unsupported") {
		t.Fatalf("no citation is never rescued: %+v %v %v", out.Relationships, err, out.Proposals)
	}
	// 3. A garbage citation (an unusable -1) is unsupported too.
	if out, err := seed("garbage", obs, DistillationRelationship{From: "Acme", To: "Gizmo", Type: "uses", EvidenceSlots: []int{-1}, Basis: domain.BasisStated}); err != nil || len(out.Relationships) != 0 {
		t.Fatalf("a garbage citation is never rescued: %+v %v", out.Relationships, err)
	}
	// 4. A citation naming neither endpoint is the model's lazy claim: the edge is kept, at the
	// IMPLIED basis, and the report says why (the live fixture cites "Uses npm as the package
	// manager" for "Acme uses pnpm" — a valid slot, never a stated one).
	other := []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The weather was fine"}, {Kind: domain.MemoryKindFact, Content: "Unrelated note"}}
	out, err = seed("irrelevant", other, DistillationRelationship{From: "Gizmo", To: "Acme", Type: "related_to", EvidenceSlots: []int{0}, Basis: domain.BasisStated})
	if err != nil || len(out.Relationships) != 1 || !hasLine(out.Proposals, "names no endpoint") {
		t.Fatalf("a lazy citation is recorded at the implied basis and reported: %+v %v %v", out.Relationships, err, out.Proposals)
	}
	sub, _ := s.storeSnapshot().Neighborhood(ctx, acme, 1, []string{"related_to"}, 10, []string{domain.ScopeOperator})
	if len(sub.Edges) != 1 || sub.Edges[0].Confidence != domain.BasisConfidence(domain.BasisImplied) {
		t.Fatalf("the lazy-cited edge carries the implied confidence: %+v", sub.Edges)
	}
	// 5. A citation naming one endpoint is evidence (the other may be a pronoun away) — the stated basis holds.
	if out, err := seed("one-sided", []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme relies on it daily"}}, DistillationRelationship{From: "Acme", To: "Gizmo", Type: "related_to", EvidenceSlots: []int{0}, Basis: domain.BasisStated}); err != nil || len(out.Relationships) != 1 {
		t.Fatalf("a citation naming one endpoint is evidence: %+v %v", out.Relationships, err)
	}
}

// B1 v1 — an alias that already names another entity is refused and reported.
func TestAliasCollisionRefusedAndReported(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "NVIDIA", Type: "organization"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA makes GPUs"}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	out, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "NVIDIA Corporation", Type: "organization", Aliases: []string{"NVIDIA", "NVDA"}}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVIDIA Corporation is in Santa Clara"}},
	}, hostFor("s2"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasLine(out.Proposals, `alias "NVIDIA" already names another entity`) {
		t.Fatalf("the collision is reported: %v", out.Proposals)
	}
	corp, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia corporation", []string{domain.ScopeOperator})
	if !ok || len(corp.Aliases) != 1 || corp.Aliases[0] != "nvda" {
		t.Fatalf("only the free alias was added: %+v", corp)
	}
	// The lookup order still resolves "nvidia" to the standalone row — no split got worse.
	if e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "nvidia", []string{domain.ScopeOperator}); !ok || e.Name != "NVIDIA" {
		t.Fatalf("nvidia still names the first entity: %+v", e)
	}
}

// B1 v2 — a declared NAME that is one stored row's alias resolves to that row and the
// batch commits. B1 v1 refused the batch, and on real data that was a dead-letter loop:
// the model declared a variant tag (a stored alias of the base name) on every retry.
func TestDeclaredNameThatIsOneAliasResolvesToItsOwner(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "qwen3-vl", Type: "tool", Aliases: []string{"qwen3-vl:30b"}}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "qwen3-vl reads images", Entities: []string{"qwen3-vl"}}},
	}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	out, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "qwen3-vl:30b", Type: "tool", Aliases: []string{"qwen3-vl"}}, {Name: "pixelforge", Type: "project"}}, // the model's alias names the row the declaration resolved TO
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "pixelforge runs qwen3-vl:30b", Entities: []string{"pixelforge", "qwen3-vl:30b"}}},
		Relationships: []DistillationRelationship{{From: "pixelforge", To: "qwen3-vl:30b", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s2"))
	if err != nil {
		t.Fatalf("a name that is one row's alias must resolve, not refuse: %v", err)
	}
	if !hasLine(out.Proposals, `a stored alias of "qwen3-vl" — resolved to it`) {
		t.Fatalf("the resolution is reported: %v", out.Proposals)
	}
	if hasLine(out.Proposals, `alias "qwen3-vl" already names another entity`) {
		t.Fatalf("an alias naming the row the declaration resolved to is redundant, not a collision: %v", out.Proposals)
	}
	if len(out.Relationships) != 1 {
		t.Fatalf("the edge through the alias spelling is written: %+v", out)
	}
	// ONE row under the alias spelling — bumped by id, never renamed, never duplicated.
	e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "qwen3-vl:30b", []string{domain.ScopeOperator})
	if !ok || e.Name != "qwen3-vl" {
		t.Fatalf("the alias still names its owner, under the owner's name: %+v", e)
	}
	if page, err := s.storeSnapshot().SearchEntities(ctx, domain.EntitySearchRequest{Prefix: "qwen3-vl", Limit: 10}); err != nil || len(page.Items) != 1 {
		t.Fatalf("one qwen3-vl row: %v %+v", err, page.Items)
	}
	owner, _, _ := s.storeSnapshot().ResolveEntity(ctx, "qwen3-vl", []string{domain.ScopeOperator})
	tuner, _, _ := s.storeSnapshot().ResolveEntity(ctx, "pixelforge", []string{domain.ScopeOperator})
	sub, _ := s.storeSnapshot().Neighborhood(ctx, tuner.ID, 1, []string{"uses"}, 10, []string{domain.ScopeOperator})
	var landed bool
	for _, ed := range sub.Edges {
		if (ed.From == tuner.ID && ed.To == owner.ID) || (ed.From == owner.ID && ed.To == tuner.ID) {
			landed = true
		}
	}
	if !landed {
		t.Fatalf("the edge landed on the OWNER row: %+v", sub.Edges)
	}
}

// B1 v2 — a canonical row whose name is ALSO another row's stale alias (live data: `nvda`
// was a row and NVIDIA Corporation's alias). The model's spelling is unambiguous, so the
// batch commits and the collision is a merge candidate for the operator — not a failure
// the model can never fix.
func TestStaleAliasOfAnotherRowIsAMergeCandidateNotAFailure(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "NVDA", Type: "other"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "NVDA is a ticker", Entities: []string{"NVDA"}}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	// The stale state, as the live store had it: a second row carrying the first row's name as an
	// alias. Written through the DRIVER, as the legacy writer did — today's governed upsert
	// refuses that alias (B1 v1), so it can no longer produce this state; it can only inherit it.
	if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: "NVIDIA Corporation", Type: "other", Aliases: []string{"nvda"}}); err != nil {
		t.Fatal(err)
	}
	out, err := s.ApplyDistillation(ctx, "s2", DistillationExtraction{
		Entities:      []DistillationEntity{{Name: "NVDA", Type: "other"}, {Name: "day trader", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "the day trader watches NVDA", Entities: []string{"day trader", "NVDA"}}},
		Relationships: []DistillationRelationship{{From: "day trader", To: "NVDA", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}},
	}, hostFor("s2"))
	if err != nil {
		t.Fatalf("a stale alias of another row must not fail the batch: %v", err)
	}
	if !hasLine(out.Proposals, `"NVDA" is also a stored alias of "NVIDIA Corporation" — merge candidate for the operator`) {
		t.Fatalf("the collision is reported: %v", out.Proposals)
	}
	if len(out.Relationships) != 1 {
		t.Fatalf("the edge is written: %+v", out)
	}
	// The declaration resolved to the CANONICAL row, not to the row that merely aliases it.
	if e, ok, _ := s.storeSnapshot().ResolveEntity(ctx, "nvda", []string{domain.ScopeOperator}); !ok || e.Name != "NVDA" {
		t.Fatalf("nvda still names the canonical row: %+v", e)
	}
}

// A name TWO stored rows claim as an alias is the one alias ambiguity that still refuses:
// the resolver would pick either arbitrarily.
func TestDeclaredNameClaimedByTwoAliasesIsRefused(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	for _, name := range []string{"Alpha One", "Alpha Two"} {
		if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: name, Type: "other", Aliases: []string{"alpha"}}); err != nil { // the legacy writer: a shared alias
			t.Fatal(err)
		}
	}
	_, err := s.ApplyDistillation(ctx, "s3", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "alpha", Type: "other"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "alpha ships", Entities: []string{"alpha"}}},
	}, hostFor("s3"))
	var ae *domain.AlayaError
	if err == nil || !errors.As(err, &ae) || ae.Code != domain.ErrInvalidInput || !strings.Contains(err.Error(), "2 stored entities claim it as an alias") {
		t.Fatalf("a contested alias refuses the batch by name: %v", err)
	}
}

// The claimant probe and the resolver share ONE normalization — the store's. With a
// different one (trim + lowercase) a declaration spelled `alpha  one` missed both rows
// whose alias is stored as `alpha one`, and the two-claimant refusal that depends on the
// probe let the resolver pick one arbitrarily: the silent merge (reviewer, 23ffb77).
func TestContestedAliasIsRefusedHoweverTheNameIsSpelled(t *testing.T) {
	// Neither row's canonical name is the alias, so both store it (a row never
	// carries its own name as an alias).
	for _, spelling := range []string{"alpha  one", " alpha\u00a0one ", "ALPHA ONE", "Alpha One"} {
		s := newTestSystem(t)
		ctx := context.Background()
		for _, name := range []string{"AlphaX", "AlphaY"} {
			if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: name, Type: "other", Aliases: []string{"alpha one"}}); err != nil {
				t.Fatal(err)
			}
		}
		_, err := s.ApplyDistillation(ctx, "s", DistillationExtraction{
			Entities:     []DistillationEntity{{Name: spelling, Type: "other"}},
			Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "alpha one ships", Entities: []string{spelling}}},
		}, hostFor("s"))
		var ae *domain.AlayaError
		if err == nil || !errors.As(err, &ae) || ae.Code != domain.ErrInvalidInput || !strings.Contains(err.Error(), "2 stored entities claim it as an alias") {
			t.Fatalf("%q: a contested alias refuses however it is spelled: %v", spelling, err)
		}
	}
}

// An endpoint the batch did not declare binds to a known entity only when the spelling has
// exactly ONE claimant the write can see. ResolveEntity returns the first of several: a
// spelling two rows claim is skipped and reported, never bound to an arbitrary one — and a
// single claimant is reported by the ROW it bound, not just by the spelling.
func TestUndeclaredEndpointBindsOnlyToOneClaimantAndNamesTheRow(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// The legacy state: two rows carry "alpha one" as an alias (neither is its name).
	for _, name := range []string{"AlphaX", "AlphaY"} {
		if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: name, Type: "other", Aliases: []string{"alpha one"}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "Beta", Type: "other"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Beta ships", Entities: []string{"Beta"}}}}, hostFor("s1")); err != nil {
		t.Fatal(err)
	}
	seed := func(session string) {
		t.Helper()
		if _, err := s.ApplyDistillation(ctx, session, DistillationExtraction{Entities: []DistillationEntity{{Name: "Alice", Type: "person"}},
			Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice is a person", Entities: []string{"Alice"}}}}, hostFor(session)); err != nil {
			t.Fatal(err)
		}
	}
	seed("s2")
	// Two claimants: skipped, neither row bound.
	out, err := s.ApplyDistillation(ctx, "s3", DistillationExtraction{Entities: []DistillationEntity{{Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice knows alpha one", Entities: []string{"Alice", "alpha one"}}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "alpha one", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("s3"))
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Relationships) != 0 || !hasLine(out.Proposals, "neither declared by this extraction nor a known entity") {
		t.Fatalf("a spelling two rows claim is not bound: %+v %v", out.Relationships, out.Proposals)
	}
	// One claimant: bound, and the report names the row.
	out, err = s.ApplyDistillation(ctx, "s4", DistillationExtraction{Entities: []DistillationEntity{{Name: "Alice", Type: "person"}},
		Observations:  []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Alice uses Beta", Entities: []string{"Alice", "Beta"}}},
		Relationships: []DistillationRelationship{{From: "Alice", To: "Beta", Type: "uses", EvidenceSlots: []int{0}, Basis: domain.BasisStated}}}, hostFor("s4"))
	if err != nil || len(out.Relationships) != 1 {
		t.Fatalf("a single claimant binds: %+v %v", out, err)
	}
	if !hasLine(out.Proposals, "endpoint resolved to a known entity: Beta → Beta") {
		t.Fatalf("the report names the bound row: %v", out.Proposals)
	}
}

// An alias another row also claims is refused even when the first row ResolveEntity returns
// is the declaration's own — the check asks every claimant, not the first hit.
func TestAliasContestedByAnotherRowIsRefusedWhoeverIsFoundFirst(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// AlphaX owns "alpha" today; a legacy row, AlphaY, carries it too.
	for _, name := range []string{"AlphaX", "AlphaY"} {
		if _, err := s.storeSnapshot().UpsertEntity(ctx, domain.EntityUpsert{Name: name, Type: "other", Aliases: []string{"alpha"}}); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.ApplyDistillation(ctx, "s1", DistillationExtraction{Entities: []DistillationEntity{{Name: "AlphaX", Type: "other", Aliases: []string{"alpha"}}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "AlphaX ships", Entities: []string{"AlphaX"}}}}, hostFor("s1"))
	if err != nil {
		t.Fatal(err)
	}
	if !hasLine(out.Proposals, `alias "alpha" already names another entity (AlphaY); not added`) {
		t.Fatalf("an alias another row claims is refused, naming that row: %v", out.Proposals)
	}
}
