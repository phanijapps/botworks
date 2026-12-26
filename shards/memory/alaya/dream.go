package alaya

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"zbot/zh/domain"
)

// The dream cycle (knowledge-graph F) — the reflection pass the critique
// called for: the one place that reads memory as a WHOLE. The distiller
// extracts one session in isolation; the embedding producer reads nothing
// back. A dream re-reads related records together and does what neither
// can.
//
// What the industry settled on, and what this takes from it:
//
//   - Generative Agents (Park et al. 2023, reflect.py): reflection is
//     TRIGGERED by accumulated weight, then runs two stages — a few
//     focal questions, then insights that each point back at their
//     evidence. The ablation in the paper shows reflection is load-bearing.
//   - Letta's sleep-time compute: precomputing what the agent will need is
//     worth real money at question time (same accuracy at a fraction of the
//     test-time tokens, or more correct answers at the same budget). So the
//     highest-value phase is REHEARSAL, not cleanup.
//   - Letta's "dreaming" (2025): background agents propose; "agent reviews
//     before applying" is the shipped safety pattern. Here the operator is
//     the reviewer for anything that rewrites.
//
// This file holds the planner — pure rules, no model, no I/O. The first
// phases need no LLM at all: the graph already holds the evidence.

// FocalPoint is a question the dream will rehearse: an entity memory
// knows a lot ABOUT (many records) but has not CONNECTED (few edges) —
// the unanswered questions of the graph. Isolated entities are the
// extreme: everything about them is unconnected.
type FocalPoint struct {
	Entity  domain.Entity `json:"entity"`
	Records int           `json:"records"`
	Degree  int           `json:"degree"`
	// Score ranks focal points: the more records and the fewer edges, the
	// higher. An isolated node with k records is the purest question.
	Score float64 `json:"score"`
}

// focalScore is the ranking: how much a domain "mini-H-index" of
// connection falls short of what the entity's records would predict. An
// entity is expected to have about sqrt(records) connections (the
// rich-get-richer shape of a growing graph); a 3-record entity with none is
// a pure question, a 50-record hub with 20 edges is already well woven in.
// Records weigh logarithmically so a dump of 500 index rows about one
// thing never outweighs a genuine open question.
func focalScore(records, degree int) float64 {
	if records <= 0 {
		return 0
	}
	expected := math.Sqrt(float64(records))
	shortfall := expected - float64(degree)
	if shortfall <= 0 {
		return 0
	}
	return math.Log1p(float64(records)) * shortfall
}

// PlanFocalPoints ranks the entities of a realm by how much of a question
// they are, taking at most `max`. Entities with no records are never
// focal (nothing to rehearse).
func PlanFocalPoints(nodes []GraphNode, max int) []FocalPoint {
	out := make([]FocalPoint, 0, len(nodes))
	for _, n := range nodes {
		if n.Records <= 0 {
			continue
		}
		out = append(out, FocalPoint{Entity: n.Entity, Records: n.Records, Degree: n.DegreeIn + n.DegreeOut, Score: focalScore(n.Records, n.DegreeIn+n.DegreeOut)})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Entity.Name < out[j].Entity.Name
	})
	if max > 0 && len(out) > max {
		out = out[:max]
	}
	return out
}

// Briefing is a rehearsed answer: the records naming an entity, ranked,
// precomputed so recall at question time reads one record instead of
// re-ranking many. Stored as a DERIVED record (basis inferred, citing its
// evidence) — a candidate under the existing rule until corroborated, so a
// briefing never pollutes recall on its own.
type Briefing struct {
	Entity    domain.Entity
	RecordIDs []string
	Lines     []string
}

