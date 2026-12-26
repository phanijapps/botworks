// Package skills implements einohand's FreeHand skill discovery capabilities
// (`karta skill list` and `karta skill search`).
package skills

import (
	"context"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// ListName is the inner capability name for `karta skill list`.
const ListName = "skill_list"

type listTool struct {
	rows func() []registry.SkillEntry
}

// NewListTool returns the `skill_list` capability over a lazy row source.
func NewListTool(rows func() []registry.SkillEntry) domain.Tool {
	return &listTool{rows: rows}
}

func (t *listTool) Name() string { return ListName }

func (t *listTool) Def() domain.Def {
	return domain.Def{
		Name:        ListName,
		Description: "List the skills this chat may read (name, description, path) — load one with `karta skill load NAME` when a task matches its description",
		ParamsJSON:  `{"type":"object","properties":{}}`,
	}
}

func (t *listTool) Exec(context.Context, string) domain.Result {
	var entries []registry.SkillEntry
	if t.rows != nil {
		entries = t.rows()
	}
	if registry.PlainRows(entries) == "" {
		return domain.Result{Output: "No skills are indexed for this run.\n"}
	}
	return domain.Result{Output: registry.ListRows(entries)}
}
