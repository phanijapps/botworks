// Package recalleval is the recall evaluation harness: a golden fixture
// set (queries with expected records and floors), a seeded-database
// runner over the real LadybugDB driver, and nDCG@10 / MRR@10 /
// presence metrics. `task test:alaya:recall` runs it; floors gate
// recall-affecting changes (spec alaya-recall "Evaluation harness with
// floors").
package recalleval

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// Fixture is one golden query. ExpectIDs are CONTENT SUBSTRINGS
// (case-insensitive), not record ids.
type Fixture struct {
	Query     string   `yaml:"query"`
	ExpectIDs []string `yaml:"expect_ids"`
	Floor     float64  `yaml:"floor"` // min nDCG@10
}

// Suite is the fixture file.
type Suite struct {
	Seed  []SeedRecord `yaml:"seed"`
	Cases []Fixture    `yaml:"cases"`
	// VectorCases are paraphrase queries with no lexical overlap with
	// their expected records: only the vector lane can find them. Their
	// floors are asserted when the harness runs the real model.
	VectorCases []Fixture `yaml:"vector_cases"`
	Floors      struct {
		NDCG10 float64 `yaml:"ndcg_at_10"`
		MRR10  float64 `yaml:"mrr_at_10"`
	} `yaml:"floors"`
}

// SeedRecord is one record to seed before evaluation.
type SeedRecord struct {
	Kind    string `yaml:"kind"`
	Content string `yaml:"content"`
	Subject string `yaml:"subject,omitempty"`
}

// Load reads a fixture file.
func Load(path string) (*Suite, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("recalleval: read %s: %w", path, err)
	}
	var s Suite
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("recalleval: parse %s: %w", path, err)
	}
	return &s, nil
}

// Result carries one run's metrics.
type Result struct {
	NDCG10 float64
	MRR10  float64
	// Vector holds the vector-discriminating queries' metrics;
	// Evaluated is false when they ran with the deterministic fake (the
	// numbers are then informational only — the fake cannot paraphrase).
	Vector VectorResult
}

// VectorResult is the vector-discriminating queries' outcome.
type VectorResult struct {
	NDCG10    float64
	MRR10     float64
	Evaluated bool // the real model ran and the floors were enforced
	Reason    string
}

// deterministicEmbedder produces stable content-derived vectors: shared
// tokens pull records together, so near-duplicate fixtures cluster and
// MMR/vector fusion are actually under test.
type deterministicEmbedder struct{}

func (deterministicEmbedder) EmbedQuery(ctx context.Context, q string) ([]float64, error) {
	return contentVector(q, 0), nil
}
func (deterministicEmbedder) EmbedPassages(ctx context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, 0, len(texts))
	for _, t := range texts {
		out = append(out, contentVector(t, 1))
	}
	return out, nil
}
func (deterministicEmbedder) Close() error { return nil }

func contentVector(s string, bias int) []float64 {
	v := make([]float64, 384)
	for _, r := range s {
		v[int(r)%384]++
	}
	v[bias%384] += 0.5
	n := 0.0
	for _, x := range v {
		n += x * x
	}
	if n == 0 {
		return v
	}
	for i := range v {
		v[i] /= n
	}
	return v
}

// backfillSystem is the slice of alaya.System the embedding backfill
// needs — an interface so tests can poison each call deterministically.
type backfillSystem interface {
	RecordsAwaitingEmbedding(ctx context.Context, limit int) (ids []string, contents []string, err error)
	SetRecordEmbeddings(ctx context.Context, embeddings []domain.RecordEmbedding) error
}

// backfillEmbeddings stores vectors for every seeded record lacking one.
// All three stages fail closed (F-20): a swallowed error here would let
// the eval pass on BM25 alone while claiming the vector lane ran.
func backfillEmbeddings(ctx context.Context, sys backfillSystem, emb alaya.Embedder) error {
	ids, contents, err := sys.RecordsAwaitingEmbedding(ctx, 256)
	if err != nil {
		return fmt.Errorf("recalleval: embedding backfill (fetch): %w", err)
	}
	if len(ids) == 0 {
		return nil
	}
	vecs, err := emb.EmbedPassages(ctx, contents)
	if err != nil {
		return fmt.Errorf("recalleval: embedding backfill (embed): %w", err)
	}
	stored := make([]domain.RecordEmbedding, 0, len(ids))
	for i, id := range ids {
		stored = append(stored, domain.RecordEmbedding{RecordID: id, Embedding: vecs[i]})
	}
	if err := sys.SetRecordEmbeddings(ctx, stored); err != nil {
		return fmt.Errorf("recalleval: embedding backfill (save): %w", err)
	}
	return nil
}

// RealModeEnv is how the harness picks its embedder (memory-recall-
// embeddings D-E6): "" — the deterministic fake (the plain `go test`,
// the budget gate); "auto" — the real model when it is installed under
// the home, else the fake (vector floors not evaluated, loudly); "1" —
// the real model, and a missing cache or runtime is a FAILURE
// (`task test:alaya:recall:real`). The real model is opt-in by the
// task, never by cache presence alone: an ONNX init inside
// `go test ./...` would eat the suite's budget.
const RealModeEnv = "ALAYA_RECALL_REAL"