// PlanBriefing assembles the briefing for one focal point from its records:
// at most `max` records, the confident and the recent first, one line each,
// every line carrying the record it restates. `records` are the active
// records naming the entity, as the store returned them (newest first).
func PlanBriefing(focal FocalPoint, records []domain.MemoryRecord, max int) Briefing {
	if max <= 0 {
		max = 8
	}
	// Rank: confidence first (the utility blend's loudest signal), then
	// recency — the same two things recall's blend weighs.
	ranked := make([]domain.MemoryRecord, 0, len(records))
	for _, r := range records {
		// Superseded records are dropped BEFORE the cap, and so are other
		// dreams' output: a briefing must never rehearse from itself (the
		// second dream would otherwise cite the first and never converge).
		if r.Status == domain.MemoryStatusActive && r.Provenance.Source != domain.SourceDream {
			ranked = append(ranked, r)
		}
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].Confidence != ranked[j].Confidence {
			return ranked[i].Confidence > ranked[j].Confidence
		}
		return ranked[i].CreatedAt.After(ranked[j].CreatedAt)
	})
	if len(ranked) > max {
		ranked = ranked[:max]
	}
	b := Briefing{Entity: focal.Entity}
	for _, r := range ranked {
		b.RecordIDs = append(b.RecordIDs, r.ID)
		line := strings.TrimSpace(r.Content)
		if len([]rune(line)) > 220 { // by RUNE: a byte slice can split a multi-byte character, and the tokenizer's normalizer panics on the broken tail
			line = string([]rune(line)[:217]) + "…"
		}
		b.Lines = append(b.Lines, line)
	}
	return b
}

// BriefingContent is the derived record's content: the entity's name, its
// type, and the rehearsed lines — what a run would otherwise assemble from
// many records at question time.
func BriefingContent(b Briefing) string {
	var sb strings.Builder
	sb.WriteString(b.Entity.Name)
	if b.Entity.Type != "" && b.Entity.Type != domain.EntityOther {
		sb.WriteString(" (" + string(b.Entity.Type) + ")")
	}
	sb.WriteString(": ")
	sb.WriteString(strings.Join(b.Lines, " · "))
	return sb.String()
}

// DreamTrigger is the Generative-Agents trigger adapted to a memory
// realm: a dream runs once enough NEW material has accumulated since the
// last one. `Sessions` counts distilled sessions since; `Records` counts
// records created since. Either bound alone is enough. Bounded per realm
// per day by the worker, never here.
type DreamTrigger struct {
	MinSessions int
	MinRecords  int
}

// DefaultDreamTrigger is the default: a realm is due after 3 new distilled sessions or 30 new records.
var DefaultDreamTrigger = DreamTrigger{MinSessions: 3, MinRecords: 30}

// Due reports whether a realm has accumulated enough for a dream.
func (t DreamTrigger) Due(sessionsSince, recordsSince int) bool {
	if t.MinSessions <= 0 && t.MinRecords <= 0 {
		return false
	}
	return sessionsSince >= t.MinSessions || recordsSince >= t.MinRecords
}

// DreamPlan is what one dream will do: the focal points to rehearse and
// the realm it runs over.
type DreamPlan struct {
	Realm       domain.MemoryRealm
	FocalPoints []FocalPoint
}

// PlanDream builds the plan for a realm from its graph nodes: the top
// `maxFocal` focal points.
func PlanDream(realm domain.MemoryRealm, nodes []GraphNode, maxFocal int) DreamPlan {
	return DreamPlan{Realm: realm, FocalPoints: PlanFocalPoints(nodes, maxFocal)}
}

// DreamOutcome is what a dream did — counted, never silent.
type DreamOutcome struct {
	Realm       domain.MemoryRealm
	FocalPoints int
	Briefings   int
	Records     int
	Proposals   int
	Truncated   bool
	// Consolidated counts briefings REMOVED: duplicates of another briefing
	// for the same entity — written before the dream's idempotency was by
	// evidence (briefingCover, 2026-12-21) — folded into the one current
	// briefing. One per entity per dream until the store is clean.
	Consolidated int
	// Reconcile (the second phase): records flagged stale, contradiction
	// candidates proposed, duplicate pairs tagged for the operator. The dream
	// merges nothing itself.
	Stale           int
	Contradictions  int
	MergeCandidates int
	// ConsolidatedRecords counts records flagged `consolidated` this dream —
	// redundant evidence, their knowledge in the graph.
	ConsolidatedRecords int
	// ProposalsWithdrawn counts the dream's own correction candidates it
	// withdrew this dream — their cited pair no longer both active.
	ProposalsWithdrawn int
	// ReconcileFailed: a pass could not run (said in the event; the operator
	// sees it in the outcome and the worker's summary).
	ReconcileFailed bool `json:"-"`
}

