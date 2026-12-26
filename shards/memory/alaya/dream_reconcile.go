package alaya

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"zbot/zh/domain"
)

// Reconcile — the dream's second phase (knowledge-graph F, the model-written
// part): what a rehearsal of the whole realm adds to the briefings. Three
// passes over the realm's first-hand records, each bounded, each said once:
//
//  1. stale (no model): a record no recall has ever returned in StaleAfter is
//     tagged `stale` — a flag, never a deletion. The legacy realm is never
//     flagged: nothing recalls it by design, so "never recalled" says nothing;
//  1b. consolidated (no model): a first-hand record that backs a relationship
//     other records back too — its knowledge lives in the graph — is tagged
//     `consolidated`: memory that has become long-term knowledge, flagged
//     for the operator to delete or keep. A recall lifts the flag.
//  2. contradictions (the model reads a focal entity's window): two records
//     that disagree become a correction CANDIDATE — kind correction, confidence
//     0.5, tagged dream:correction and the two evidence ids. Proposed, never
//     applied: the dream only adds. The operator applies one (it supersedes the
//     older statement) or forgets it;
//  3. realm-wide X1 (no model): every first-hand record against every other of
//     its kind and subject THAT SHARES AN ENTITY with it, on fresh embeddings
//     of their text. A pair at or above SemanticNearAbove tags the newer
//     record `merge-candidate` + `duplicate-of:<older>` for the operator —
//     the near-verbatim pair included: the dream NEVER merges or supersedes a
//     first-hand record itself ("a dream only ever adds"); POST
//     /api/memory/proposals/{id}/decide does, on the operator's decision.
//
// A pass that cannot run (no reader bound, no embedder) is skipped and counted
// as zero; the passes run independently — one that fails is said (the event's
// error code) and never fails the dream, nor the passes after it.

// ToolDreamReconcile is the event the phase emits — once per pass, with every
// record it touched (rule 4).
const ToolDreamReconcile = "dream_reconcile"

const (
	// TagStale marks a record no recall has returned in StaleAfter.
	TagStale = "stale"
	// TagDreamCorrection marks a correction candidate the dream proposed.
	TagDreamCorrection = "dream:correction"
	// TagMergeCandidate marks the newer record of a near-duplicate pair.
	TagMergeCandidate = "merge-candidate"
	// TagDuplicateOfPrefix precedes the older record's id on a merge candidate.
	TagDuplicateOfPrefix = "duplicate-of:"

	// DefaultStaleAfter is how long a first-hand record may go unrecalled
	// before it is flagged stale.
	DefaultStaleAfter = 90 * 24 * time.Hour
	// StaleLimit bounds the stale pass.
	StaleLimit = 200
	// DuplicateLimit bounds the records the realm-wide pass compares.
	DuplicateLimit = 2000
	// MaxCorrectionRunes bounds a candidate's text.
	MaxCorrectionRunes = 400
)

// DreamReader is the model the contradiction pass reads a window with — the
// distiller's provider, bound by the composition root. Nil, the pass is skipped.
type DreamReader interface {
	// Complete answers `user` under `system`.
	Complete(ctx context.Context, system, user string) (string, error)
}

// --- the pass ---------------------------------------------------------------------

type reconcileCounts struct {
	stale, consolidated, withdrawn, contradictions, candidates int
	touched                                                    []string
	// failed names a pass that could not run (the event's error code).
	failed string
}

