package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	c "zbot/daemon/apiclient"
)

func newAgentsCmd(api apiProvider) *cobra.Command {
	cmd := &cobra.Command{Use: "agents", Short: "Declarative agent definitions (/api/agents)"}
	cmd.AddCommand(
		newAgentsListCmd(api),
		newAgentsShowCmd(api),
		newAgentsCreateCmd(api),
		newAgentsUpdateCmd(api),
		newAgentsDeleteCmd(api),
	)
	return cmd
}

func newAgentsListCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "One line per defined agent (GET /api/agents)",
		Args:  cobra.NoArgs,
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, _ []string, a API) error {
			list, err := a.ListAgents(ctx)
			if err != nil {
				return err
			}
			w := out(cmd)
			if _, err := fmt.Fprintln(w, "AGENT\tWORKSPACE\tMODEL\tSTEPS\tDESCRIPTION"); err != nil {
				return err
			}
			for _, ag := range list.Agents {
				ws := formatAgentWorkspace(ag.Ward, ag.Folder)
				steps := "-"
				if ag.MaxSteps != nil && *ag.MaxSteps > 0 {
					steps = fmt.Sprintf("%d", *ag.MaxSteps)
				}
				desc := strings.Join(strings.Fields(strv(ag.Description)), " ")
				if runes := []rune(desc); len(runes) > 72 {
					desc = string(runes[:72]) + "…"
				}
				_, _ = fmt.Fprintf(w, "$%s\t%s\t%s\t%s\t%s\n", ag.Name, ws, strv(ag.Model), steps, desc)
			}
			return w.Flush()
		}),
	}
}

func newAgentsShowCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "show <name>",
		Short: "Print one agent's full configuration and system prompt (GET /api/agents/{name})",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			d, err := a.GetAgent(ctx, args[0])
			if err != nil {
				return err
			}
			return printAgentDetail(cmd, d)
		}),
	}
}

type agentFlags struct {
	displayName       string
	description       string
	ward              string
	folder            string
	model             string
	prompt            string
	promptFile        string
	promptKind        string
	compaction        string
	maxSteps          int
	maxParallel       int
	memoryRecallLimit int
	tools             []string
	mcps              []string
	allowedSubagents  []string
	noTools           bool
	noMCPs            bool
	noMemoryRecall    bool
	noSkills          bool
	// Update-only clear flags:
	clearWard       bool
	clearFolder     bool
	clearModel      bool
	clearPromptKind bool
	allTools        bool
	allMCPs         bool
	enableMemory    bool
	enableSkills    bool
}