// --- the dream itself: reads, plans, commits ---------------------------------

// DreamRunOptions bound one dream over one realm.
type DreamRunOptions struct {
	MaxFocal     int // focal points rehearsed (default 12)
	MaxRecords   int // records per briefing (default 8)
	MaxBriefings int // briefings written in one dream (default 50)
	// Reader is the model the contradiction pass reads windows with; nil, the
	// pass is skipped.
	Reader DreamReader
	// StaleAfter is how long a record may go unrecalled before it is flagged
	// (default DefaultStaleAfter).
	StaleAfter time.Duration
}

// Dream rehearses one realm: its focal points, each turned into a briefing
// written as a derived record (source dream, basis inferred — a candidate
// under the ledger's rule) that cites the records it restates. Idempotent:
// an entity whose briefing already says the same thing is skipped, so a
// dream re-running on an unchanged realm writes nothing.
//
// Nothing is mutated and nothing is deleted: a dream only ever ADDS derived
// records. One alaya_tool_invoked event per dream carries the outcome.
// Dream is the entry the worker and the operator's route call: it emits
// the pass's ONE event either way — a failed or abandoned dream is work too
// (rule 4), and a client that cancels the request must not silence it.
func (s *System) Dream(ctx context.Context, realm domain.MemoryRealm, opts DreamRunOptions) (DreamOutcome, error) {
	out, err := s.dream(ctx, realm, opts)
	if err != nil {
		code := ""
		var ce *domain.AlayaError
		if errors.As(err, &ce) {
			code = string(ce.Code)
		}
		s.emit(context.WithoutCancel(ctx), "dream", "error", code, []string{string(realm)}, dreamHost(realm))
	}
	return out, err
}

func (s *System) dream(ctx context.Context, realm domain.MemoryRealm, opts DreamRunOptions) (DreamOutcome, error) {
	out := DreamOutcome{Realm: realm}
	if opts.MaxFocal <= 0 {
		opts.MaxFocal = 12
	}
	if opts.MaxRecords <= 0 {
		opts.MaxRecords = 8
	}
	if opts.MaxBriefings <= 0 {
		opts.MaxBriefings = 50
	}
	scopes := []string{string(realm)}
	graph, err := s.GraphView(ctx, 0, false, scopes)
	if err != nil {
		return out, err
	}
	plan := PlanDream(realm, graph.Items, opts.MaxFocal)
	out.FocalPoints = len(plan.FocalPoints)
	// The dream's session id is STABLE per realm ("dream:<realm>") so the
	// Timeline can follow a realm's dreams as one topic, and a subscriber
	// (the map's tick) can listen before the first dream runs. Each run's
	// execution id is unique, so records still carry which dream wrote them.
	host := dreamHost(realm)
	for _, fp := range plan.FocalPoints {
		if out.Briefings >= opts.MaxBriefings {
			out.Truncated = true
			break
		}
		page, err := s.storeSnapshot().RecordsMentioning(ctx, fp.Entity.ID, 200, "", scopes)
		if err != nil {
			return out, err
		}
		b := PlanBriefing(fp, page.Items, opts.MaxRecords)
		if len(b.RecordIDs) == 0 {
			continue
		}
		content := BriefingContent(b)
		tags := append([]string{"dream:briefing", "topic:" + string(fp.Entity.Type)}, evidenceTags(b.RecordIDs)...)
		existing := s.briefingsFor(ctx, fp.Entity.ID)
		switch {
		case len(existing) == 0:
			// the entity's first briefing, below
		case len(existing) == 1 && covers(evidenceOf(&existing[0]), b.RecordIDs):
			continue // the realm did not change for this entity: its evidence is already briefed
		default:
			// ONE current briefing per entity: the newest is revised to the evidence the realm
			// holds now (its history kept as superseded), and any others — the duplicates the
			// old text comparison wrote — are removed. The dream deletes nothing a user or the
			// distiller wrote: only its own briefings that repeat another.
			survivor := existing[len(existing)-1]
			if _, err := s.Revise(ctx, domain.ReviseRequest{Supersedes: survivor.ID, Content: content, Tags: tags}, host); err != nil {
				return out, err
			}
			var removed []string
			for _, e := range existing[:len(existing)-1] {
				if _, err := s.storeSnapshot().ForgetRecord(ctx, e.ID); err != nil {
					return out, err
				}
				removed = append(removed, e.ID)
			}
			if len(removed) > 0 {
				out.Consolidated += len(removed)
				s.emit(ctx, ToolDreamConsolidate, "success", "", removed, host)
			}
			out.Briefings++
			out.Records += len(b.RecordIDs)
			continue
		}
		res, err := s.Remember(ctx, []domain.Observation{{
			Kind: domain.MemoryKindObservation, Subject: "user", Content: content,
			Tags:     tags,
			Entities: []string{fp.Entity.ID},
		}}, host)
		if err != nil {
			return out, err
		}
		if len(res) == 1 && res[0].Disposition == domain.DispositionCreated {
			out.Briefings++
			out.Records += len(b.RecordIDs)
		}
	}
	// The second phase: reconcile — stale flags, contradiction candidates (the
	// model's), the realm-wide duplicate pass. Its failures never fail the dream
	// (the briefings are written); they are counted as zero and said by the caller.
	rc, rerr := s.reconcile(ctx, realm, plan, opts, time.Now().UTC(), host)
	out.Stale, out.ConsolidatedRecords, out.Contradictions, out.MergeCandidates = rc.stale, rc.consolidated, rc.contradictions, rc.candidates
	out.ProposalsWithdrawn = rc.withdrawn
	// The briefings are written: the dream succeeded. A failed pass is the
	// worker's to log, never a failed dream that would retry the briefings.
	if rerr != nil {
		rc.failed = "ERR_UNAVAILABLE"
	}
	if rc.failed != "" {
		out.ReconcileFailed = true
		s.emit(ctx, ToolDreamReconcile, "error", rc.failed, []string{string(realm)}, host)
	}
	if len(rc.touched) > 0 {
		s.emit(ctx, ToolDreamReconcile, "success", "", rc.touched, host)
	}
	s.emit(ctx, "dream", "success", "", []string{string(realm)}, host)
	return out, nil
}