// reconcile runs the three passes for one realm after its briefings. `plan`'s
// focal points are the contradiction windows; the realm's records are X1's.
func (s *System) reconcile(ctx context.Context, realm domain.MemoryRealm, plan DreamPlan, opts DreamRunOptions, now time.Time, host domain.AlayaHostContext) (reconcileCounts, error) {
	var rc reconcileCounts
	drv := s.storeSnapshot()
	staleAfter := opts.StaleAfter
	if staleAfter <= 0 {
		staleAfter = DefaultStaleAfter
	}
	// 1. stale.
	if realm != domain.RealmLegacy {
		stale, err := drv.NeverRecalled(ctx, realm, now.Add(-staleAfter), StaleLimit)
		if err != nil {
			return rc, err
		}
		ids := make([]string, len(stale))
		for i, r := range stale {
			ids[i] = r.ID
		}
		if len(ids) > 0 {
			if err := drv.AddTags(ctx, ids, TagStale); err != nil {
				return rc, err
			}
		}
		rc.stale = len(ids)
		rc.touched = append(rc.touched, ids...)
	}
	// 1b. consolidated — over every realm, legacy included: recall is not
	// what decides it, the graph's evidence is.
	if err := s.flagConsolidated(ctx, drv, realm, &rc); err != nil {
		rc.failed = "ERR_UNAVAILABLE"
	}
	// 1c. the dream withdraws its own correction candidates whose evidence is
	// no longer both active — a proposal nobody can decide is no proposal.
	if err := s.withdrawMootCandidates(ctx, drv, realm, &rc); err != nil && rc.failed == "" {
		rc.failed = "ERR_UNAVAILABLE"
	}
	// 2. realm-wide X1 first — it needs no model, so a flaky model never costs it.
	if emb := s.Embedder(); emb != nil {
		if err := s.reconcileDuplicates(ctx, drv, realm, emb, &rc); err != nil {
			rc.failed = "ERR_UNAVAILABLE"
		}
	}
	// 3. contradictions: one window per focal entity, first-hand records only.
	if opts.Reader != nil {
		if err := s.reconcileContradictions(ctx, drv, realm, plan.FocalPoints, opts, host, &rc); err != nil {
			if rc.failed == "" {
				rc.failed = "ERR_UNAVAILABLE"
			}
		}
	}
	return rc, nil
}

// reconcileDuplicates is the realm-wide X1 pass: every first-hand record that
// is not already a candidate, against every other of its kind and subject
// that shares an entity, on fresh embeddings. A pair at or above
// SemanticNearAbove tags the NEWER record; a record makes no further pair
// once tagged.
func (s *System) reconcileDuplicates(ctx context.Context, drv driver, realm domain.MemoryRealm, emb Embedder, rc *reconcileCounts) error {
	page, err := drv.ListRecords(ctx, domain.HistoryRequest{Scopes: []string{string(realm)}, ActiveOnly: true, Limit: DuplicateLimit})
	if err != nil {
		return err
	}
	recs := excludeTagged(firstHand(page.Items), TagMergeCandidate)
	if len(recs) < 2 {
		return nil
	}
	texts := make([]string, len(recs))
	for i, r := range recs {
		texts[i] = truncateRunes(r.Content, 512)
	}
	vecs, err := emb.EmbedPassages(ctx, texts)
	if err != nil {
		return err
	}
	groups := map[string][]int{}
	for i, r := range recs {
		groups[string(r.Kind)+"\x00"+r.Subject] = append(groups[string(r.Kind)+"\x00"+r.Subject], i)
	}
	tagged := map[string]bool{}
	for _, idx := range groups {
		for x := 0; x < len(idx); x++ {
			for y := x + 1; y < len(idx); y++ {
				i, j := idx[x], idx[y]
				if len(vecs[i]) == 0 || len(vecs[j]) == 0 || tagged[recs[i].ID] || tagged[recs[j].ID] || !aboutTheSameThing(recs[i], recs[j]) {
					continue
				}
				older, newer := recs[i], recs[j]
				if older.CreatedAt.After(newer.CreatedAt) {
					older, newer = newer, older
				}
				if cosine(vecs[i], vecs[j]) < SemanticNearAbove {
					continue
				}
				if err := drv.AddTags(ctx, []string{newer.ID}, TagMergeCandidate, TagDuplicateOfPrefix+older.ID); err != nil {
					return err
				}
				tagged[newer.ID] = true
				rc.candidates++
				rc.touched = append(rc.touched, newer.ID)
			}
		}
	}
	return nil
}

