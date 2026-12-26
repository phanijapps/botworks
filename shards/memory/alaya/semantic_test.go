package alaya

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

// A deterministic embedder for tests: a bag of hashed words (content words
// only) — two statements sharing most words are close, disjoint ones far.
type hashEmbedder struct{}

func (hashEmbedder) vec(text string) []float64 {
	v := make([]float64, 384) // the schema's dimension (FLOAT[384]) — the real driver checks it
	for _, w := range strings.Fields(textutil_normalize(text)) {
		if len(w) < 4 { // content words only — the toy drops "the", "and", "npm"
			continue
		}
		h := 0
		for _, r := range w {
			h = (h*31 + int(r)) % 384
		}
		v[h] += 1
	}
	n := 0.0
	for _, x := range v {
		n += x * x
	}
	if n > 0 {
		for i := range v {
			v[i] /= math.Sqrt(n)
		}
	}
	return v
}

func (hashEmbedder) EmbedQuery(_ context.Context, q string) ([]float64, error) {
	return hashEmbedder{}.vec(q), nil
}
func (hashEmbedder) EmbedPassages(_ context.Context, ts []string) ([][]float64, error) {
	out := make([][]float64, 0, len(ts))
	for _, t := range ts {
		out = append(out, hashEmbedder{}.vec(t))
	}
	return out, nil
}
func (hashEmbedder) Close() error { return nil }

func textutil_normalize(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == ' ' {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	return b.String()
}

// The fake's vector lane needs the stored embeddings: seed them as the
// producer would.
func embedAll(t *testing.T, s *System) {
	t.Helper()
	emb := s.Embedder()
	if emb == nil {
		t.Fatal("no embedder")
	}
	for {
		ids, texts, err := s.storeSnapshot().RecordsLackingEmbeddings(context.Background(), 50)
		if err != nil || len(ids) == 0 {
			return
		}
		vecs, err := emb.EmbedPassages(context.Background(), texts)
		if err != nil {
			t.Fatal(err)
		}
		var batch []domain.RecordEmbedding
		for i, id := range ids {
			batch = append(batch, domain.RecordEmbedding{RecordID: id, Embedding: vecs[i]})
		}
		if err := s.storeSnapshot().SetEmbeddings(context.Background(), batch); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSemanticDedupMergesNearAndTargetsCorrections(t *testing.T) {
	s := newTestSystem(t)
	s.SetEmbedder(hashEmbedder{})
	ctx := context.Background()
	host := hostFor("u1")
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager"}}, host); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The weekly report covers solar module pricing in India"}}, host); err != nil {
		t.Fatal(err)
	}
	embedAll(t, s)
	// X1: the same statement in other words merges — a second source at last.
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as a package manager"}}, hostFor("u2"))
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionMerged || res[0].Record.MentionCount != 2 || !strings.Contains(res[0].Note, "other words") {
		t.Fatalf("a paraphrase merges: %+v %v", res, err)
	}
	if res[0].Record.Confidence <= baseConfidence {
		t.Fatalf("the confidence converged: %v", res[0].Record.Confidence)
	}
	// X1: near, short of a merge — a new record naming its near duplicate.
	embedAll(t, s)
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager for reports"}}, hostFor("u3"))
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionCreated || res[0].Related == "" || !strings.Contains(res[0].Note, "near duplicate") {
		t.Fatalf("a near duplicate is created and named: %+v %v", res, err)
	}
	// X2: a correction at 0.816 (four shared words over six) is BELOW the target bar — the live
	// calibration's wrong target scored 0.813 — and is recorded untargeted, its neighbour intact.
	embedAll(t, s)
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Content: "Correction: no longer uses pnpm as the package manager"}}, hostFor("u4"))
	if err != nil || len(res) != 1 || res[0].Related != "" || !containsStr(res[0].Record.Tags, "correction:untargeted") {
		t.Fatalf("a correction at 0.82 is untargeted: %+v %v", res, err)
	}
	// X2: at 0.894 (the live right target scored 0.885) a correction names its target and supersedes it.
	embedAll(t, s)
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Content: "Uses pnpm as the package manager, corrected"}}, hostFor("u4b"))
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionCreated || res[0].Related == "" || !strings.Contains(res[0].Note, "correction targets") {
		t.Fatalf("a correction targets: %+v %v", res, err)
	}
	old, err := s.storeSnapshot().GetRecord(ctx, res[0].Related)
	if err != nil || old.Status != domain.MemoryStatusSuperseded || old.SupersededBy != res[0].Record.ID || res[0].Record.Supersedes != old.ID {
		t.Fatalf("the target is superseded by the correction: %+v %v %+v", old, err, res[0].Record)
	}
	// X2: a correction with nothing near is recorded and flagged untargeted.
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Content: "Quantum flux capacitors remain unproven"}}, hostFor("u5"))
	if err != nil || len(res) != 1 || !containsStr(res[0].Record.Tags, "correction:untargeted") || !strings.Contains(res[0].Note, "without a target") {
		t.Fatalf("an untargeted correction is flagged: %+v %v", res[0].Record.Tags, err)
	}
}

