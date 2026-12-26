package eino

import "zbot/shard/engine/store"

// actorToolNames lists the tool rows before seq that an actor itself used,
// starting from seed. The rows are the ROOT's window: a delegation or
// delegation-read row here is the parent's act (the one that spawned a
// child), not the child's. Attributing it made every restored child fail the
// depth policy for the parent's own delegation; the root's own delegations
// are admitted by depth cap at runtime, not by the agent's MaxDepth.
func actorToolNames(rows []store.Message, before int64, seed ...string) map[string]struct{} {
	names := make(map[string]struct{}, len(seed)+4)
	for _, s := range seed {
		names[s] = struct{}{}
	}
	for _, row := range rows {
		if row.Role == "tool" && row.Seq < before && !delegationToolName(row.ToolName) && row.ToolName != readDelegationName {
			names[row.ToolName] = struct{}{}
		}
	}
	return names
}