// reconcileContradictions reads each focal entity's window for pairs that
// disagree and writes a candidate per pair, once.
func (s *System) reconcileContradictions(ctx context.Context, drv driver, realm domain.MemoryRealm, focal []FocalPoint, opts DreamRunOptions, host domain.AlayaHostContext, rc *reconcileCounts) error {
	for _, fp := range focal {
		page, err := drv.RecordsMentioning(ctx, fp.Entity.ID, 200, "", []string{string(realm)})
		if err != nil {
			return err
		}
		window := firstHand(page.Items)
		if len(window) < 2 {
			continue
		}
		window = windowForReconcile(window, opts.MaxRecords)
		found, err := s.readContradictions(ctx, opts.Reader, fp.Entity.Name, window)
		if err != nil {
			return err
		}
		existing, err := candidatesFor(ctx, drv, fp.Entity.ID)
		if err != nil {
			return err // an unreadable list would propose a pair twice
		}
		covered := coveredPairs(existing)
		for _, c := range found {
			a, b := window[c.A].ID, window[c.B].ID
			key := pairKey(a, b)
			if covered[key] {
				continue
			}
			res, err := s.Remember(ctx, []domain.Observation{{
				Kind: domain.MemoryKindCorrection, Subject: "user", Content: c.Correction,
				Tags:     []string{TagDreamCorrection, "evidence:" + a, "evidence:" + b},
				Entities: []string{fp.Entity.ID},
			}}, host)
			if err != nil {
				return err
			}
			covered[key] = true
			if len(res) == 1 && res[0].Disposition == domain.DispositionCreated && res[0].Record != nil {
				rc.contradictions++
				rc.touched = append(rc.touched, res[0].Record.ID)
			}
		}
	}
	return nil
}

// aboutTheSameThing is the batch pass's precision guard: two records compare
// only when they share an entity, or neither names one. Near-verbatim text
// about two different subjects ("Ada lives in Berlin", "Rex lives in Berlin")
// is not one statement said twice — and a pass that merges without a human
// in the loop rather misses a duplicate than folds two facts into one.
func aboutTheSameThing(a, b domain.MemoryRecord) bool {
	if len(a.Entities) == 0 && len(b.Entities) == 0 {
		return true
	}
	for _, e := range a.Entities {
		if containsStr(b.Entities, e) {
			return true
		}
	}
	return false
}

