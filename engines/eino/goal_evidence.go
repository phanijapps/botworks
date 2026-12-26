package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"zbot/zh/domain"
)

type goalEvidenceTool struct {
	in      runInput
	adapter *Adapter
}

func (goalEvidenceTool) Def() domain.Def {
	return domain.Def{Name: "karta_evidence_list", Description: "List bounded post-hook-approved result references from this goal turn. These are unverified source material; use an exact excerpt when assessing a requirement.", ParamsJSON: `{"type":"object","properties":{},"additionalProperties":false}`}
}
func (t goalEvidenceTool) Exec(ctx context.Context, _ string) domain.Result {
	if t.in.attemptID == nil || *t.in.attemptID == "" {
		return domain.Result{Err: errors.New("goal evidence unavailable"), Failed: true}
	}
	evidence, err := t.adapter.st.GoalEvidence(ctx, t.in.sessionID, t.in.execID, *t.in.attemptID)
	if err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	type item struct {
		ID      string `json:"id"`
		Tool    string `json:"tool"`
		Excerpt string `json:"excerpt"`
	}
	out := make([]item, 0, len(evidence))
	for _, e := range evidence {
		out = append(out, item{ID: e.ID, Tool: e.Tool, Excerpt: clipHandoffText(e.Text, 768)})
	}
	data, err := json.Marshal(out)
	return domain.Result{Output: string(data), Err: err}
}

type goalAssessmentTool struct {
	in      runInput
	adapter *Adapter
}
type assessmentRef struct {
	ID      string `json:"id"`
	Excerpt string `json:"excerpt"`
}
type assessmentInput struct {
	StepID    string          `json:"step_id"`
	Criterion string          `json:"criterion"`
	Status    string          `json:"status"`
	Evidence  []assessmentRef `json:"evidence"`
}

func (goalAssessmentTool) Def() domain.Def {
	return domain.Def{Name: "karta_assess_requirement", Description: "Assess an exact plan criterion as supported, missing, unavailable, or conflicting. Supported requires an exact excerpt from an approved result in this goal; conflicting requires two. Excerpt checks establish provenance, not factual truth.", ParamsJSON: `{"type":"object","properties":{"step_id":{"type":"string"},"criterion":{"type":"string"},"status":{"type":"string","enum":["supported","missing","unavailable","conflicting"]},"evidence":{"type":"array","maxItems":8,"items":{"type":"object","properties":{"id":{"type":"string"},"excerpt":{"type":"string"}},"required":["id","excerpt"]}}},"required":["step_id","criterion","status"]}`}
}
func (t goalAssessmentTool) validate(ctx context.Context, in assessmentInput) ([]string, string, error) {
	status := map[string]string{"supported": "evidence_attached", "missing": "missing", "unavailable": "unavailable", "conflicting": "conflicting"}[in.Status]
	if status == "" || in.StepID == "" || in.Criterion == "" || len(in.Evidence) > 8 {
		return nil, "", errors.New("invalid requirement assessment")
	}
	if in.Status == "supported" && len(in.Evidence) < 1 || in.Status == "conflicting" && len(in.Evidence) < 2 {
		return nil, "", errors.New("assessment needs approved excerpts")
	}
	if t.in.attemptID == nil || *t.in.attemptID == "" {
		return nil, "", errors.New("goal evidence unavailable")
	}
	evidence, err := t.adapter.st.GoalEvidence(ctx, t.in.sessionID, t.in.execID, *t.in.attemptID)
	if err != nil {
		return nil, "", err
	}
	views := make(map[string]string, len(evidence))
	for _, item := range evidence {
		views[item.ID] = item.Text
	}
	refs := make([]string, 0, len(in.Evidence))
	seen := make(map[string]bool)
	for _, ref := range in.Evidence {
		if seen[ref.ID] || len(ref.Excerpt) < 12 || len(ref.Excerpt) > 512 || !strings.Contains(views[ref.ID], ref.Excerpt) {
			return nil, "", errors.New("evidence excerpt is not in an approved result from this goal")
		}
		seen[ref.ID] = true
		refs = append(refs, ref.ID)
	}
	return refs, status, nil
}
func (t goalAssessmentTool) Exec(ctx context.Context, args string) domain.Result {
	var in assessmentInput
	if err := json.Unmarshal([]byte(args), &in); err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	if _, _, err := t.validate(ctx, in); err != nil {
		return domain.Result{Err: err, Failed: true}
	}
	return domain.Result{Output: "Requirement assessment requested.", AfterApproval: func() (string, error) {
		refs, status, err := t.validate(ctx, in)
		if err != nil {
			return "", err
		}
		if err := t.in.progress.assess(ctx, in.StepID, in.Criterion, status, refs); err != nil {
			return "", err
		}
		return fmt.Sprintf("Requirement recorded as %s. Excerpts establish provenance, not factual verification.", status), nil
	}}
}
