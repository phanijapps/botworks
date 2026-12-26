package eino

import (
	"context"
	"encoding/json"

	"zbot/zh/domain"
)

// standInProvider offers the builtins' two names so the engine's tests
// compose a tool plane without importing the tools shard (rule 6.2). The
// control_origin tests exercise the StableBuiltinClass seam through their
// own tools; everything else needs only a provider with the names.
type standInProvider struct{}

func (standInProvider) Tools() []domain.Tool {
	return []domain.Tool{standInTool{name: "clock.now", class: "builtin.clock.v1"}, standInTool{name: "echo", class: "builtin.echo.v1"}}
}

// standInTool is a builtin stand-in that carries the versioned class the
// control-origin tests read through domain.BuiltinClassOf.
type standInTool struct{ name, class string }

func (t standInTool) Def() domain.Def      { return domain.Def{Name: t.name} }
func (t standInTool) BuiltinClass() string { return t.class }

// Exec echoes like the real builtins: "echo" returns the request's text
// (tests read it back as the child's cited source), "clock.now" its name.
func (t standInTool) Exec(_ context.Context, args string) domain.Result {
	if t.name == "echo" {
		var in struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal([]byte(args), &in)
		return domain.Result{Output: in.Text}
	}
	return domain.Result{Output: t.name}
}