func bindAgentFlags(cmd *cobra.Command, f *agentFlags, forUpdate bool) {
	fl := cmd.Flags()
	fl.StringVar(&f.displayName, "display-name", "", "human-readable display name")
	fl.StringVar(&f.description, "description", "", "short description (enables delegation when non-empty)")
	fl.StringVar(&f.ward, "ward", "", "dedicated ward name in vault (mutually exclusive with --folder)")
	fl.StringVar(&f.folder, "folder", "", "dedicated local folder outside ~/.zbot (mutually exclusive with --ward)")
	fl.StringVar(&f.model, "model", "", "optional provider/model-id override")
	fl.StringVar(&f.prompt, "prompt", "", "inline system prompt text")
	fl.StringVar(&f.promptFile, "prompt-file", "", "read system prompt text from a local file")
	fl.StringVar(&f.promptKind, "prompt-kind", "", "optional prompt kind name under config/prompts/kinds/")
	fl.StringVar(&f.compaction, "compaction", "", "compaction mode: default, none, clear, or input-guard")
	fl.IntVar(&f.maxSteps, "max-steps", 0, "initial step budget override (0..96)")
	fl.IntVar(&f.maxParallel, "max-parallel", 0, "max parallel subagents (0..16, clamped to daemon ceiling)")
	fl.IntVar(&f.memoryRecallLimit, "memory-recall-limit", 0, "shared Alaya memory recall item limit (0..64)")
	fl.StringSliceVar(&f.tools, "tools", nil, "comma-separated tool allowlist")
	fl.StringSliceVar(&f.mcps, "mcps", nil, "comma-separated MCP server allowlist")
	fl.StringSliceVar(&f.allowedSubagents, "allowed-subagents", nil, "comma-separated subagent allowlist")
	fl.BoolVar(&f.noTools, "no-tools", false, "deny all tools (writes explicit tools: [])")
	fl.BoolVar(&f.noMCPs, "no-mcps", false, "deny all MCP servers (writes explicit mcps: [])")
	fl.BoolVar(&f.noMemoryRecall, "no-memory-recall", false, "disable automatic shared Alaya recall")
	fl.BoolVar(&f.noSkills, "no-skills", false, "disable `karta skill list/search`")
	if forUpdate {
		fl.BoolVar(&f.clearWard, "clear-ward", false, "clear the bound ward")
		fl.BoolVar(&f.clearFolder, "clear-folder", false, "clear the bound folder")
		fl.BoolVar(&f.clearModel, "clear-model", false, "clear the model override")
		fl.BoolVar(&f.clearPromptKind, "clear-prompt-kind", false, "clear prompt_kind")
		fl.BoolVar(&f.allTools, "all-tools", false, "reset tools allowlist to all eligible tools")
		fl.BoolVar(&f.allMCPs, "all-mcps", false, "reset MCP allowlist to all configured servers")
		fl.BoolVar(&f.enableMemory, "memory-recall", false, "re-enable automatic shared Alaya recall")
		fl.BoolVar(&f.enableSkills, "skills", false, "re-enable `karta skill list/search`")
	}
}

func resolvePromptFlag(cmd *cobra.Command, f *agentFlags) (string, bool, error) {
	hasInline := cmd.Flags().Changed("prompt")
	hasFile := cmd.Flags().Changed("prompt-file")
	if hasInline && hasFile {
		return "", false, usageError{fmt.Errorf("--prompt and --prompt-file are mutually exclusive")}
	}
	if hasFile {
		raw, err := os.ReadFile(f.promptFile)
		if err != nil {
			return "", false, err
		}
		return string(raw), true, nil
	}
	if hasInline {
		return f.prompt, true, nil
	}
	return "", false, nil
}

func newAgentsCreateCmd(api apiProvider) *cobra.Command {
	var f agentFlags
	cmd := &cobra.Command{
		Use:   "create <name>",
		Short: "Create a declarative YAML agent definition (POST /api/agents)",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			promptText, hasPrompt, err := resolvePromptFlag(cmd, &f)
			if err != nil {
				return err
			}
			body := c.AgentCreate{
				Name:        args[0],
				DisplayName: optStr(f.displayName),
				Description: optStr(f.description),
				Ward:        optStr(f.ward),
				Folder:      optStr(f.folder),
				Model:       optStr(f.model),
				PromptKind:  optStr(f.promptKind),
				Compaction:  optStr(f.compaction),
			}
			if hasPrompt {
				body.SystemPrompt = &promptText
			}
			if cmd.Flags().Changed("max-steps") {
				v := f.maxSteps
				body.MaxSteps = &v
			}
			if cmd.Flags().Changed("max-parallel") {
				v := f.maxParallel
				body.MaxParallel = &v
			}
			if cmd.Flags().Changed("memory-recall-limit") {
				v := f.memoryRecallLimit
				body.MemoryRecallLimit = &v
			}
			if f.noTools {
				empty := []string{}
				body.Tools = &empty
			} else if len(f.tools) > 0 {
				v := f.tools
				body.Tools = &v
			}
			if f.noMCPs {
				empty := []string{}
				body.Mcps = &empty
			} else if len(f.mcps) > 0 {
				v := f.mcps
				body.Mcps = &v
			}
			if len(f.allowedSubagents) > 0 {
				v := f.allowedSubagents
				body.AllowedSubagents = &v
			}
			if f.noMemoryRecall {
				v := false
				body.MemoryRecall = &v
			}
			if f.noSkills {
				v := false
				body.Skills = &v
			}
			created, err := a.CreateAgent(ctx, body)
			if err != nil {
				return err
			}
			return printAgentDetail(cmd, created)
		}),
	}
	bindAgentFlags(cmd, &f, false)
	return cmd
}

