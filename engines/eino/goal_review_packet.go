package eino

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"zbot/shard/engine/store"
)

// EvidenceReviewCriterion is an authoritative criterion with host-checked
// approved source references. The text and sources are untrusted data.
type EvidenceReviewCriterion struct {
	ID           string   `json:"id"`
	Text         string   `json:"criterion"`
	EvidenceRefs []string `json:"evidence_refs"`
}

// EvidenceReviewPacket contains only one active attempt's complete, bounded
// approved root source views. It does not establish factual correctness.
type EvidenceReviewPacket struct {
	Goal         string                    `json:"goal"`
	Instructions store.ReviewInstructions  `json:"instructions"`
	Criteria     []EvidenceReviewCriterion `json:"criteria"`
	Sources      []store.SynthesisEvidence `json:"sources"`
}

func (in runInput) evidenceReviewPacket(ctx context.Context, a *Adapter) (EvidenceReviewPacket, error) {
	var packet EvidenceReviewPacket
	if in.isChild || !in.reviewOriginalIntentOwner || in.plan == nil || in.progress == nil || in.attemptID == nil || *in.attemptID == "" || len(in.goal) == 0 || len(in.goal) > 8192 {
		return packet, errors.New("evidence review unavailable")
	}
	sources, err := a.st.CompleteGoalEvidence(ctx, in.sessionID, in.execID, *in.attemptID)
	if err != nil {
		return packet, err
	}
	instructions, err := a.st.CaptureReviewInstructions(ctx, in.sessionID, in.execID, *in.attemptID)
	if err != nil || len(instructions.Messages) != 1 || !instructions.Messages[0].Current || instructions.Messages[0].Text != in.goal || instructions.OriginalGoal != in.goal {
		return packet, errors.New("evidence review: instruction snapshot unavailable")
	}
	// Steering chronology must be proven end to end before any inference: a
	// still-pending instruction, or one whose submission or outcome lost its
	// independent receipt, is a gap that declines the review here.
	for _, item := range instructions.Steering {
		if !item.SubmissionProven || !item.StatusProven {
			return packet, fmt.Errorf("evidence review: steering chronology unproven (%s)", item.Status)
		}
	}
	sourceIDs := make(map[string]bool, len(sources))
	for _, source := range sources {
		sourceIDs[source.ID] = true
	}
	in.plan.mu.Lock()
	defer in.plan.mu.Unlock()
	in.progress.mu.Lock()
	defer in.progress.mu.Unlock()
	if in.progress.state.Truncated {
		return packet, errors.New("evidence review: progress is incomplete")
	}
	for _, finding := range in.progress.state.Findings {
		if finding.Status == "conflicting" || finding.Status == "unavailable" {
			return packet, errors.New("evidence review: unresolved finding")
		}
	}
	requirements := make(map[string][]string)
	for _, requirement := range in.progress.state.Unresolved {
		if requirement.Status != "evidence_attached" || len(requirement.EvidenceRefs) == 0 {
			return packet, errors.New("evidence review: unresolved requirement")
		}
		for _, ref := range requirement.EvidenceRefs {
			if !sourceIDs[ref] {
				return packet, errors.New("evidence review: source not in complete packet")
			}
		}
		key := requirement.StepID + "\x00" + requirement.Criterion
		if _, exists := requirements[key]; exists {
			return packet, errors.New("evidence review: duplicate requirement")
		}
		requirements[key] = append([]string(nil), requirement.EvidenceRefs...)
	}
	for _, step := range in.plan.plan.Steps {
		if step.Status != "completed" {
			return packet, errors.New("evidence review: unfinished plan")
		}
		for _, criterion := range step.AcceptanceCriteria {
			if len(packet.Criteria) >= 16 || len(criterion) == 0 || len(criterion) > 1024 {
				return EvidenceReviewPacket{}, errors.New("evidence review: criteria exceed bounds")
			}
			// Model-authored paraphrases have no source provenance and may
			// quote material that current policy no longer authorizes.
			if !strings.Contains(in.goal, criterion) {
				return EvidenceReviewPacket{}, errors.New("evidence review: criterion is not explicitly present in the goal")
			}
			refs, ok := requirements[step.ID+"\x00"+criterion]
			if !ok {
				return EvidenceReviewPacket{}, errors.New("evidence review: requirement missing from progress")
			}
			packet.Criteria = append(packet.Criteria, EvidenceReviewCriterion{ID: fmt.Sprintf("c%d", len(packet.Criteria)+1), Text: criterion, EvidenceRefs: refs})
		}
	}
	if len(packet.Criteria) == 0 || len(packet.Criteria) != len(requirements) {
		return EvidenceReviewPacket{}, errors.New("evidence review: incomplete criteria")
	}
	packet.Goal, packet.Sources, packet.Instructions = in.goal, sources, instructions
	return packet, nil
}
