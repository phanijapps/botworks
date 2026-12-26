// Package alaya is the mind-field — the core the harness uses to
// continuously evolve. One capability, two first-class domains: memory
// (experiential, subject-centric records about the user) and knowledge
// (the entity/relationship graph of the user's world), persisted in ONE
// LadybugDB database at <data-dir>/alaya/ (driver: internal/ladybug).
//
// Boundaries: imports only kernel packages downward (zh/domain,
// shards/engine/config, zh/eventbus); no kernel package imports alaya
// back — the composition root (cmd) wires it. Conversations never write
// alaya directly: session content arrives only as distilled artifacts
// from the distillation job through the trusted seam (design D10).
package alaya

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"zbot/zh/domain"
)

// driver is the package-private storage seam. Implementations live in
// subpackages (internal/ladybug for production, fakes in tests). All
// methods are storage-shaped: no merge/confidence/revision policy here —
// that logic lives in the service layer so every driver behaves
// identically. Multi-statement mutations are COMPOSITE methods that
// commit atomically (review round 2: no partial writes on failure).
type driver interface {
	Close() error

	// Memory records.
	// ApplyObservations atomically persists a WHOLE remember batch: every
	// create (record + lists + links + contribution) and every merge
	// (bump + links + contribution) commits in one transaction — a
	// failure on item N rolls back items 1..N-1 (review round 3).
	ApplyObservations(ctx context.Context, ops []domain.ObservationOp) error
	// Supersede atomically flips old to superseded and persists the
	// revision record with its contribution.
	Supersede(ctx context.Context, oldID string, newRec *domain.MemoryRecord, contribution *domain.MemoryContribution) error
	GetRecord(ctx context.Context, id string) (domain.MemoryRecord, error)
	// FindActiveByContent matches subject+kind+normalized content against
	// ACTIVE records (merge check) and SUPERSEDED records (resurrection
	// check). Returns the match and its status; ok=false when none.
	FindActiveByContent(ctx context.Context, subject string, kind domain.MemoryKind, normalizedContent string, realm domain.MemoryRealm) (rec domain.MemoryRecord, status domain.MemoryStatus, ok bool, err error)
	ListRecords(ctx context.Context, req domain.HistoryRequest) (domain.Page[domain.MemoryRecord], error)
	// SearchRecords is the keyword lane: native Okapi BM25 over
	// normalized_content, filters applied before truncation.
	SearchRecords(ctx context.Context, req domain.RecallRequest) (domain.Page[domain.MemoryRecord], error)
	// VectorSearch is the vector lane: drivers without embedding support
	// return an empty page, not an error.
	VectorSearch(ctx context.Context, embedding []float64, limit int) ([]domain.VectorHit, error)
	// RecordsMentioning pages records referencing one entity (graph lane
	// and dossier records page).
	RecordsMentioning(ctx context.Context, entityID string, limit int, cursor string, scopes []string) (domain.Page[domain.MemoryRecord], error)

	// Evidence ledger.
	GetContribution(ctx context.Context, identity string) (domain.MemoryContribution, bool, error)
	ListContributions(ctx context.Context, recordID string) ([]domain.MemoryContribution, error)

	// Distillation markers (trusted host): checkpoint state for the
	// distiller, keyed by session id — lives with the writer, zbot.db
	// stays conversations-only.
	MarkDistilled(ctx context.Context, sessionID string, attempts int, deadLetter bool) error
	// MarkDistillationFailure is MarkDistilled for a FAILED attempt, carrying
	// why (A3) — the only marker the distiller's failure path writes; the
	// success marker is written inside ApplyDistillation's transaction.
	MarkDistillationFailure(ctx context.Context, sessionID string, attempts int, deadLetter bool, reason, errorCode string) error
	// ClearDistillationMarker removes a FAILED session's marker so the next
	// pass distils it again (the operator's re-queue, A4). A success marker
	// is terminal and is never cleared through the service (it refuses).
	ClearDistillationMarker(ctx context.Context, sessionID string) error
	DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error)
	// The realm backfill (R1): every row with no realm yet, and the write
	// of the service's decision. Idempotent by construction.
	RealmBackfillRows(ctx context.Context) (domain.RealmBackfill, error)
	AssignRealms(ctx context.Context, a domain.RealmAssignment) error
	// Operator forget (R4): hard deletes with reference cleanup; an
	// unknown id is a not-found refusal.
	ForgetRecord(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetEntity(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetRelationship(ctx context.Context, id string) (domain.ForgetCounts, error)
	ForgetRealm(ctx context.Context, realm domain.MemoryRealm) (domain.ForgetCounts, error)
	// C2: the resource index's superseded tombstones — deleted with their
	// contributions; the count is returned.
	PruneSupersededResourceRows(ctx context.Context) (int, error)
	// B4: mention_count recomputed from the active records that list each
	// entity (one bounded pass at boot); the number of entities recomputed.
	RecomputeEntityCounts(ctx context.Context) (int, error)
	// The dream's bookkeeping (knowledge-graph F): when a realm last
	// dreamed (via the marker "dream:<realm>"), how many records and
	// distilled sessions exist in it, and when the newest was created —
	// the trigger's inputs.
	RecordCounts(ctx context.Context, realm domain.MemoryRealm) (records, sessions int, newest time.Time, err error)
	// TouchRecalled stamps the records a recall returned (the stale rule's clock).
	TouchRecalled(ctx context.Context, ids []string, now time.Time) error
	// NeverRecalled lists a realm's active first-hand records no recall has
	// returned, created before `before` — what the dream may flag stale.
	NeverRecalled(ctx context.Context, realm domain.MemoryRealm, before time.Time, limit int) ([]domain.MemoryRecord, error)
	// AddTags adds tags to records in place (a flag, never a revision).
	AddTags(ctx context.Context, ids []string, tags ...string) error
	// RedundantEvidence names the records of `ids` that back a relationship
	// another record backs too: evidence the graph no longer needs them for
	// alone (the dream's `consolidated` flag — memory that has become
	// long-term knowledge).
	RedundantEvidence(ctx context.Context, ids []string) ([]string, error)
	// MergeRecords folds `from` into `into` with the write path's merge
	// semantics (the dream's realm-wide X1): `into` is confirmed — mention
	// count, last_confirmed_at, confidence converges — gains `from`'s entities
	// and contributions, and `from` is superseded by it. A merge moves
	// evidence, adds none.
	MergeRecords(ctx context.Context, from, into string, now time.Time) error
	// RemoveTags takes tags off records in place — a dismissed flag.
	RemoveTags(ctx context.Context, ids []string, tags ...string) error
	// ApplyCorrection makes an existing record the correction of `older`: the
	// older statement is superseded and its validity ends now; the correction
	// names it, takes the given confidence (the operator's decision), and its
	// tags become drop removed and add appended.
	ApplyCorrection(ctx context.Context, candidate, older string, confidence float64, drop, add []string, now time.Time) error
	// RecordRealms lists every realm that holds an active record — the
	// realms a dream can read, whatever realm their entities are filed under.
	RecordRealms(ctx context.Context) ([]domain.MemoryRealm, error)
	// The ontology registry (knowledge-ontology D-O1): reads, and the
	// writes the service layer drives — never agent-facing.
	ListOntologyTypes(ctx context.Context, kind, status string, limit int, cursor string) (domain.OntologyTypePage, error)
	GetOntologyType(ctx context.Context, id string) (domain.OntologyType, []domain.TypeProposal, bool, error)
	ResolveOntologyType(ctx context.Context, kind domain.OntologyKind, nameOrAlias string) (domain.OntologyType, bool, error)
	OntologyAncestors(ctx context.Context, id string) ([]string, error)
	CountOntologyTypes(ctx context.Context, status domain.OntologyStatus) (int, error)
	RecordProposals(ctx context.Context, proposals []domain.TypeProposal) error
	InsertProposedType(ctx context.Context, t domain.OntologyType) error
	SetOntologyStatus(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error
	// The transaction-scoped variants: only inside the driver's withTx
	// (ApplyDistillation holds the lock for the whole session).
	RecordProposalsLocked(ctx context.Context, proposals []domain.TypeProposal) error
	InsertProposedTypeLocked(ctx context.Context, t domain.OntologyType) error
	SetOntologyStatusLocked(ctx context.Context, id string, status domain.OntologyStatus, origin domain.OntologyOrigin, decidedBy string) error
	MarkDistilledLocked(ctx context.Context, sessionID string, attempts int, deadLetter bool) error
	DistilledLocked(ctx context.Context, sessionID string) (bool, int, bool, error)
	// Distilled is the driver-locking marker read for preparation (before
	// the transaction); the transaction rechecks through DistilledLocked.
	Distilled(ctx context.Context, sessionID string) (bool, int, bool, error)
	// UpsertEntity is the service's typed upsert with a resolved reference
	// (EntityUpsert.ID): the row's id is looked up first, then the name.
	UpsertEntity(ctx context.Context, e domain.EntityUpsert) (domain.Entity, error)
	// Relationship evidence (distill-relations D-R2, D-R5): the agent's
	// connect in ONE transaction (the verb validated, endpoints resolved,
	// the edge, the unit), the edge read, the bounded contribution page,
	// the derived summary for a set of edges, record hydration, and the
	// declaration resolver's claimant listing.
	ConnectObserved(ctx context.Context, req domain.ConnectRequest, host domain.AlayaHostContext) (domain.Relationship, []string, error)
	GetRelationship(ctx context.Context, id string) (domain.Relationship, bool, error)
	ListRelationships(ctx context.Context, limit int) ([]domain.Relationship, error)
	ListRelationshipContributions(ctx context.Context, relID string, limit int) ([]domain.RelationshipContribution, bool, error)
	FillRelationshipSummary(ctx context.Context, rels []domain.Relationship) error
	RecordsFor(ctx context.Context, units []domain.RelationshipContribution, max int) (map[string]domain.MemoryRecord, error)
	EntityClaimants(ctx context.Context, spellings []string) (map[string]domain.EntityClaims, error)
	// ApplyDistillation commits a session's batch whole or not at all
	// (knowledge-ontology D-O9).
	ApplyDistillation(ctx context.Context, b domain.DistillationBatch) (domain.DistillationOutcome, error)

	// Embeddings (trusted host writes only).
	SetEmbeddings(ctx context.Context, embeddings []domain.RecordEmbedding) error
	// RecordsLackingEmbeddings pages records awaiting the producer.
	RecordsLackingEmbeddings(ctx context.Context, limit int) (ids, contents []string, err error)
	// CountRecordsLackingEmbeddings counts them (health's `pending`).
	CountRecordsLackingEmbeddings(ctx context.Context) (int, error)
	// EmbeddingsFor returns stored embeddings for MMR (missing ids omitted).
	EmbeddingsFor(ctx context.Context, ids []string) (map[string][]float64, error)

	// Knowledge graph.
	UpsertEntityByName(ctx context.Context, name string, root, ontologyType domain.EntityType, aliases []string, confidence *float64, now time.Time) (domain.Entity, error)
	// RetypeEntity sets an existing entity's precise type and root (the
	// operator's correction surface, B2); not-found is an error.
	RetypeEntity(ctx context.Context, id string, precise, root domain.EntityType) error
	// MergeEntities folds one entity into another in one transaction (B1 v3):
	// records, edges with their units, counts and aliases move; the folded
	// row is deleted. ErrNotFound for an unknown id, ErrInvalidInput for a
	// self-merge.
	MergeEntities(ctx context.Context, from, to string) (domain.MergeOutcome, error)
	ResolveEntity(ctx context.Context, ref string, scopes []string) (domain.Entity, bool, error)
	SearchEntities(ctx context.Context, req domain.EntitySearchRequest) (domain.Page[domain.Entity], error)
	FindRelationship(ctx context.Context, from, to, relType string) (domain.Relationship, bool, error)
	CreateRelationship(ctx context.Context, rel *domain.Relationship) error
	UpdateRelationshipConfidence(ctx context.Context, id string, confidence float64) error
	Neighborhood(ctx context.Context, entityID string, depth int, types []string, limit int, scopes []string) (domain.Subgraph, error)
}

// System is the alaya capability: one handle implementing both seams.
// Construct with Open (local LadybugDB provider).
type System struct {
	store driver
	bus   domain.EventBus // optional; events are best-effort
	// mu serializes logical read-modify-write mutations (evidence
	// uniqueness, confidence convergence, revision decisions) across
	// goroutines; the driver lock serializes statements only.
	mu sync.Mutex
	// worker is the background embedding producer (nil when off).
	worker *embedWorker
	// names is the graph lane's entity name/alias index (C1), rebuilt on
	// demand after any entity or ontology write. It has its own lock: the
	// recall pipeline reads it WITHOUT the system lock.
	names   nameIndex
	namesMu sync.Mutex
	// closed is set by Close before the store is nilled; a tick that
	// sees it (through storeSnapshot) stops without touching the driver.
	closed bool
	// recall holds the pipeline tuning (config-driven).
	recall domain.RecallSettings
	// embedder is the optional producer (nil = keyword+graph recall), in an
	// atomic cell: the write path reads it INSIDE the system lock (X1), so
	// the read must not take the lock again.
	embedder atomic.Value // holds embedderCell
	// reranker is the optional cross-encoder stage (nil = degraded).
	reranker Reranker
}

// ConfigureRecall sets the pipeline tuning. Per-knob semantics: a zero
// (or absent) knob takes its calibrated default — partial overrides
// never zero out other lanes (review finding: all-or-nothing defaults
// silently killed lanes).
func (s *System) ConfigureRecall(cfg domain.RecallSettings) {
	d := domain.DefaultRecallSettings()
	if cfg.WeightKeyword == 0 {
		cfg.WeightKeyword = d.WeightKeyword
	}
	if cfg.WeightVector == 0 {
		cfg.WeightVector = d.WeightVector
	}
	if cfg.WeightGraph == 0 {
		cfg.WeightGraph = d.WeightGraph
	}
	if cfg.BlendRecency == 0 {
		cfg.BlendRecency = d.BlendRecency
	}
	if cfg.BlendConfidence == 0 {
		cfg.BlendConfidence = d.BlendConfidence
	}
	if cfg.BlendMentions == 0 {
		cfg.BlendMentions = d.BlendMentions
	}
	if cfg.RecencyHalfLifeDays == 0 {
		cfg.RecencyHalfLifeDays = d.RecencyHalfLifeDays
	}
	if cfg.MMRLambda == 0 {
		cfg.MMRLambda = d.MMRLambda
	}
	if cfg.RerankTop == 0 {
		cfg.RerankTop = d.RerankTop
	}
	s.recall = cfg
}

// SetEmbedder attaches the producer (nil = off). Under the lock: recall
// reads it under the same lock (memory-recall-embeddings D-E5).
func (s *System) SetEmbedder(e Embedder) {
	if e != nil {
		e = &lockedEmbedder{e: e} // one lock around the model: the worker, recall and the write path (X1)
	}
	s.embedder.Store(embedderCell{e: e})
}

// embedderCell is what the atomic holds (a nil interface cannot be stored).
type embedderCell struct{ e Embedder }

// Embedder returns the attached producer (nil = off), under the lock.
func (s *System) Embedder() Embedder {
	if v, ok := s.embedder.Load().(embedderCell); ok {
		return v.e
	}
	return nil
}

// storeSnapshot returns the driver for a read, or nil once the system
// is closing — the worker's only way to the driver.
func (s *System) storeSnapshot() driver {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	return s.store
}

// RecordsAwaitingEmbedding exposes the producer queue (harness +
// tooling use of the trusted seam).
func (s *System) RecordsAwaitingEmbedding(ctx context.Context, limit int) ([]string, []string, error) {
	drv := s.storeSnapshot()
	if drv == nil {
		return nil, nil, closedErr
	}
	return drv.RecordsLackingEmbeddings(ctx, limit)
}

// SetReranker attaches the cross-encoder stage (nil = degraded mode).
func (s *System) SetReranker(r Reranker) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reranker = r
}

// Reranker returns the attached cross-encoder stage (nil = degraded).
func (s *System) Reranker() Reranker {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reranker
}

// closedErr marks the system unavailable after Close.
var closedErr = domain.NewAlayaError(domain.ErrUnavailable, "alaya system is closed")

// Close stops the producer (waiting for a batch in flight) and releases
// the storage driver; subsequent tool calls degrade with a typed
// unavailable error. The order matters: the store is nilled first so a
// new tick stops at its snapshot, then the worker is joined while the
// driver is still open (its last write succeeds), then the driver
// closes (memory-recall-embeddings D-E5). The embedder's MODEL is
// deliberately not closed here: a recall's EmbedQuery may still be in
// flight on another goroutine, and the runtime's DestroyEnvironment
// unloads the shared library under live sessions (a native
// use-after-free). Process exit reclaims it; only a single-threaded
// owner (the setup step, the harness) closes an embedder.
func (s *System) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	drv := s.store
	s.store = nil
	s.embedder.Store(embedderCell{}) // recall sees "off" from here on; the model itself stays (see above)
	s.mu.Unlock()
	s.StopEmbedWorker()
	if drv == nil {
		return nil
	}
	return drv.Close()
}
