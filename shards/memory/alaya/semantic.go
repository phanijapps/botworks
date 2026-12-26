package alaya

import (
	"context"

	"zbot/zh/domain"
)

// The evidence model that fires (knowledge-graph X1, X2). Before: dedup was
// an exact normalized-content match, LLMs paraphrase, and every one of 398
// live records had exactly one contribution — the converging-confidence rule
// had never run. Now, when the exact match misses and the producer's model
// is warm, the write embeds the candidate and asks the vector lane
// (`prepareObservationWith` decides):
//
//   - the same statement in other words (≥ SemanticMergeAbove; same realm,
//     kind and subject) MERGES as the exact match would — a second source;
//   - SemanticNearAbove..SemanticMergeAbove: a NEW record that names its
//     near duplicate (Related), for the operator to merge;
//   - a CORRECTION names its target — the nearest active record of the
//     realm of any kind (≥ SemanticCorrectionTargetAbove) is superseded by
//     it, as Revise would; with none it is recorded and tagged
//     `correction:untargeted` (a correction that supersedes nothing).
//
// A cold model skips all of it: the write proceeds as an exact-match world.

// The three numbers, measured (calibration_probe_test.go over the STORED
// vectors of a read-only copy of the owner's store, BAAI/bge-small-en-v1.5;
// the pairs are the owner's and are never committed — only the scores are).
// What it showed, for the distiller's and the agent's records: DISTINCT
// facts about one subject reach 0.898 (two revenue facts about one
// company), and a true restatement in other words lands at 0.886 — below them.
// The model cannot tell a paraphrase from a close relation, so those are never
// merged, only flagged for the operator; what merges is the near-verbatim, the
// same statement written again (0.996 and up). The agent's genuine restatements
// sit at 0.80–0.85, interleaved with related facts. Dream briefings are not in
// the lane at all (semanticMatch): they are digests that quote whole source
// lines, so two ENTITIES' briefings score 0.95–0.99 against each other and a
// briefing echoes the correction it quotes (0.84) — both would be merged or
// superseded wrongly. Their near-duplicates are the dream's own idempotency's
// business (briefingCover).
var (
	// SemanticMergeAbove is the cosine at which a statement is the same
	// statement: in the empty band above the hard negatives' ceiling.
	SemanticMergeAbove = 0.95
	// SemanticNearAbove is the cosine at which a NEW record names its near
	// duplicate for the operator to merge — the flag's floor.
	SemanticNearAbove = 0.80
	// SemanticCorrectionTargetAbove is the cosine at which a CORRECTION
	// supersedes its nearest record. Of the live corrections, the right target
	// scored 0.885 and a wrong one 0.813; a wrong supersession hides a correct
	// record, an untargeted correction is only tagged — so the bar sits between
	// them. One either side: the asymmetry of cost sets it, not the count.
	SemanticCorrectionTargetAbove = 0.86
	// semanticCandidates bounds the vector lane's over-fetch per write.
	semanticCandidates = 16
)

// semanticMatch is the write's look at the vector lane: the nearest active
// record of the same realm, kind and subject (with its cosine) and, for a
// correction, the nearest active record of the realm of any kind. Nil when
// the model is cold or the lane fails — never an error for the write.
func (s *System) semanticMatch(ctx context.Context, drv driver, obs domain.Observation, subject string, realm domain.MemoryRealm) (near *domain.MemoryRecord, score float64, target *domain.MemoryRecord) {
	emb := s.Embedder()
	if emb == nil {
		return nil, 0, nil
	}
	vec, err := emb.EmbedQuery(ctx, obs.Content)
	if err != nil || len(vec) == 0 {
		return nil, 0, nil
	}
	hits, err := drv.VectorSearch(ctx, vec, semanticCandidates)
	if err != nil {
		return nil, 0, nil
	}
	for _, h := range hits { // best first
		rec, err := drv.GetRecord(ctx, h.RecordID)
		if err != nil || rec.Status != domain.MemoryStatusActive || normalizeRealm(rec.Realm) != normalizeRealm(realm) {
			continue
		}
		if rec.Provenance.Source == domain.SourceDream {
			continue // a digest quoting whole lines: never a near duplicate, never a correction's target (see the var block)
		}
		if near == nil && rec.Kind == obs.Kind && rec.Subject == subject {
			r := rec
			near, score = &r, h.Score
		}
		if target == nil && obs.Kind == domain.MemoryKindCorrection && h.Score >= SemanticCorrectionTargetAbove {
			r := rec // only a record the correction is actually ABOUT — never the first one in the realm
			target = &r
		}
		if near != nil && (target != nil || obs.Kind != domain.MemoryKindCorrection) {
			break
		}
	}
	return near, score, target
}

// PromotionDefinitionAbove is the cosine at which two definitions of a
// proposed type are "the same definition" (B3): before, a vote had to
// repeat the definition VERBATIM, and LLMs never do — six proposals in the
// live registry, one vote each, nothing ever promoted.
//
// Measured on the real model (2026-12-21; calibration_definitions_test.go,
// which keeps the set): a genuine rewording of a seed definition lands at
// 0.844–0.998 (one per definition, written by hand — the live votes were all
// verbatim echoes of definitions the model was shown); DIFFERENT meanings in
// the live ontology come closest at 0.817 (member_of against part_of). The
// band is 0.027 wide and the first guess, 0.85, sat ABOVE the lowest
// rewording — it refused a real one as a conflict, which is the failure B3
// exists to end. 0.83 is the band's midpoint: a rewording counts, a
// different meaning (a conflict) does not.
var PromotionDefinitionAbove = 0.83

// sameDefinition reports whether two definitions match for a promotion
// vote: verbatim after whitespace normalization, or — with a warm model —
// at least PromotionDefinitionAbove cosine. A cold model is the verbatim rule.
func (s *System) sameDefinition(ctx context.Context, a, b string) bool {
	na, nb := normalizeDefinition(a), normalizeDefinition(b)
	if na == nb {
		return true
	}
	emb := s.Embedder()
	if emb == nil {
		return false
	}
	va, err := emb.EmbedQuery(ctx, na)
	if err != nil {
		return false
	}
	vb, err := emb.EmbedQuery(ctx, nb)
	if err != nil {
		return false
	}
	return cosine(va, vb) >= PromotionDefinitionAbove
}