// RealEmbedder resolves the real model per RealModeEnv: the embedder
// when it should run, whether it is real, and an error in strict mode
// with a cold cache.
func RealEmbedder() (alaya.Embedder, bool, error) {
	switch os.Getenv(RealModeEnv) {
	case "", "0":
		return nil, false, nil
	case "auto", "1":
	default:
		return nil, false, fmt.Errorf("recalleval: %s must be empty, \"auto\" or \"1\" (got %q)", RealModeEnv, os.Getenv(RealModeEnv))
	}
	// The harness's config loader is not a dependency of this shard. The
	// home is the daemon's own env contract (ZBOT_HOME > ~/.zbot); the
	// model is the domain default unless the operator pins one for this
	// run via env. The daemon passes its configured model in production;
	// the floors harness only needs a model to evaluate against.
	home := os.Getenv("ZBOT_HOME")
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return nil, false, fmt.Errorf("recalleval: resolve home: %w", err)
		}
		home = filepath.Join(home, ".zbot")
	}
	model := os.Getenv("KARTA_EMBED_MODEL")
	if model == "" {
		model = domain.DefaultMemoryEmbeddingModel
	}
	cache := alaya.EmbedModelDir(home)
	if !alaya.EmbedModelCacheWarm(model, cache) || !alaya.ORTInstalled(home) {
		if os.Getenv(RealModeEnv) == "1" {
			return nil, false, fmt.Errorf("recalleval: strict mode but the embedding model cache is cold or its runtime is not installed under %s — run `zbot daemon setup`", home)
		}
		return nil, false, nil
	}
	// ONE real embedder per test process, never closed: the runtime's
	// environment is a process-wide unsynchronized global, and a second
	// NewFlagEmbedding racing the first (parallel tests) is a -race
	// report or an "already initialized" error; DestroyEnvironment
	// unloads the shared library under live sessions. Process exit
	// reclaims it (G1 P1).
	var initErr error
	realOnce.Do(func() {
		alaya.UseORTLibrary(home)
		realEmbedder, initErr = alaya.NewFastEmbedder(model, cache)
	})
	if initErr != nil {
		return nil, false, fmt.Errorf("recalleval: real embedder: %w", initErr)
	}
	return realEmbedder, true, nil
}

var (
	realOnce     sync.Once
	realEmbedder alaya.Embedder
)

// Run evaluates per RealModeEnv: the real model when asked for and warm
// (vector floors enforced), else the deterministic fake.
func Run(suite *Suite) (*Result, error) {
	emb, real, err := RealEmbedder()
	if err != nil {
		return nil, err
	}
	if real {
		return run(suite, emb, true) // the real model: the vector floors are enforced; never closed here
	}
	return run(suite, &deterministicEmbedder{}, false)
}

// runWithEmbedder is Run with an injectable embedder — tests pass
// counting/garbage/failing doubles WITHOUT global mutable state
// (parallel tests each own their embedder). It seeds a fresh temp
// alaya database and evaluates every fixture; the vector cases' floors
// are NOT enforced here (a double proves plumbing, not the lane's
// quality — run(…, true) enforces them).
func runWithEmbedder(suite *Suite, embedder alaya.Embedder) (*Result, error) {
	return runCases(suite, embedder, false, false)
}

// run evaluates the core and the vector cases; enforceVector decides
// whether the vector floors fail the run (only the real model's run
// does; the deterministic fake never gets them enforced even when asked
// — it cannot paraphrase).
func run(suite *Suite, embedder alaya.Embedder, enforceVector bool) (*Result, error) {
	return runCases(suite, embedder, enforceVector, true)
}