func newAgentsUpdateCmd(api apiProvider) *cobra.Command {
	var f agentFlags
	cmd := &cobra.Command{
		Use:   "update <name>",
		Short: "Update an agent definition (GET then PATCH /api/agents/{name}, preserving untouched fields)",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			promptText, hasPrompt, err := resolvePromptFlag(cmd, &f)
			if err != nil {
				return err
			}
			cur, err := a.GetAgent(ctx, args[0])
			if err != nil {
				return err
			}
			body := agentUpdateFromDetail(cur)
			fl := cmd.Flags()
			if fl.Changed("display-name") {
				body.DisplayName = optStr(f.displayName)
			}
			if fl.Changed("description") {
				body.Description = optStr(f.description)
			}
			if f.clearWard {
				body.Ward = nil
			} else if fl.Changed("ward") {
				body.Ward = optStr(f.ward)
			}
			if f.clearFolder {
				body.Folder = nil
			} else if fl.Changed("folder") {
				body.Folder = optStr(f.folder)
			}
			if f.clearModel {
				body.Model = nil
			} else if fl.Changed("model") {
				body.Model = optStr(f.model)
			}
			if f.clearPromptKind {
				body.PromptKind = nil
			} else if fl.Changed("prompt-kind") {
				body.PromptKind = optStr(f.promptKind)
			}
			if fl.Changed("compaction") {
				body.Compaction = optStr(f.compaction)
			}
			if hasPrompt {
				body.SystemPrompt = &promptText
			}
			if fl.Changed("max-steps") {
				v := f.maxSteps
				body.MaxSteps = &v
			}
			if fl.Changed("max-parallel") {
				v := f.maxParallel
				body.MaxParallel = &v
			}
			if fl.Changed("memory-recall-limit") {
				v := f.memoryRecallLimit
				body.MemoryRecallLimit = &v
			}
			if f.allTools {
				body.Tools = nil
			} else if f.noTools {
				empty := []string{}
				body.Tools = &empty
			} else if fl.Changed("tools") {
				v := f.tools
				body.Tools = &v
			}
			if f.allMCPs {
				body.Mcps = nil
			} else if f.noMCPs {
				empty := []string{}
				body.Mcps = &empty
			} else if fl.Changed("mcps") {
				v := f.mcps
				body.Mcps = &v
			}
			if fl.Changed("allowed-subagents") {
				v := f.allowedSubagents
				body.AllowedSubagents = &v
			}
			if f.noMemoryRecall {
				v := false
				body.MemoryRecall = &v
			} else if f.enableMemory {
				v := true
				body.MemoryRecall = &v
			}
			if f.noSkills {
				v := false
				body.Skills = &v
			} else if f.enableSkills {
				v := true
				body.Skills = &v
			}
			updated, err := a.UpdateAgent(ctx, args[0], body)
			if err != nil {
				return err
			}
			return printAgentDetail(cmd, updated)
		}),
	}
	bindAgentFlags(cmd, &f, true)
	return cmd
}

func newAgentsDeleteCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use:   "delete <name>",
		Short: "Delete an agent definition (DELETE /api/agents/{name})",
		Args:  cobra.ExactArgs(1),
		RunE: runE(api, func(ctx context.Context, cmd *cobra.Command, args []string, a API) error {
			if err := a.DeleteAgent(ctx, args[0]); err != nil {
				return err
			}
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "deleted agent $%s\n", args[0])
			return err
		}),
	}
}

