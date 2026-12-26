package eino

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
)

// validateReviewVerdict accepts only a complete, positive model assessment.
// It is a relevance judgment over supplied material, not factual verification.
func validateReviewVerdict(raw string, packet EvidenceReviewPacket) error {
	if len(raw) == 0 || len(raw) > 8192 {
		return errors.New("evidence review: invalid verdict size")
	}
	var verdict struct {
		GoalCovered *bool `json:"goal_covered"`
		NoConflicts *bool `json:"no_conflicts"`
		Criteria    []struct {
			ID           string   `json:"id"`
			Supported    *bool    `json:"supported"`
			EvidenceRefs []string `json:"evidence_refs"`
		} `json:"criteria"`
	}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&verdict); err != nil {
		return errors.New("evidence review: malformed verdict")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("evidence review: trailing verdict data")
	}
	if verdict.GoalCovered == nil || !*verdict.GoalCovered || verdict.NoConflicts == nil || !*verdict.NoConflicts || len(verdict.Criteria) != len(packet.Criteria) || len(packet.Criteria) == 0 {
		return errors.New("evidence review: goal coverage or conflicts unresolved")
	}
	expected := make(map[string]EvidenceReviewCriterion, len(packet.Criteria))
	for _, criterion := range packet.Criteria {
		expected[criterion.ID] = criterion
	}
	seen := make(map[string]bool)
	for _, item := range verdict.Criteria {
		criterion, ok := expected[item.ID]
		if !ok || seen[item.ID] || item.Supported == nil || !*item.Supported || len(item.EvidenceRefs) == 0 || len(item.EvidenceRefs) > len(criterion.EvidenceRefs) {
			return errors.New("evidence review: criterion is unsupported")
		}
		seen[item.ID] = true
		allowed := make(map[string]bool, len(criterion.EvidenceRefs))
		for _, ref := range criterion.EvidenceRefs {
			allowed[ref] = true
		}
		for _, ref := range item.EvidenceRefs {
			if !allowed[ref] {
				return errors.New("evidence review: invalid source reference")
			}
			delete(allowed, ref)
		}
	}
	return nil
}