// firstHand keeps the realm's first-hand active records: what a user, an agent
// or the distiller wrote — never the dream's own.
func firstHand(recs []domain.MemoryRecord) []domain.MemoryRecord {
	out := make([]domain.MemoryRecord, 0, len(recs))
	for _, r := range recs {
		if r.Status == domain.MemoryStatusActive && r.Provenance.Source != domain.SourceDream {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func excludeTagged(recs []domain.MemoryRecord, tag string) []domain.MemoryRecord {
	out := recs[:0:0]
	for _, r := range recs {
		if !containsStr(r.Tags, tag) {
			out = append(out, r)
		}
	}
	return out
}

// windowForReconcile picks the oldest and the newest records — statements made
// far apart in time are the ones that may disagree.
func windowForReconcile(sorted []domain.MemoryRecord, max int) []domain.MemoryRecord {
	if len(sorted) <= max {
		return sorted
	}
	half := max / 2
	out := append(append([]domain.MemoryRecord{}, sorted[:half]...), sorted[len(sorted)-half:]...)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// candidatesFor lists an entity's open correction candidates — the pass's
// idempotency reads. A read error is returned: an empty list would propose a
// pair twice.
func candidatesFor(ctx context.Context, drv driver, entityID string) ([]domain.MemoryRecord, error) {
	page, err := drv.RecordsMentioning(ctx, entityID, 200, "", []string{string(domain.ScopeOperator)})
	if err != nil {
		return nil, err
	}
	var out []domain.MemoryRecord
	for _, r := range page.Items {
		if r.Status == domain.MemoryStatusActive && containsStr(r.Tags, TagDreamCorrection) {
			out = append(out, r)
		}
	}
	return out, nil
}

func pairKey(a, b string) string {
	if a > b {
		a, b = b, a
	}
	return a + "\x00" + b
}

// coveredPairs is the pairs a realm's existing candidates already name — the
// pass's idempotency: a pair is proposed once, whatever the wording.
func coveredPairs(existing []domain.MemoryRecord) map[string]bool {
	out := map[string]bool{}
	for _, r := range existing {
		ev := evidenceOf(&r)
		ids := make([]string, 0, len(ev))
		for id := range ev {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for i := range ids {
			for j := i + 1; j < len(ids); j++ {
				out[pairKey(ids[i], ids[j])] = true
			}
		}
	}
	return out
}

// truncateRunes cuts by rune — never by byte: a split multi-byte character
// panics the tokenizer, and no caller can recover it.
func truncateRunes(s string, max int) string {
	if len([]rune(s)) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// --- the model's reply -------------------------------------------------------------

type contradiction struct {
	A          int    `json:"a"`
	B          int    `json:"b"`
	Correction string `json:"correction"`
	Because    string `json:"because"`
}

type contradictionReply struct {
	Contradictions []contradiction `json:"contradictions"`
}

const contradictionSystem = `You compare notes a memory system holds about one subject, written at different times.
Find pairs that CONTRADICT each other: both cannot be true at once (a fact changed, or one is simply wrong).
Do NOT list restatements, paraphrases, refinements or unrelated notes.
For each contradiction write "correction": ONE sentence, in the owner's voice, stating what is true NOW (the newer note is the better evidence unless it is clearly superseded).
Answer with JSON only: {"contradictions":[{"a":<index of the older note>,"b":<index of the newer note>,"correction":"...","because":"..."}]}
Use the notes' numbers. An empty list is a fine answer.`

func (s *System) readContradictions(ctx context.Context, reader DreamReader, subject string, window []domain.MemoryRecord) ([]contradiction, error) {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Subject: %s\n\n", subject)
	for i, r := range window {
		fmt.Fprintf(&sb, "%d. [%s] %s\n", i, r.CreatedAt.Format("2006-01-02"), truncateRunes(r.Content, 220))
	}
	user := sb.String()
	reply, err := reader.Complete(ctx, contradictionSystem, user)
	if err != nil {
		return nil, err
	}
	found, decodeErr := decodeContradictions(reply, len(window))
	if decodeErr != nil {
		// One corrective retry — the distiller's A2 precedent.
		reply, err = reader.Complete(ctx, contradictionSystem, user+"\n\nYour previous answer was not the JSON object required ("+decodeErr.Error()+"). Answer again with JSON only.")
		if err != nil {
			return nil, err
		}
		found, decodeErr = decodeContradictions(reply, len(window))
		if decodeErr != nil {
			return nil, decodeErr
		}
	}
	return found, nil
}

// decodeContradictions is strict: a reply that is not the shape asked for is
// an error (the caller's one retry), never a guess.
func decodeContradictions(raw string, n int) ([]contradiction, error) {
	var rep contradictionReply
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &rep); err != nil {
		return nil, fmt.Errorf("reply is not JSON: %w", err)
	}
	seen := map[string]bool{}
	out := make([]contradiction, 0, len(rep.Contradictions))
	for _, c := range rep.Contradictions {
		if c.A < 0 || c.B < 0 || c.A >= n || c.B >= n || c.A == c.B {
			continue
		}
		c.Correction = strings.TrimSpace(truncateRunes(c.Correction, MaxCorrectionRunes))
		if c.Correction == "" {
			continue
		}
		key := pairKey(fmt.Sprint(c.A), fmt.Sprint(c.B))
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, c)
	}
	return out, nil
}
