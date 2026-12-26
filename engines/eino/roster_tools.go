package eino

import (
	"context"

	"zbot/zh/domain"
)

// skillRosterTool is the `skill` tool the progressive-skills middleware
// injects at BeforeAgent (foreign to the plane) as the roster sees it: the
// name and the one-line description the middleware gives the model. The
// roster names every tool a step offers (15); the middleware's own tool
// is an eino tool, not a domain.Tool, so it is described here by name.
type skillRosterTool struct{}

func (skillRosterTool) Def() domain.Def {
	return domain.Def{Name: skillToolName, Description: "load a provisioned skill's body into the conversation by name"}
}
func (skillRosterTool) Exec(context.Context, string) domain.Result {
	return domain.Result{Err: ErrToolNotOffered}
}
