package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// Inner capability names for `karta agent list` and `karta agent show NAME`.
const (
	ListName = "agent_list"
	ShowName = "agent_show"
)

type listTool struct {
	snapshot func() registry.Snapshot
}

// NewListTool returns the `agent_list` capability (`karta agent list`).
func NewListTool(snapshot func() registry.Snapshot) domain.Tool {
	return &listTool{snapshot: snapshot}
}

func (*listTool) Name() string { return ListName }

func (*listTool) Def() domain.Def {
	return domain.Def{
		Name:        ListName,
		Description: "List configured agent definitions (name, workspace ward/folder, model, description)",
		ParamsJSON:  `{"type":"object","properties":{}}`,
	}
}

// PrepareRead pins the immutable authorized roster for this operation.
func (t *listTool) PrepareRead(args string) func(context.Context) domain.Result {
	if t.snapshot == nil {
		return nil
	}
	snap := t.snapshot()
	tool := listTool{snapshot: func() registry.Snapshot { return snap }}
	return func(ctx context.Context) domain.Result { return tool.Exec(ctx, args) }
}

func (t *listTool) Exec(context.Context, string) domain.Result {
	if t.snapshot == nil {
		return domain.Result{Output: "No agents are configured.\n"}
	}
	snap := t.snapshot()
	names := Names(snap)
	if len(names) == 0 {
		return domain.Result{Output: "No agents are configured.\n"}
	}
	var b strings.Builder
	b.WriteString("Configured agents:\n")
	for _, name := range names {
		spec := snap.Agents[name]
		ws := workspaceLabel(spec)
		fmt.Fprintf(&b, "  $%s", spec.Name)
		if ws != "" {
			fmt.Fprintf(&b, " [%s]", ws)
		}
		if spec.Description != "" {
			fmt.Fprintf(&b, " — %s", strings.Join(strings.Fields(spec.Description), " "))
		}
		b.WriteByte('\n')
	}
	return domain.Result{Output: b.String()}
}

type showTool struct {
	snapshot func() registry.Snapshot
}

// NewShowTool returns the `agent_show` capability (`karta agent show NAME`).
func NewShowTool(snapshot func() registry.Snapshot) domain.Tool {
	return &showTool{snapshot: snapshot}
}

func (*showTool) Name() string { return ShowName }

func (*showTool) Def() domain.Def {
	return domain.Def{
		Name:        ShowName,
		Description: "Show one agent definition's workspace, workflow limits, capabilities, and description",
		ParamsJSON:  `{"type":"object","properties":{"name":{"type":"string","description":"agent name"}},"required":["name"]}`,
	}
}

func (t *showTool) PrepareRead(args string) func(context.Context) domain.Result {
	if t.snapshot == nil {
		return nil
	}
	snap := t.snapshot()
	tool := showTool{snapshot: func() registry.Snapshot { return snap }}
	return func(ctx context.Context) domain.Result { return tool.Exec(ctx, args) }
}

func (t *showTool) Exec(_ context.Context, argsJSON string) domain.Result {
	var a struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &a); err != nil || strings.TrimSpace(a.Name) == "" {
		return domain.Result{Err: fmt.Errorf("agent_show: name is required")}
	}
	if t.snapshot == nil {
		return domain.Result{Err: fmt.Errorf("agent_show: no agent roster")}
	}
	spec, err := Resolve(t.snapshot(), strings.TrimSpace(a.Name))
	if err != nil {
		return domain.Result{Err: err}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Agent: %s ($%s)\n", spec.Name, spec.Name)
	if spec.DisplayName != "" {
		fmt.Fprintf(&b, "Display name: %s\n", spec.DisplayName)
	}
	if spec.Description != "" {
		fmt.Fprintf(&b, "Description: %s\n", spec.Description)
	}
	if ws := workspaceLabel(spec); ws != "" {
		fmt.Fprintf(&b, "Workspace: %s\n", ws)
	}
	if spec.Model != "" {
		fmt.Fprintf(&b, "Model: %s\n", spec.Model)
	}
	if spec.MaxSteps > 0 {
		fmt.Fprintf(&b, "Max steps: %d\n", spec.MaxSteps)
	}
	if spec.MaxParallel > 0 {
		fmt.Fprintf(&b, "Max parallel subagents: %d\n", spec.MaxParallel)
	}
	if spec.Tools != nil {
		if len(spec.Tools) == 0 {
			fmt.Fprintf(&b, "Tools allowlist: (none)\n")
		} else {
			fmt.Fprintf(&b, "Tools allowlist: %s\n", strings.Join(spec.Tools, ", "))
		}
	}
	if spec.MCPs != nil {
		if len(spec.MCPs) == 0 {
			fmt.Fprintf(&b, "MCPs allowlist: (none)\n")
		} else {
			fmt.Fprintf(&b, "MCPs allowlist: %s\n", strings.Join(spec.MCPs, ", "))
		}
	}
	fmt.Fprintf(&b, "Shared memory recall: %t (limit %d)\n", spec.WantMemoryRecall(), spec.EffectiveMemoryRecallLimit())
	fmt.Fprintf(&b, "Skills: %t\n", spec.WantSkills())
	return domain.Result{Output: b.String()}
}

func workspaceLabel(spec registry.AgentSpec) string {
	switch {
	case spec.Ward != "":
		return "ward:" + spec.Ward
	case spec.Folder != "":
		return "folder:" + spec.Folder
	default:
		return ""
	}
}
