// Copied by reference from the donor's domain/memory.go — the memory
// contract: what shards/memory and zh/eventbus name, and what those names
// reference. Nothing here is copied ahead of a caller.

package domain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"
)

// Basis values say how an edge was established, from stated to inferred.
const (
	BasisStated         = "stated"
	BasisImplied        = "implied"
	BasisInferred       = "inferred" // a candidate — never written as a fact
	BasisAgentAssertion = "agent_assertion"
	BasisUnrecorded     = "unrecorded" // a legacy edge's summary entry
)

// RelationshipContribution is the provenance record of one asserted edge.
type RelationshipContribution struct {
	ID            string           `json:"id"`
	RelID         string           `json:"rel_id"`
	Provenance    MemoryProvenance `json:"provenance"`
	RecordIDs     []string         `json:"record_ids"`
	Basis         string           `json:"basis"`
	RequestedType string           `json:"requested_type,omitempty"` // a pending relation type written under its accepted parent
	AssertedFrom  string           `json:"asserted_from"`
	AssertedTo    string           `json:"asserted_to"`
	CreatedAt     time.Time        `json:"created_at"`
	Records       []MemoryRecord   `json:"records,omitempty"` // hydrated on reads only
}

// Provenance folds the host context into the provenance stamped on what
// this call writes.
func (c AlayaHostContext) Provenance() MemoryProvenance {
	return MemoryProvenance{
		Source:      c.Source,
		SessionID:   c.SessionID,
		ExecutionID: c.ExecutionID,
		AgentID:     c.AgentID,
		MessageSeq:  c.MessageSeq,
	}
}

// AlayaHostContext is who is calling the memory host and from where — the
// source, the session/execution, the agent — plus the caller's query
// embedding for recall.
type AlayaHostContext struct {
	Source      MemorySource
	SessionID   string
	ExecutionID string
	AgentID     string
	MessageSeq  *int64
	// QueryEmbedding is host-supplied per recall call (never agent input).
	QueryEmbedding []float64
}

// MemorySource names who wrote a record (agent, user or distiller).
type MemorySource string

// MemoryProvenance is stamped on every record and edge: its source and the
// session, execution, agent and message it came from.
type MemoryProvenance struct {
	Source      MemorySource `json:"source"`
	SessionID   string       `json:"session_id,omitempty"`
	ExecutionID string       `json:"execution_id,omitempty"`
	AgentID     string       `json:"agent_id,omitempty"`
	MessageSeq  *int64       `json:"message_seq,omitempty"`
}

// MemoryContribution is one write's attribution: the record, the writer,
// the content hash — so later writes can be credited per source.
type MemoryContribution struct {
	RecordID    string       `json:"record_id"`
	Source      MemorySource `json:"source"`
	SessionID   string       `json:"session_id,omitempty"`
	ExecutionID string       `json:"execution_id,omitempty"`
	MessageSeq  *int64       `json:"message_seq,omitempty"`
	// ContentHash is both the identity and the key (source, session,
	// execution, message seq, subject, kind, normalized content).
	ContentHash string    `json:"content_hash"`
	CreatedAt   time.Time `json:"created_at"`
}

// ConvergeConfidence moves a confidence toward 1 by alpha per confirmation,
// clamped to [0, 1].
func ConvergeConfidence(c, alpha float64) float64 {
	if c < 0 {
		c = 0
	}
	if c > 1 {
		c = 1
	}
	next := c + (1-c)*alpha
	if next > 1 {
		next = 1
	}
	return next
}

// DefaultConfidenceAlpha is the default per-confirmation confidence step.
const DefaultConfidenceAlpha = 0.3

// ConnectRequest asks to connect two entities with a relation.
type ConnectRequest struct {
	From       string   `json:"from"`
	To         string   `json:"to"`
	Type       string   `json:"type"`
	Confidence *float64 `json:"confidence,omitempty"`
}

// EntityUpsert creates or updates an entity by name, id or alias.
type EntityUpsert struct {
	ID           string     `json:"id,omitempty"` // the resolved row's id when the caller already resolved the reference: looked up FIRST
	Name         string     `json:"name"`
	Type         EntityType `json:"type,omitempty"`          // the root (the seven)
	OntologyType EntityType `json:"ontology_type,omitempty"` // the precise registry key ("" = the root)
	Aliases      []string   `json:"aliases,omitempty"`
	Confidence   *float64   `json:"confidence,omitempty"`
}