// evidenceTags tags a derived record with the ids of the records it cites,
// so the inspector can show "rehearsed from these N records" and a later
// forget of one of them can find what rested on it.
func evidenceTags(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, "evidence:"+id)
	}
	return out
}

// briefingExists reports whether an entity already carries this exact
// briefing — a derived record tagged dream:briefing naming the entity.
// --- the trigger and the per-realm entry the worker calls ---------------------

// DreamPolicy bounds dreams: the trigger (new material since the last
// dream), the daily cap per realm, and the sizes of one dream.
type DreamPolicy struct {
	Trigger  DreamTrigger
	DailyCap int // dreams per realm per day (default 3)
	Options  DreamRunOptions
}

// DefaultDreamPolicy is the default trigger and three dreams per realm per day.
var DefaultDreamPolicy = DreamPolicy{Trigger: DefaultDreamTrigger, DailyCap: 3}

// DreamMarkerPrefix keys a realm's dream topic AND the dream cycle's
// daily-cap bookkeeping ("dream:<realm>" — domain.DreamTopicPrefix): the
// topic is the marker key. The marker carries attempts, so every reader that
// counts sessions must look past it.
const DreamMarkerPrefix = domain.DreamTopicPrefix

// DreamDue reports whether a realm should dream now: enough new sessions or
// records since its last dream (a realm that never dreamed is due once it
// has anything), and under the daily cap. `now` is the worker's clock.
func (s *System) DreamDue(ctx context.Context, realm domain.MemoryRealm, pol DreamPolicy, now time.Time) (bool, string) {
	markers, err := s.storeSnapshot().DistillationMarkers(ctx)
	if err != nil {
		return false, "markers unreadable: " + err.Error()
	}
	key := DreamMarkerPrefix + string(realm)
	if m, ok := markers[key]; ok && !m.At.IsZero() && sameDay(m.At, now) && m.Attempts >= pol.DailyCap {
		return false, "daily cap reached"
	}
	records, sessions, newest, err := s.storeSnapshot().RecordCounts(ctx, realm)
	if err != nil {
		return false, "counts unreadable: " + err.Error()
	}
	if records == 0 {
		return false, "empty realm"
	}
	m, dreamed := markers[key]
	if !dreamed || m.At.IsZero() {
		return true, "first dream"
	}
	// New material since the last dream: the newest record is newer than the
	// marker, and there is enough of it. The counts are the realm's totals;
	// the trigger compares them to the counts the last dream recorded in the
	// marker's reason ("N records · S sessions"), parsed back here.
	lastRecords, lastSessions := parseDreamCounts(m.Reason)
	if !newest.After(m.At) {
		return false, "nothing new"
	}
	return pol.Trigger.Due(sessions-lastSessions, records-lastRecords), "new material"
}

