package recalleval

import (
	"context"
	"errors"
	"math"
	"os"
	"strings"
	"testing"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

func TestGoldenFloors(t *testing.T) {
	// fake mode by default: the vector result is reported, not enforced.
	// Parallel-safe in real mode too: the one process-wide embedder is built
	// under a sync.Once and fastembed opens a session per call.
	t.Parallel()

	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(suite)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("nDCG@10=%.3f MRR@10=%.3f | vector nDCG@10=%.3f MRR@10=%.3f evaluated=%v (%s)", res.NDCG10, res.MRR10, res.Vector.NDCG10, res.Vector.MRR10, res.Vector.Evaluated, res.Vector.Reason)
	if os.Getenv(RealModeEnv) == "" && (res.Vector.Evaluated || !strings.Contains(res.Vector.Reason, "not evaluated")) {
		t.Fatalf("without %s the vector floors must be reported as not evaluated: %+v", RealModeEnv, res.Vector)
	}
	// Happy-path score pin (F-20 evidence: the fail-closed fix leaves the
	// deterministic golden scores unchanged). Baseline measured pre-fix:
	// nDCG@10=0.829 MRR@10=0.762. memory-recall-embeddings: with MMR active
	// over the fake vectors the fake-mode score is 0.820 — the pin leaves
	// that room; the REAL model scores 0.877.
	if res.NDCG10 < 0.80 {
		t.Fatalf("golden nDCG@10 regressed: %.3f (pin >= 0.80)", res.NDCG10)
	}
	if res.MRR10 < 0.75 {
		t.Fatalf("golden MRR@10 regressed: %.3f (pin >= 0.75)", res.MRR10)
	}
}

func TestRegressionTripsFloor(t *testing.T) {
	t.Parallel()
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// Simulated regression: a corrupted query that matches nothing —
	// its floor must trip (spec "Regression trips the floor").
	for i := range suite.Cases {
		suite.Cases[i].Query = "zzqqxx nothing matches this"
		suite.Cases[i].Floor = 0.5
	}
	if _, err := Run(suite); err == nil {
		t.Fatal("floor violation must fail the run")
	}
}

// --- F-20: embedding backfill fails closed; vector lane participates -----

// failingBackfillSys poisons exactly one stage of the backfill.
type failingBackfillSys struct {
	failFetch bool
	failSave  bool
	fetched   int
	saved     [][]domain.RecordEmbedding
}

func (f *failingBackfillSys) RecordsAwaitingEmbedding(_ context.Context, _ int) ([]string, []string, error) {
	if f.failFetch {
		return nil, nil, errors.New("db exploded")
	}
	f.fetched++
	return []string{"r1", "r2"}, []string{"alpha", "beta"}, nil
}

func (f *failingBackfillSys) SetRecordEmbeddings(_ context.Context, e []domain.RecordEmbedding) error {
	if f.failSave {
		return errors.New("disk full")
	}
	f.saved = append(f.saved, e)
	return nil
}

type errEmbedder struct{}

func (errEmbedder) EmbedQuery(context.Context, string) ([]float64, error) { return nil, nil }
func (errEmbedder) EmbedPassages(context.Context, []string) ([][]float64, error) {
	return nil, errors.New("embedder on fire")
}
func (errEmbedder) Close() error { return nil }

type countingEmbedder struct {
	inner    alaya.Embedder
	queries  int
	passages int
	vectors  int // passages for which EmbedPassages returned non-empty vectors
}

func (c *countingEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	c.queries++
	return c.inner.EmbedQuery(ctx, q)
}

func (c *countingEmbedder) EmbedPassages(ctx context.Context, t []string) ([][]float64, error) {
	c.passages++
	vecs, err := c.inner.EmbedPassages(ctx, t)
	if err == nil && len(vecs) == len(t) {
		for _, v := range vecs {
			if len(v) > 0 {
				c.vectors++
			}
		}
	}
	return vecs, err
}

func (c *countingEmbedder) Close() error { return nil }

func TestBackfillFailsClosedAllThreeStages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	ok := &deterministicEmbedder{}

	// Stage 1: fetch fails.
	err := backfillEmbeddings(ctx, &failingBackfillSys{failFetch: true}, ok)
	if err == nil || !strings.Contains(err.Error(), "backfill (fetch)") {
		t.Fatalf("fetch failure must propagate, got %v", err)
	}
	// Stage 2: embed fails.
	err = backfillEmbeddings(ctx, &failingBackfillSys{}, errEmbedder{})
	if err == nil || !strings.Contains(err.Error(), "backfill (embed)") {
		t.Fatalf("embed failure must propagate, got %v", err)
	}
	// Stage 3: save fails.
	err = backfillEmbeddings(ctx, &failingBackfillSys{failSave: true}, ok)
	if err == nil || !strings.Contains(err.Error(), "backfill (save)") {
		t.Fatalf("save failure must propagate, got %v", err)
	}
}

func TestBackfillHappyPathStoresVectors(t *testing.T) {
	t.Parallel()
	sys := &failingBackfillSys{}
	if err := backfillEmbeddings(context.Background(), sys, &deterministicEmbedder{}); err != nil {
		t.Fatalf("happy path: %v", err)
	}
	if len(sys.saved) != 1 || len(sys.saved[0]) != 2 {
		t.Fatalf("expected 2 stored embeddings, got %+v", sys.saved)
	}
}

