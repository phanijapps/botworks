package main

import (
	"context"
	"net/http"

	c "zbot/daemon/apiclient"
)

func (g *genAPI) submitGoal(ctx context.Context, sessionID, submissionID string, input c.GoalSubmissionInput) (*c.GoalSubmission, error) {
	r, err := g.typed.SubmitSessionGoalWithResponse(ctx, sessionID, submissionID, input)
	if err != nil {
		return nil, g.wrap(ctx, err)
	}
	return goalResponse(r.JSON200, r.HTTPResponse, r.Body)
}

func (g *genAPI) readGoal(ctx context.Context, sessionID, submissionID string) (*c.GoalSubmission, error) {
	r, err := g.typed.GetGoalSubmissionWithResponse(ctx, sessionID, submissionID)
	if err != nil {
		return nil, g.wrap(ctx, err)
	}
	return goalResponse(r.JSON200, r.HTTPResponse, r.Body)
}

func goalResponse(goal *c.GoalSubmission, response *http.Response, body []byte) (*c.GoalSubmission, error) {
	if goal != nil {
		return goal, nil
	}
	err := apiErr(status(response), body)
	if err.Status == http.StatusNotImplemented || err.Status == http.StatusNotFound && err.Code == "" {
		err.Code, err.Message = "unsupported_daemon", "this daemon version does not expose goal submissions"
	}
	return nil, err
}

func (g *genAPI) cancelGoal(ctx context.Context, sessionID, submissionID string) (*c.GoalSubmission, error) {
	goal, err := g.readGoal(ctx, sessionID, submissionID)
	if err != nil {
		return nil, err
	}
	if goal.Status != "running" {
		return goal, nil
	}
	jsonHeader := func(_ context.Context, r *http.Request) error {
		r.Header.Set("Content-Type", "application/json")
		return nil
	}
	r, err := g.typed.CancelSessionWithResponse(ctx, sessionID, &c.CancelSessionParams{RunId: &goal.RunId}, jsonHeader)
	if err != nil {
		return nil, g.wrap(ctx, err)
	}
	if r.JSON200 == nil {
		return nil, apiErr(status(r.HTTPResponse), r.Body)
	}
	return g.readGoal(ctx, sessionID, submissionID)
}