// runCases is run with a switch for the vector cases: the plumbing tests
// (a double, a poisoned backfill) skip them — they cost real LadybugDB
// queries per run and say nothing those tests are about.
func runCases(suite *Suite, embedder alaya.Embedder, enforceVector, withVector bool) (*Result, error) {
	parent, err := os.MkdirTemp("", "alaya-recalleval-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(parent) }()
	sys, err := alaya.Open(parent+"/alaya", alaya.Options{})
	if err != nil {
		return nil, err
	}
	defer func() { _ = sys.Close() }()
	sys.ConfigureRecall(domain.DefaultRecallSettings())
	// The embedder is the run's choice: the deterministic fake by default,
	// the real model under ALAYA_RECALL_REAL=1 (memory-recall-embeddings;
	// F-30 — "the lane runs but never ranks" — is closed: the index's
	// rows are ordered by distance now).
	sys.SetEmbedder(embedder)
	_, isFake := embedder.(*deterministicEmbedder)
	ctx := context.Background() // ctx-ok: eval-harness root (test infrastructure)
	host := domain.AlayaHostContext{Source: domain.SourceAgent, SessionID: "eval", AgentID: "eval"}

	// Embed everything seeded (the vector lane needs stored vectors).
	// Done after seeding via the trusted seam below.
	obs := make([]domain.Observation, 0, len(suite.Seed))
	for _, s := range suite.Seed {
		obs = append(obs, domain.Observation{
			Kind:    domain.MemoryKind(s.Kind),
			Content: s.Content,
			Subject: s.Subject,
		})
	}
	if _, err := sys.Remember(ctx, obs, host); err != nil {
		return nil, fmt.Errorf("recalleval: seed: %w", err)
	}
	// Backfill embeddings through the trusted seam. Every failure is
	// FATAL: silently skipping here would score BM25 only while claiming
	// the vector lane ran (final-gate finding — the harness fails closed).
	if err := backfillEmbeddings(ctx, sys, embedder); err != nil {
		return nil, err
	}

	ndcgCore, mrrCore, err := evaluate(ctx, sys, host, suite.Cases, "", true)
	if err != nil {
		return nil, err
	}
	res := &Result{NDCG10: ndcgCore, MRR10: mrrCore}
	if suite.Floors.NDCG10 > 0 && res.NDCG10 < suite.Floors.NDCG10 {
		return nil, fmt.Errorf("recalleval: aggregate nDCG@10 %.3f below floor %.3f", res.NDCG10, suite.Floors.NDCG10)
	}
	if suite.Floors.MRR10 > 0 && res.MRR10 < suite.Floors.MRR10 {
		return nil, fmt.Errorf("recalleval: aggregate MRR@10 %.3f below floor %.3f", res.MRR10, suite.Floors.MRR10)
	}
	// The vector-discriminating queries: evaluated always (the numbers
	// are reported), their floors enforced only with the real model —
	// the deterministic fake cannot paraphrase, so a failure with it
	// would say nothing about the lane.
	enforce := enforceVector && !isFake
	var ndcgVec, mrrVec float64
	var verr error
	if withVector {
		ndcgVec, mrrVec, verr = evaluate(ctx, sys, host, suite.VectorCases, "vector", enforce)
	}
	res.Vector = VectorResult{NDCG10: ndcgVec, MRR10: mrrVec, Evaluated: enforce}
	if verr != nil {
		// an enforced floor that tripped: the result is still returned so a
		// test can read the core metrics of the very same run
		return res, verr
	}
	switch {
	case enforce:
	case len(suite.VectorCases) == 0:
		res.Vector.Reason = "no vector-discriminating queries in the fixture set"
	default:
		res.Vector.Reason = fmt.Sprintf("not evaluated: the deterministic fake embedder ran (%s unset, or the model/runtime not installed) — `task test:alaya:recall:real` runs the real model", RealModeEnv)
	}
	return res, nil
}

// evaluate runs every case; with enforce, each case's per-query floor
// fails the run. label names the case family in errors.
func evaluate(ctx context.Context, sys *alaya.System, host domain.AlayaHostContext, cases []Fixture, label string, enforce bool) (float64, float64, error) {
	var ndcgs, mrrs []float64
	for _, fx := range cases {
		page, err := sys.Recall(ctx, domain.RecallRequest{Query: fx.Query, Limit: 10}, host)
		if err != nil {
			return 0, 0, fmt.Errorf("recalleval: %squery %q: %w", labelWithSpace(label), fx.Query, err)
		}
		ranks := make([]int, 0, len(fx.ExpectIDs)) // 1-based rank per expect
		for _, want := range fx.ExpectIDs {
			for i, h := range page.Items {
				if contains(h.Record.Content, want) {
					ranks = append(ranks, i+1)
					break
				}
			}
		}
		ndcgs = append(ndcgs, ndcg(ranks, len(fx.ExpectIDs)))
		mrrs = append(mrrs, mrr(ranks))
		if enforce && fx.Floor > 0 && ndcgs[len(ndcgs)-1] < fx.Floor {
			return 0, 0, fmt.Errorf("recalleval: %squery %q nDCG@10 %.3f below floor %.3f", labelWithSpace(label), fx.Query, ndcgs[len(ndcgs)-1], fx.Floor)
		}
	}
	if len(ndcgs) == 0 {
		return 0, 0, nil
	}
	return mean(ndcgs), mean(mrrs), nil
}

// ndcg computes normalized DCG@k against the ideal ranking (all
// expected found = perfect).
func ndcg(ranks []int, totalExpected int) float64 {
	if totalExpected == 0 || len(ranks) == 0 {
		return 0
	}
	dcg := 0.0
	for _, r := range ranks {
		dcg += 1 / math.Log2(float64(r)+1)
	}
	idcg := 0.0
	for i := 1; i <= len(ranks); i++ {
		idcg += 1 / math.Log2(float64(i)+1)
	}
	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

func mrr(ranks []int) float64 {
	if len(ranks) == 0 {
		return 0
	}
	best := ranks[0]
	for _, r := range ranks {
		if r < best {
			best = r
		}
	}
	return 1 / float64(best)
}

func mean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range xs {
		s += x
	}
	return s / float64(len(xs))
}

func contains(haystack, needle string) bool {
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

func labelWithSpace(label string) string {
	if label == "" {
		return ""
	}
	return label + " "
}