// TestVectorLaneParticipates proves the eval actually exercises the
// vector lane: the embedder is consulted at query time (EmbedQuery) and
// at seed time (EmbedPassages) during a real Run.
func TestVectorLaneParticipates(t *testing.T) {
	t.Parallel()
	counting := &countingEmbedder{inner: &deterministicEmbedder{}}
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runWithEmbedder(suite, counting); err != nil {
		t.Fatalf("golden run must pass with the counting embedder: %v", err)
	}
	if counting.passages == 0 {
		t.Fatal("vector lane did not participate: EmbedPassages never called (seed embeddings skipped)")
	}
	if counting.queries == 0 {
		t.Fatal("vector lane did not participate: EmbedQuery never called during Recall")
	}
	if counting.vectors == 0 {
		t.Fatal("vector lane did not participate: EmbedPassages produced no usable vectors")
	}
}

// TestRunPropagatesBackfillFailure proves the WIRING, not just the
// helper: a poisoned embedder makes the real Run return the wrapped
// error (F-20 fail-closed reaches the caller).
func TestRunPropagatesBackfillFailure(t *testing.T) {
	t.Parallel()
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	_, err = runWithEmbedder(suite, errEmbedder{})
	if err == nil || !strings.Contains(err.Error(), "backfill (embed)") {
		t.Fatalf("Run must propagate the poisoned backfill error, got %v", err)
	}
}

// garbageEmbedder poisons BOTH lanes' vector content while staying
// error-free: queries get one constant vector; passages get distinct but
// content-independent vectors.
type garbageEmbedder struct{}

func (g garbageEmbedder) EmbedQuery(_ context.Context, _ string) ([]float64, error) {
	v := make([]float64, 384)
	v[0] = 1
	return v, nil
}
func (g garbageEmbedder) EmbedPassages(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i := range texts {
		v := make([]float64, 384)
		v[i%384] = 1
		out[i] = v
	}
	return out, nil
}
func (g garbageEmbedder) Close() error { return nil }

// ONE garbage-embedding run carries two assertions (the former F-30
// characterization, now a negative proof): the CORE cases are BM25-
// dominated — garbage leaves their scores identical — and the vector-
// discriminating queries FAIL with garbage when their floors are
// enforced (memory-recall-embeddings D-E6).
func TestGarbageEmbeddingsLeaveCoreAndFailVector(t *testing.T) {
	t.Parallel()
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if len(suite.VectorCases) == 0 {
		t.Fatal("the fixture set must carry vector-discriminating queries")
	}
	res, err := run(suite, garbageEmbedder{}, true)
	if err == nil || !strings.Contains(err.Error(), "vector query") {
		t.Fatalf("garbage embeddings must fail the vector floors when they are enforced: %v", err)
	}
	if res == nil || res.Vector.Evaluated != true {
		t.Fatalf("the garbage run must report the vector floors as enforced: %+v", res)
	}
	if res == nil || math.Abs(res.NDCG10-0.829) > 5e-4 || math.Abs(res.MRR10-0.762) > 5e-4 {
		t.Fatalf("the CORE cases must not depend on embeddings (garbage-embedding scores drifted from the pinned BM25-dominated baseline): %+v", res)
	}
}

// TestVectorFixturesDiscriminate: with the REAL model (opt-in,
// `ALAYA_RECALL_REAL=1`) the vector-discriminating queries meet their
// floors; elsewhere the test is skipped with the reason — the fake's
// "not evaluated" shape is asserted by TestGoldenFloors.
func TestVectorFixturesDiscriminate(t *testing.T) {
	t.Parallel()
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	emb, real, err := RealEmbedder()
	if err != nil {
		t.Skipf("real mode unavailable: %v", err)
	}
	if !real {
		t.Skip("set ALAYA_RECALL_REAL=1 on a machine where `zbot daemon setup` has run to exercise the real model")
	}
	res, err := run(suite, emb, true)
	if err != nil {
		t.Fatalf("the real model must meet the vector floors: %v", err)
	}
	if !res.Vector.Evaluated || res.Vector.NDCG10 < 0.5 {
		t.Fatalf("real-mode vector result: %+v", res.Vector)
	}
	t.Logf("real model: vector nDCG@10=%.3f MRR@10=%.3f; core nDCG@10=%.3f", res.Vector.NDCG10, res.Vector.MRR10, res.NDCG10)
}

// The strict mode fails closed on a cold cache (D-E6): `ALAYA_RECALL_REAL=1`
// with a home that has no model cache is an error naming the fix.
func TestStrictModeFailsCold(t *testing.T) {
	t.Setenv(RealModeEnv, "1")
	t.Setenv("ZBOT_HOME", t.TempDir())
	suite, err := Load("fixtures.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(suite); err == nil || !strings.Contains(err.Error(), "cold") {
		t.Fatalf("strict mode with a cold cache must fail: %v", err)
	}
	t.Setenv(RealModeEnv, "bogus")
	if _, err := Run(suite); err == nil || !strings.Contains(err.Error(), "must be empty") {
		t.Fatalf("an unknown mode must fail: %v", err)
	}
}
