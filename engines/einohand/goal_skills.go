package einohand

// The goal run's skill tools (34, 35, S6).

import (
	"zbot/engine/einohand/lib/registry"
	handskills "zbot/engine/einohand/skills"
	"zbot/zh/domain"
)

// withSkillList adds the engine's own `skill_list` and `skill_search`
// tools (34, 35) when the root supplies the session's skills.
func withSkillList(tools []domain.Tool, rows func(string) []registry.SkillEntry, roots func(string) handskills.LoadRoots, sessionID string) []domain.Tool {
	if rows == nil {
		return tools
	}
	entries := func() []registry.SkillEntry { return rows(sessionID) }
	tools = append(tools, handskills.NewListTool(entries), handskills.NewSearchTool(entries))
	if roots != nil { // the load verb, where roots are known (S6): a listed skill can be read
		root := roots(sessionID)
		tools = append(tools, handskills.NewLoadTool(entries, root), handskills.NewReadTool(entries, root))
	}
	return tools
}