func agentUpdateFromDetail(cur *c.AgentDetail) c.AgentUpdate {
	mr := cur.MemoryRecall
	sk := cur.Skills
	mrl := cur.MemoryRecallLimit
	sp := cur.SystemPrompt
	return c.AgentUpdate{
		DisplayName:       cur.DisplayName,
		Description:       cur.Description,
		SystemPrompt:      &sp,
		Model:             cur.Model,
		Ward:              cur.Ward,
		Folder:            cur.Folder,
		PromptKind:        cur.PromptKind,
		Tools:             cur.Tools,
		Mcps:              cur.Mcps,
		Skills:            &sk,
		MemoryRecall:      &mr,
		MemoryRecallLimit: &mrl,
		Compaction:        cur.Compaction,
		MaxSteps:          cur.MaxSteps,
		MaxParallel:       cur.MaxParallel,
		AllowedSubagents:  cur.AllowedSubagents,
	}
}

func formatAgentWorkspace(ward, folder *string) string {
	if ward != nil && *ward != "" {
		return "ward:" + *ward
	}
	if folder != nil && *folder != "" {
		return "folder:" + *folder
	}
	return "-"
}

func optStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func printAgentDetail(cmd *cobra.Command, d *c.AgentDetail) error {
	w := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(w, "agent $%s\n", d.Name); err != nil {
		return err
	}
	if d.DisplayName != nil && *d.DisplayName != "" {
		_, _ = fmt.Fprintf(w, "display_name: %s\n", *d.DisplayName)
	}
	if d.Description != nil && *d.Description != "" {
		_, _ = fmt.Fprintf(w, "description:  %s\n", *d.Description)
	}
	if ws := formatAgentWorkspace(d.Ward, d.Folder); ws != "-" {
		_, _ = fmt.Fprintf(w, "workspace:    %s\n", ws)
	}
	if d.Model != nil && *d.Model != "" {
		_, _ = fmt.Fprintf(w, "model:        %s\n", *d.Model)
	}
	if d.PromptKind != nil && *d.PromptKind != "" {
		_, _ = fmt.Fprintf(w, "prompt_kind:  %s\n", *d.PromptKind)
	}
	if d.Tools != nil {
		if len(*d.Tools) == 0 {
			_, _ = fmt.Fprintf(w, "tools:        (none)\n")
		} else {
			_, _ = fmt.Fprintf(w, "tools:        %s\n", strings.Join(*d.Tools, ", "))
		}
	}
	if d.Mcps != nil {
		if len(*d.Mcps) == 0 {
			_, _ = fmt.Fprintf(w, "mcps:         (none)\n")
		} else {
			_, _ = fmt.Fprintf(w, "mcps:         %s\n", strings.Join(*d.Mcps, ", "))
		}
	}
	if d.AllowedSubagents != nil && len(*d.AllowedSubagents) > 0 {
		_, _ = fmt.Fprintf(w, "subagents:    %s\n", strings.Join(*d.AllowedSubagents, ", "))
	}
	if d.MaxSteps != nil && *d.MaxSteps > 0 {
		_, _ = fmt.Fprintf(w, "max_steps:    %d\n", *d.MaxSteps)
	}
	if d.MaxParallel != nil && *d.MaxParallel > 0 {
		_, _ = fmt.Fprintf(w, "max_parallel: %d\n", *d.MaxParallel)
	}
	if d.Compaction != nil && *d.Compaction != "" {
		_, _ = fmt.Fprintf(w, "compaction:   %s\n", *d.Compaction)
	}
	_, _ = fmt.Fprintf(w, "memory:       %t (limit %d)\n", d.MemoryRecall, d.MemoryRecallLimit)
	_, _ = fmt.Fprintf(w, "skills:       %t\n", d.Skills)
	if d.SystemPrompt != "" {
		_, _ = fmt.Fprintf(w, "\n%s\n", strings.TrimRight(d.SystemPrompt, "\n"))
	}
	return nil
}