func TestSemanticDedupColdModelIsTheExactMatchWorld(t *testing.T) {
	s := newTestSystem(t) // no embedder
	ctx := context.Background()
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as the package manager"}}, hostFor("u1")); err != nil {
		t.Fatal(err)
	}
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Uses pnpm as a package manager"}}, hostFor("u2"))
	if err != nil || res[0].Disposition != domain.DispositionCreated || res[0].Related != "" {
		t.Fatalf("a cold model: an exact-match world, no near duplicates claimed: %+v %v", res[0], err)
	}
}

func TestMentionCountsAreHonest(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	// Two observations list Acme in ONE batch: mention_count grows by two.
	if _, err := s.ApplyDistillation(ctx, "b1", DistillationExtraction{
		Entities: []DistillationEntity{{Name: "Acme", Type: "organization"}},
		Observations: []domain.Observation{
			{Kind: domain.MemoryKindFact, Content: "Acme makes widgets", Entities: []string{"Acme"}},
			{Kind: domain.MemoryKindFact, Content: "Acme is in Mumbai", Entities: []string{"Acme"}},
		},
	}, hostFor("b1")); err != nil {
		t.Fatal(err)
	}
	acme, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
	if acme.MentionCount != 2 {
		t.Fatalf("born with the two observations that list it: %d", acme.MentionCount)
	}
	// A later batch that lists it once more: three.
	if _, err := s.ApplyDistillation(ctx, "b2", DistillationExtraction{
		Entities:     []DistillationEntity{{Name: "Acme", Type: "organization"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Acme ships globally", Entities: []string{"Acme"}}},
	}, hostFor("b2")); err != nil {
		t.Fatal(err)
	}
	acme, _, _ = s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
	if acme.MentionCount != 3 {
		t.Fatalf("one more mention: %d", acme.MentionCount)
	}
	// Recompute says what the active records say (the live graph counted batches).
	// A stored count from the old rule is planted through the driver's own bump path:
	// the fake directly, the real one through an upsert with an inflated Mentions.
	if fake, ok := s.storeSnapshot().(*fakeDriver); ok {
		fake.mu.Lock()
		fake.entities[acme.ID].MentionCount = 7
		fake.mu.Unlock()
	} else if _, err := s.storeSnapshot().UpsertEntityByName(ctx, "Acme", domain.EntityOrganization, domain.EntityOrganization, nil, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RecomputeEntityCounts(ctx); err != nil || n < 1 {
		t.Fatalf("at least one entity recomputed: %d %v", n, err)
	}
	after, _, _ := s.storeSnapshot().ResolveEntity(ctx, "acme", []string{domain.ScopeOperator})
	if after.MentionCount != 3 {
		t.Fatalf("recomputed to the records' count: %d", after.MentionCount)
	}
}

func dreamHostFor(realm domain.MemoryRealm) domain.AlayaHostContext {
	return domain.AlayaHostContext{Source: domain.SourceDream, AgentID: "dream", Realm: realm, SessionID: "dream:" + string(realm), ExecutionID: "e-dream"}
}

// A dream briefing is a digest quoting whole source lines: two entities' briefings
// score 0.95–0.99 against each other on the live model, and a briefing echoes the
// correction it quotes at 0.84. None of that may reach the lane — a dream record is
// never a near duplicate, never a correction's target, and a dream write never merges.
func TestDreamRecordsAreInvisibleToTheLane(t *testing.T) {
	s := newTestSystem(t)
	s.SetEmbedder(hashEmbedder{})
	ctx := context.Background()
	dream := dreamHostFor(domain.RealmUser)
	const line = "India manufactures solar modules for the European market"
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: line}}, dream); err != nil {
		t.Fatal(err)
	}
	embedAll(t, s)
	// 1. The same statement from the distiller: a NEW record, not a merge, not even "near".
	res, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: line}}, hostFor("u1"))
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionCreated || res[0].Related != "" || res[0].Record.MentionCount != 1 {
		t.Fatalf("a briefing is nobody's near duplicate: %+v %v", res, err)
	}
	// 2. A correction in the words of a line ONLY a briefing holds (0.894 to it on the toy):
	// untargeted — the briefing is not superseded. (The distiller's own twin of a line, by
	// contrast, is a legitimate target — step 1's twin is corrected by step 3.)
	const briefed = "The monsoon crop forecast was revised upward again"
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: briefed}}, dream); err != nil {
		t.Fatal(err)
	}
	embedAll(t, s)
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindCorrection, Content: briefed + ", corrected"}}, hostFor("u2"))
	if err != nil || len(res) != 1 || res[0].Related != "" || !containsStr(res[0].Record.Tags, "correction:untargeted") {
		t.Fatalf("a briefing is never a correction's target: %+v %v", res, err)
	}
	// 3. A dream write that repeats a distiller record verbatim: created, never merged into it.
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Prefers concise answers with code examples"}}, hostFor("u3")); err != nil {
		t.Fatal(err)
	}
	embedAll(t, s)
	res, err = s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "Prefers concise answers with code examples"}}, dream)
	if err != nil || len(res) != 1 || res[0].Disposition != domain.DispositionCreated || res[0].Related != "" {
		t.Fatalf("a dream write does not use the lane: %+v %v", res, err)
	}
}