// DreamRealm runs one dream over a realm when due, and records the marker
// ("dream:<realm>": attempts = dreams today, reason = the counts it saw).
// The marker's `at` is the dream's time; the worker logs the reason when
// a realm is not due.
func (s *System) DreamRealm(ctx context.Context, realm domain.MemoryRealm, pol DreamPolicy, now time.Time) (DreamOutcome, string, error) {
	due, why := s.DreamDue(ctx, realm, pol, now)
	if !due {
		return DreamOutcome{Realm: realm}, why, nil
	}
	out, err := s.Dream(ctx, realm, pol.Options)
	if err != nil {
		return out, "dream failed: " + err.Error(), err
	}
	drv := s.storeSnapshot()
	markers, err := drv.DistillationMarkers(ctx)
	if err != nil {
		return out, "dream ran; marker unreadable: " + err.Error(), err
	}
	today := 1
	if m, ok := markers[DreamMarkerPrefix+string(realm)]; ok && !m.At.IsZero() && sameDay(m.At, now) {
		today = m.Attempts + 1
	}
	records, sessions, _, err := drv.RecordCounts(ctx, realm)
	if err != nil {
		return out, "dream ran; counts unreadable: " + err.Error(), err
	}
	// The marker's bookkeeping is not the dream's: a failed write is reported
	// (the next pass may dream once more than the cap allows), never fatal.
	markerErr := drv.MarkDistillationFailure(ctx, DreamMarkerPrefix+string(realm), today, false, fmt.Sprintf("%d records · %d sessions", records, sessions), "")
	if markerErr != nil {
		return out, fmt.Sprintf("dreamed: %d focal points, %d briefings%s%s (marker: %v)", out.FocalPoints, out.Briefings, folded(out), reconciled(out), markerErr), nil
	}
	return out, fmt.Sprintf("dreamed: %d focal points, %d briefings%s%s", out.FocalPoints, out.Briefings, folded(out), reconciled(out)), nil
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

// parseDreamCounts reads back "N records · S sessions".
func parseDreamCounts(s string) (records, sessions int) {
	var r, ss int
	if _, err := fmt.Sscanf(s, "%d records · %d sessions", &r, &ss); err == nil {
		return r, ss
	}
	return 0, 0
}

// dreamHost is the identity every dream event and briefing record of a realm
// carries: the stable "dream:<realm>" session, a fresh execution per run.
func dreamHost(realm domain.MemoryRealm) domain.AlayaHostContext {
	return domain.AlayaHostContext{Source: domain.SourceDream, AgentID: "dream", Realm: realm, SessionID: DreamMarkerPrefix + string(realm), ExecutionID: newID("run")}
}

// reconciled is the second phase's part of the realm summary — said only when
// it did something.
func reconciled(out DreamOutcome) string {
	if out.Stale+out.ConsolidatedRecords+out.ProposalsWithdrawn+out.Contradictions+out.MergeCandidates == 0 && !out.ReconcileFailed {
		return ""
	}
	if out.ReconcileFailed {
		return "; reconcile: a pass failed (see the dream_reconcile event)"
	}
	return fmt.Sprintf("; reconciled: %d stale, %d consolidated, %d withdrawn, %d contradiction candidates, %d merge candidates", out.Stale, out.ConsolidatedRecords, out.ProposalsWithdrawn, out.Contradictions, out.MergeCandidates)
}
