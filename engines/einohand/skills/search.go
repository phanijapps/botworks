package skills

import (
	"context"
	"encoding/json"
	"fmt"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// SearchName is the inner capability name for `karta skill search QUERY`.
const SearchName = "skill_search"

type searchTool struct {
	rows func() []registry.SkillEntry
}

// NewSearchTool returns the `skill_search` capability over a lazy row source.
func NewSearchTool(rows func() []registry.SkillEntry) domain.Tool {
	return &searchTool{rows: rows}
}

func (t *searchTool) Name() string { return SearchName }

func (t *searchTool) Def() domain.Def {
	return domain.Def{
		Name:        SearchName,
		Description: "Search the skills this chat may read by meaning — name, description, what it is for — and list the matches (name, description, path); load one with `karta skill load NAME`",
		ParamsJSON:  `{"type":"object","properties":{"query":{"type":"string","description":"what the task needs, in a few words"}},"required":["query"]}`,
	}
}

func (t *searchTool) Exec(_ context.Context, argsJSON string) domain.Result {
	var args struct{ Query string }
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return domain.Result{Err: fmt.Errorf("skill_search: %w", err)}
	}
	if args.Query == "" {
		return domain.Result{Err: fmt.Errorf("skill_search: query is required")}
	}
	var entries []registry.SkillEntry
	if t.rows != nil {
		entries = t.rows()
	}
	hits := registry.Search(entries, args.Query)
	more := 0
	if len(hits) > 8 {
		more = len(hits) - 8
		hits = hits[:8]
	}
	if len(hits) == 0 {
		return domain.Result{Output: "No skill matches " + fmt.Sprintf("%q", args.Query) + ". `karta skill list` lists them all.\n"}
	}
	out := registry.PlainRows(hits)
	if more > 0 {
		out += fmt.Sprintf("… and %d more matched: `karta skill list` lists them all.\n", more)
	}
	return domain.Result{Output: out}
}