// EntityType names an entity's type at either altitude (knowledge-ontology
// D-O4): `Entity.Type` is the coarse root — one of the seven below, the
// taxonomy's fixed top level; `Entity.OntologyType` is the precise
// registry entry's key, a root or a descendant. Both are snake_case keys.
type EntityType string

// Valid reports whether s is one of the defined sources.
func (s MemorySource) Valid() bool {
	return s == SourceAgent || s == SourceUser || s == SourceDistiller
}

// MemorySource values — who wrote the record.
const (
	SourceAgent     MemorySource = "agent"
	SourceUser      MemorySource = "user"
	SourceDistiller MemorySource = "distiller"
)

// RecallLane names a recall path (the lane a request asks the store to take).
type RecallLane string

// EntitySearchRequest looks entities up by prefix and/or type.
type EntitySearchRequest struct {
	Prefix string `json:"prefix,omitempty"`
	// Type filters by the coarse root.
	Type EntityType `json:"type,omitempty"`
	// OntologyType filters by the precise type OR any of its descendants
	// (the service expands it into Keys; knowledge-ontology D-O4).
	OntologyType EntityType `json:"ontology_type,omitempty"`
	Keys         []string   `json:"keys,omitempty"` // the expanded precise-type keys (host-set)
	Limit        int        `json:"limit,omitempty"`
}

// ExploreRequest asks for an entity's neighborhood to a depth.
type ExploreRequest struct {
	Target string   `json:"target"` // entity name, alias, or id — else subject
	Depth  int      `json:"depth,omitempty"`
	Types  []string `json:"types,omitempty"`
	Limit  int      `json:"limit,omitempty"`
}

// Dossier is the explore answer: the entity, its records and its neighborhood.
type Dossier struct {
	Entity       *Entity            `json:"entity,omitempty"`
	Subject      *string            `json:"subject,omitempty"`
	Records      Page[MemoryRecord] `json:"records"`
	Neighborhood Subgraph           `json:"neighborhood"`
}

// DistillationMarker is a session's distillation bookkeeping (attempts,
// dead-letter, time) — the "done" marker and the retry state in one row.
type DistillationMarker struct {
	Attempts   int       `json:"attempts"`
	DeadLetter bool      `json:"dead"`
	At         time.Time `json:"at"`
}

// ObservationOp is one change an observation makes to a record: create it,
// merge into it, raise its confidence, attach entities, or credit a source.
type ObservationOp struct {
	// Create is set for new records.
	Create *MemoryRecord
	// MergeID is set for merges into an existing record.
	MergeID       string
	NewConfidence float64
	LastConfirmed time.Time
	Updated       time.Time
	AddEntities   []string
	Contribution  *MemoryContribution
}

// MemoryRecord is one memory: a typed subject/content pair with confidence,
// status and provenance.
type MemoryRecord struct {
	ID              string           `json:"id"`
	Kind            MemoryKind       `json:"kind"`
	Subject         string           `json:"subject"`
	Content         string           `json:"content"`
	Tags            []string         `json:"tags,omitempty"`
	Confidence      float64          `json:"confidence"`
	Status          MemoryStatus     `json:"status"`
	Supersedes      string           `json:"supersedes,omitempty"`
	SupersededBy    string           `json:"superseded_by,omitempty"`
	Entities        []string         `json:"entities,omitempty"`
	Provenance      MemoryProvenance `json:"provenance"`
	MentionCount    int64            `json:"mention_count"`
	LastConfirmedAt *time.Time       `json:"last_confirmed_at,omitempty"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// MemoryKind is a record's kind (fact, preference, …).
type MemoryKind string

// MemoryStatus is the record lifecycle: active -> superseded via Revise is
// the only transition; nothing deletes.
type MemoryStatus string

// Observation is one thing to remember: kind, content, optional subject
// (default "user"), tags, confidence and the entity names it mentions.
type Observation struct {
	Kind       MemoryKind `json:"kind"`
	Content    string     `json:"content"`
	Subject    string     `json:"subject,omitempty"` // default "user"
	Tags       []string   `json:"tags,omitempty"`
	Confidence *float64   `json:"confidence,omitempty"`
	Entities   []string   `json:"entities,omitempty"` // names or ids
}

// RememberResult says what Remember did with one observation and the
// record it touched.
type RememberResult struct {
	Disposition RememberDisposition `json:"disposition"`
	Record      *MemoryRecord       `json:"record,omitempty"`
}

// RememberDisposition is what a write did: created a record, merged into
// one, or ignored the observation as superseded.
type RememberDisposition string

// ReviseRequest supersedes one active record with new content — the only
// retirement path; nothing is deleted.
type ReviseRequest struct {
	Supersedes string      `json:"supersedes"`
	Kind       *MemoryKind `json:"kind,omitempty"`
	Content    string      `json:"content"`
	Tags       []string    `json:"tags,omitempty"`
	Confidence *float64    `json:"confidence,omitempty"`
}

// RecallRequest is a hybrid recall query: the text plus optional
// kind/tag/subject/entity/time filters and a page size.
type RecallRequest struct {
	Query             string       `json:"query"`
	Kinds             []MemoryKind `json:"kinds,omitempty"`
	Tags              []string     `json:"tags,omitempty"`
	Subject           string       `json:"subject,omitempty"`
	EntityIDs         []string     `json:"entity_ids,omitempty"`
	Since             *time.Time   `json:"since,omitempty"`
	Until             *time.Time   `json:"until,omitempty"`
	Limit             int          `json:"limit,omitempty"`
	IncludeSuperseded bool         `json:"include_superseded,omitempty"`
}

// RecallSettings tunes recall: the lane weights of the fused ranking, the
// utility blend, recency decay, MMR diversity and the rerank stage.
type RecallSettings struct {
	// Lane weights for RRF (keyword, vector, graph).
	WeightKeyword float64
	WeightVector  float64
	WeightGraph   float64
	// Utility blend: final = fused x (1 + aR.recency + aC.conf + aM.ln(1+mentions)).
	BlendRecency    float64
	BlendConfidence float64
	BlendMentions   float64
	// RecencyHalfLifeDays for exponential decay.
	RecencyHalfLifeDays float64
	// MMR lambda (0=pure relevance, 1=pure diversity); 0 disables.
	MMRLambda float64
	// Rerank enables the cross-encoder stage when a reranker is present.
	Rerank bool
	// RerankTop is the candidate count fed to the reranker.
	RerankTop int
}

// Entity is a knowledge-graph node: a typed, normalized name with aliases
// and mention stats.
type Entity struct {
	ID              string     `json:"id"`
	Type            EntityType `json:"type"`                    // the coarse root (one of the seven) — unchanged, non-breaking
	OntologyType    EntityType `json:"ontology_type,omitempty"` // the precise registry entry's key (empty = the root)
	Name            string     `json:"name"`
	NormalizedName  string     `json:"normalized_name"`
	Aliases         []string   `json:"aliases,omitempty"`
	Confidence      float64    `json:"confidence"`
	MentionCount    int64      `json:"mention_count"`
	LastMentionedAt *time.Time `json:"last_mentioned_at,omitempty"`
}

// Relationship is a typed, directed edge between two entities, with its
// provenance and the derived support summary.
type Relationship struct {
	ID         string           `json:"id"`
	From       string           `json:"from"` // entity id
	To         string           `json:"to"`   // entity id
	Type       string           `json:"type"` // a registry relation key for new writes; a legacy label is grandfathered on reads
	Confidence float64          `json:"confidence"`
	Provenance MemoryProvenance `json:"provenance"`
	CreatedAt  time.Time        `json:"created_at"`
	// The derived summary (distill-relations D-R5): corroboration, never
	// probability. Filled by the store's summary query; zero on a bare
	// write result.
	Support          int            `json:"support"`
	Basis            map[string]int `json:"basis"` // counts by basis; "unrecorded" for a legacy edge with no contribution
	FirstSupportedAt time.Time      `json:"first_supported_at"`
	LastSupportedAt  time.Time      `json:"last_supported_at"`
	TypeStatus       string         `json:"type_status"` // accepted | proposed | retired | unregistered
	TypeDefinition   string         `json:"type_definition,omitempty"`
}

// Subgraph is a slice of the graph: nodes and the edges among them.
type Subgraph struct {
	Nodes []Entity       `json:"entities,omitempty"`
	Edges []Relationship `json:"relationships,omitempty"`
}

// RecallHit is one recalled record with its fused score and the lanes
// that found it.
type RecallHit struct {
	Record MemoryRecord `json:"record"`
	Score  float64      `json:"score"`
	Lanes  []RecallLane `json:"lanes"`
}

// HistoryRequest filters and pages the chronological audit view of records.
type HistoryRequest struct {
	Subject     string       `json:"subject,omitempty"`
	Kinds       []MemoryKind `json:"kinds,omitempty"`
	Tags        []string     `json:"tags,omitempty"`
	Since       *time.Time   `json:"since,omitempty"`
	Until       *time.Time   `json:"until,omitempty"`
	IDs         []string     `json:"ids,omitempty"`
	ActiveOnly  bool         `json:"active_only,omitempty"`
	NewestFirst bool         `json:"newest_first,omitempty"`
	Cursor      string       `json:"cursor,omitempty"`
	Limit       int          `json:"limit,omitempty"`
}

// VectorHit is a vector-lane candidate: a record id and its similarity.
type VectorHit struct {
	RecordID string  `json:"record_id"`
	Score    float64 `json:"score"`
}

// RecordEmbedding pairs a record with its embedding vector.
type RecordEmbedding struct {
	RecordID  string    `json:"record_id"`
	Embedding []float64 `json:"embedding"`
}

// TypeStatus values — what the registry says about a relationship's type.
const (
	TypeStatusAccepted     = "accepted"
	TypeStatusProposed     = "proposed"
	TypeStatusRetired      = "retired"
	TypeStatusUnregistered = "unregistered"
)

// RecallLane values — the retrieval lanes a recall may fuse.
const (
	LaneKeyword RecallLane = "keyword"
	LaneVector  RecallLane = "vector"
	LaneGraph   RecallLane = "graph"
)

// MemoryStore is the record-side memory seam: write, recall, revise, the
// audit view and the trusted embedding write. The memory shard
// implements it.
type MemoryStore interface {
	// Remember writes a bounded, all-or-nothing batch of observations.
	Remember(ctx context.Context, observations []Observation, host AlayaHostContext) ([]RememberResult, error)
	// Recall answers a ranked hybrid query with lane attribution.
	Recall(ctx context.Context, req RecallRequest, host AlayaHostContext) (Page[RecallHit], error)
	// Revise supersedes one active record (the only retirement path).
	Revise(ctx context.Context, req ReviseRequest, host AlayaHostContext) (MemoryRecord, error)
	// History returns the chronological audit view.
	History(ctx context.Context, req HistoryRequest) (Page[MemoryRecord], error)
	// GetRecord reads one record by id (seam-level direct read).
	GetRecord(ctx context.Context, id string) (MemoryRecord, error)
	// Contributions returns the durable evidence ledger for a record.
	Contributions(ctx context.Context, recordID string) ([]MemoryContribution, error)
	// SetRecordEmbeddings is a trusted host embedding write.
	SetRecordEmbeddings(ctx context.Context, embeddings []RecordEmbedding) error
}

// KnowledgeGraph is the entity/relationship seam: connect, find, explore
// and the trusted entity write.
type KnowledgeGraph interface {
	// Connect idempotently upserts one typed relationship; endpoints are
	// names or ids, missing entities are created by name.
	Connect(ctx context.Context, req ConnectRequest, host AlayaHostContext) (Relationship, error)
	// FindEntities searches names and aliases by prefix and type.
	FindEntities(ctx context.Context, req EntitySearchRequest) (Page[Entity], error)
	// About returns the dossier bridge for one target.
	About(ctx context.Context, req ExploreRequest) (Dossier, error)
	// UpsertEntity is the trusted host entity write (never agent-facing).
	UpsertEntity(ctx context.Context, req EntityUpsert) (Entity, error)
}

// EntityClaims is what a spelling claims in the store: the entities whose
// canonical name it is, and the entities that carry it as an alias
// (distill-relations D-R3 — the declaration resolver refuses a spelling
// that is only another row's alias).
type EntityClaims struct {
	Canonical []string
	Aliases   []string
}

// ContributionIdentity is the stable key of one write — source, session,
// execution, message, subject, kind, content — so the same write
// contributes once.
func ContributionIdentity(source MemorySource, sessionID, executionID string, messageSeq *int64, subject string, kind MemoryKind, normalizedContent string) string {
	h := sha256.Sum256([]byte(fmt.Sprintf("%s\x1f%s\x1f%s\x1f%s\x1f%s\x1f%s\x1f%s",
		source, sessionID, executionID, seqString(messageSeq), subject, kind, normalizedContent)))
	return hex.EncodeToString(h[:16])
}

// AlayaError is a typed memory error: a code the caller can branch on, a
// message and optional detail.
type AlayaError struct {
	Code    AlayaErrorCode `json:"code"`
	Message string         `json:"message"`
	Detail  string         `json:"detail,omitempty"`
}

// AlayaErrorCode is the typed code an AlayaError carries.
type AlayaErrorCode string

// Explore's default and maximum depth.
const (
	ExploreDefaultDepth = 1
	ExploreMaxDepth     = 3
)

// MemoryKind values — the record kinds alaya stores.
const (
	MemoryKindFact        MemoryKind = "fact"
	MemoryKindPreference  MemoryKind = "preference"
	MemoryKindCorrection  MemoryKind = "correction"
	MemoryKindObservation MemoryKind = "observation"
	MemoryKindProcedure   MemoryKind = "procedure"
)

// AlayaErrorCode values — typed alaya error codes.
const (
	ErrInvalidInput AlayaErrorCode = "invalid_input"
	ErrNotFound     AlayaErrorCode = "not_found"
	ErrConflict     AlayaErrorCode = "conflict"
	ErrUnavailable  AlayaErrorCode = "unavailable"
)

const (
	// MemoryKindResourceSkill indexes a registry skill.
	MemoryKindResourceSkill MemoryKind = "resource_skill"
	// MemoryKindResourceAgent indexes a delegatable registry agent.
	MemoryKindResourceAgent MemoryKind = "resource_agent"
	// MemoryKindResourceMCPTool indexes a probed MCP tool.
	MemoryKindResourceMCPTool MemoryKind = "resource_mcp_tool"
)

// Clamp01 clamps x into [0, 1].
func Clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

// RememberDisposition values — what Remember did to the record.
const (
	DispositionCreated           RememberDisposition = "created"
	DispositionMerged            RememberDisposition = "merged"
	DispositionIgnoredSuperseded RememberDisposition = "ignored_superseded"
)

// MemoryStatus values — a record lifecycle state.
const (
	MemoryStatusActive     MemoryStatus = "active"
	MemoryStatusSuperseded MemoryStatus = "superseded"
)

// Recall's default and maximum page size.
const (
	RecallDefaultLimit = 10
	RecallMaxLimit     = 100
)

// Page is one page of a cursor-paged result: the items plus the cursor for
// the next page (empty = this was the last).
type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// EntityType values — the seven seed roots of the taxonomy (knowledge-graph
// node kinds).
const (
	EntityPerson       EntityType = "person"
	EntityProject      EntityType = "project"
	EntityTool         EntityType = "tool"
	EntityOrganization EntityType = "organization"
	EntityPlace        EntityType = "place"
	EntityConcept      EntityType = "concept"
	EntityOther        EntityType = "other"
)

// DecodeAlayaWrite decodes a write payload strictly: an unknown or
// malformed field is an invalid_input error that names the fields the
// payload takes (the struct's own JSON names, so no schema is copied).
func DecodeAlayaWrite(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		if strings.Contains(err.Error(), "unknown field") {
			return NewAlayaError(ErrInvalidInput, "unknown or malformed field: %v — this payload takes: %s", err, acceptedFields(v))
		}
		return NewAlayaError(ErrInvalidInput, "unknown or malformed field: %v", err)
	}
	return nil
}

// acceptedFields lists the JSON field names of v's struct (v or a pointer
// to it), in order; untagged and `-` fields are not payload fields.
func acceptedFields(v any) string {
	t := reflect.TypeOf(v)
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || t.Kind() != reflect.Struct {
		return "(none)"
	}
	var names []string
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "(none)"
	}
	return strings.Join(names, ", ")
}

// NewAlayaError builds a typed memory error with a formatted message.
func NewAlayaError(code AlayaErrorCode, format string, args ...any) *AlayaError {
	return &AlayaError{Code: code, Message: fmt.Sprintf(format, args...)}
}

type multiProvider struct{ providers []Provider }

func seqString(seq *int64) string {
	if seq == nil {
		return ""
	}
	return fmt.Sprintf("%d", *seq)
}

func (e *AlayaError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("alaya %s: %s (%s)", e.Code, e.Message, e.Detail)
	}
	return fmt.Sprintf("alaya %s: %s", e.Code, e.Message)
}

// The ontology's bounds: proposals per session, accepted and pending type caps,
// type-tree depth, distinct sessions before auto-acceptance, name and
// definition length limits.
const (
	MaxProposalsPerSession = 3   // proposed_types per extraction
	MaxAcceptedTypes       = 128 // across both kinds
	MaxPendingTypes        = 64  // proposals awaiting promotion, across both kinds
	MaxTypeDepth           = 3   // edges below a root
	PromotionVotes         = 3   // distinct sessions before auto-acceptance
	TypeNameMax            = 48
	TypeDefinitionMax      = 240
)

// IsRoot reports whether e is one of the seven seed roots.
func (e EntityType) IsRoot() bool {
	switch e {
	case EntityPerson, EntityProject, EntityTool, EntityOrganization, EntityPlace, EntityConcept, EntityOther:
		return true
	}
	return false
}

// The two ontology kinds.
const (
	KindEntity   OntologyKind = "entity"
	KindRelation OntologyKind = "relation"
)

// BasisConfidence is the initial confidence a basis earns: stated 0.9,
// implied 0.7, anything else 0.6.
func BasisConfidence(basis string) float64 {
	switch basis {
	case BasisStated:
		return 0.9
	case BasisImplied:
		return 0.7
	default:
		return 0.6
	}
}

// OntologyOrigin values: the seed roots, pre-registry names, distillation
// proposals and operator-accepted types.
const (
	OriginSeed     OntologyOrigin = "seed"     // the seven + ten roots
	OriginLegacy   OntologyOrigin = "legacy"   // a name stored before the registry existed
	OriginProposal OntologyOrigin = "proposal" // grown by distillation, promoted by votes
	OriginUser     OntologyOrigin = "user"     // accepted by the operator before promotion
)

// OntologyStatus values: proposed (votes only), accepted (usable), retired
// (no new assignments; historical reads keep it).
const (
	TypeProposed OntologyStatus = "proposed"
	TypeAccepted OntologyStatus = "accepted"
	TypeRetired  OntologyStatus = "retired"
)

// DefaultMemoryEmbeddingModel is the embedding model the memory shard uses
// unless config names one.
const DefaultMemoryEmbeddingModel = "BAAI/bge-small-en-v1.5"

// StrongerBasis returns the better-evidenced of two bases
// (stated > implied > other).
func StrongerBasis(a, b string) string {
	rank := func(s string) int {
		switch s {
		case BasisStated:
			return 3
		case BasisImplied:
			return 2
		default:
			return 1
		}
	}
	if rank(a) >= rank(b) {
		return a
	}
	return b
}

// DefaultRecallSettings is the calibrated recall configuration used when
// none is set.
func DefaultRecallSettings() RecallSettings {
	return RecallSettings{
		WeightKeyword: 1.0, WeightVector: 1.0, WeightGraph: 0.8,
		BlendRecency: 0.3, BlendConfidence: 0.15, BlendMentions: 0.1,
		RecencyHalfLifeDays: 30,
		MMRLambda:           0.7,
		Rerank:              true, RerankTop: 50,
	}
}

func joinNames(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}

// Valid reports whether e is non-empty, at most TypeNameMax bytes, and
// uses only lowercase letters, digits and underscore — not a stricter
// grammar (`9a`, `_a` and `a__b` pass; empty and uppercase do not).
func (e EntityType) Valid() bool {
	if e == "" || len(e) > TypeNameMax {
		return false
	}
	for _, r := range e {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return false
		}
	}
	return true
}

// Valid reports whether k is entity or relation.
func (k OntologyKind) Valid() bool { return k == KindEntity || k == KindRelation }

// Valid reports whether s is one of the three statuses.
func (s OntologyStatus) Valid() bool {
	return s == TypeProposed || s == TypeAccepted || s == TypeRetired
}

// Valid reports whether k is one of the defined record kinds.
func (k MemoryKind) Valid() bool {
	switch k {
	case MemoryKindFact, MemoryKindPreference, MemoryKindCorrection, MemoryKindObservation, MemoryKindProcedure:
		return true
	case MemoryKindResourceSkill, MemoryKindResourceAgent, MemoryKindResourceMCPTool:
		return true
	}
	return false
}

// IsResourceKind reports whether k is one of the resource-index kinds
// (skills, agents, MCP tools) that the engine shard's resourceindex owns.
func (k MemoryKind) IsResourceKind() bool {
	return k == MemoryKindResourceSkill || k == MemoryKindResourceAgent || k == MemoryKindResourceMCPTool
}

func (u *UndeclaredTypes) Error() string {
	msg := "undeclared types: " + joinNames(u.Names)
	if len(u.Relations) > 0 || len(u.Retired) > 0 {
		msg += " (relations: " + joinNames(u.Relations) + "; retired: " + joinNames(u.Retired) + ")"
	}
	return msg
}

// Valid reports whether s is active or superseded.
func (s MemoryStatus) Valid() bool { return s == MemoryStatusActive || s == MemoryStatusSuperseded }

// ProvenanceFor is the shorthand provenance for a source and a session.
func ProvenanceFor(source MemorySource, session string) MemoryProvenance {
	return MemoryProvenance{Source: source, SessionID: session}
}

// DefaultDistillationPrompt is the extraction prompt the distiller sends when
// config supplies none: the JSON shape it expects, the kinds, the tag
// grammar and the ontology rules, in so many words.
const DefaultDistillationPrompt = `You are a memory extraction system. Analyze the session transcript and extract durable observations, entities, and relationships for FUTURE sessions.

IMPORTANT: Respond with ONLY a valid JSON object. No explanation, no markdown, no text before or after the JSON.

Return a JSON object with EXACTLY these four fields:

{
  "observations": [
    {"kind": "fact|preference|correction|observation|procedure", "subject": "user", "content": "1-2 sentence statement", "tags": ["dot.key", "epistemic:archival"], "confidence": 0.0-1.0, "entities": ["entity name"]}
  ],
  "entities": [
    {"name": "entity name", "type": "<an accepted entity type from the ontology, or one of your proposed_types>", "aliases": ["alt name"]}
  ],
  "relationships": [
    {"from": "entity name", "to": "entity name", "type": "snake_case_verb"}
  ],
  "proposed_types": [
    {"kind": "entity", "name": "snake_case_name", "definition": "one sentence", "parent": "<the nearest accepted entity type>"}
  ]
}

## Kinds (choose one per observation)
- "fact" — durable statements about the user, their projects, or their world (maps domain knowledge; include dates/details in content).
- "preference" — user preferences, style, standing orders, conventions (e.g., "always run tests before commit", "prefers concise answers").
- "correction" — corrections to agent behavior or prior beliefs (e.g., "user does NOT use vscode; uses neovim").
- "observation" — session learnings: what approach worked or failed, episode takeaways (e.g., "delegating analysis to subagent worked well for portfolio tasks").
- "procedure" — a reusable multi-step approach. Content MUST be a JSON object: {"name":"snake_case","description":"...","steps":["..."],"trigger":"when to use"}.

## Tags
- Dot-notation topic keys: "user.preferred_language", "pattern.rust.errors", "instruction.testing.always_check".
- Epistemic class tag (REQUIRED per observation): "epistemic:archival" (historical, never changes), "epistemic:current" (state that can change), "epistemic:convention" (standing rule/preference), "epistemic:procedural" (reinforced by outcomes). Default when unsure: archival if from a document, otherwise current.

## Entity types (the ontology)
The accepted entity types are listed in the ONTOLOGY section at the end of this prompt, each with its definition and aliases. Choose the most specific accepted type. Propose a new type ONLY when no accepted type fits (at most 3 per session): a snake_case name, a one-sentence definition, and the nearest accepted parent — then use the proposed name for the entities it describes. If a pending proposal already describes the type, reuse its definition EXACTLY.

## Relationship types (directional, snake_case)
Prefer specific: member_of, author_of, located_in, part_of, uses, created, prefers, works_on, owns. Generic fallback: related_to. NEVER emit both A uses B and B uses A.

## Procedure extraction
ALWAYS extract a procedure when the session had 2+ tool actions or a multi-step approach. Generalize specifics into {parameter} placeholders. Include the trigger (what future requests match it).

## Rules
- Maximum 20 observations, 20 entities, 20 relationships.
- Only extract what is useful in FUTURE sessions; skip ephemeral details (one-off questions, transient errors).
- Do NOT extract raw transcript text; write distilled statements.
- Confidence: 0.9+ explicitly stated, 0.7-0.9 strongly implied, 0.5-0.7 inferred.
- If the user corrected a previously held belief, use kind "correction" and state both the old and new belief in the content.
- Episode learnings (what worked/failed) go in as kind "observation" with tag "episode".
- If nothing worth remembering, return empty arrays.

## Output Format
CRITICAL: Your ENTIRE response must be a single valid JSON object. Start with { and end with }.`
