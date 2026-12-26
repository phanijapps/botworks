package apiconformance

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestAgentSetupRecreatesDeletedAgentOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	const ward = "image-analyzer"
	inspect := func(want c.AgentSetupAction) c.AgentSetupInspection {
		t.Helper()
		view, err := driver.Client.InspectAgentSetupWithResponse(ctx, c.AgentSetupLocation{Name: ward})
		if err != nil {
			t.Fatal(err)
		}
		if view.JSON200 == nil || len(view.JSON200.Actions) == 0 || view.JSON200.Actions[0] != want {
			t.Fatalf("inspect %q: %s", want, view.Body)
		}
		return *view.JSON200
	}
	create := func(view c.AgentSetupInspection, action c.AgentSetupAction, operation, prompt string) c.AgentSetupCommit {
		t.Helper()
		role := c.AgentTypeWard
		useWardPrompt := true
		payload := c.AgentSetupCommit{Action: action, OperationId: operation, Fingerprint: view.Fingerprint,
			Location: c.AgentSetupLocation{Name: ward}, Agent: c.AgentCreate{Name: ward, Ward: ptrString(ward),
				Type: &role, WardDefault: &useWardPrompt, WardPrompt: &useWardPrompt, SystemPrompt: &prompt, Soul: ptrString("# Legacy Soul")}}
		committed, err := driver.Client.CommitAgentSetupWithResponse(ctx, payload)
		if err != nil {
			t.Fatal(err)
		}
		if committed.JSON201 == nil {
			t.Fatalf("commit %q: %s", action, committed.Body)
		}
		return payload
	}
	view := inspect("create")
	create(view, "create", "00000000-0000-0000-0000-000000000001", "First instructions")
	marker := filepath.Join(view.Path, ".zbot", "ward-id")
	id, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err := driver.Client.DeleteAgentWithResponse(ctx, ward)
	if err != nil || deleted.StatusCode() != 204 {
		t.Fatalf("delete agent: %v", err)
	}
	if err := os.Rename(view.Path, filepath.Join(d.VaultRoot(), "moved-outside-app")); err != nil {
		t.Fatal(err)
	}
	recovery := inspect("recreate")
	if !recovery.LocalityUnknown || !recovery.LocalOnly {
		t.Fatalf("recovery locality: %+v", recovery)
	}
	payload := create(recovery, "recreate", "00000000-0000-0000-0000-000000000002", "Recovered instructions")
	markerNow, err := os.ReadFile(marker)
	if err != nil || string(markerNow) != string(id) {
		t.Fatalf("ward identity changed: %v", err)
	}
	policy, err := os.ReadFile(filepath.Join(view.Path, ".zbot", "config.yaml"))
	if err != nil || !strings.Contains(string(policy), "local_only: true") {
		t.Fatalf("local-only policy missing: %v", err)
	}
	result, err := driver.Client.CommitAgentSetupWithResponse(ctx, payload)
	if err != nil || result.JSON201 == nil {
		t.Fatalf("retry: %v", err)
	}
	current, err := driver.Client.GetAgentWithResponse(ctx, ward)
	if err != nil || current.JSON200 == nil || current.JSON200.LegacySourceRevision == nil {
		t.Fatalf("read guarded legacy prompt: %v", err)
	}
	source := current.JSON200
	patch := c.AgentPromptPatch{SystemPrompt: ptrString("An explicit change."), LegacySourceRevision: source.LegacySourceRevision}
	preview, err := driver.Client.PreviewAgentPromptWithResponse(ctx, c.AgentPromptPreviewRequest{
		Mode: "configure", Name: ptrString(ward), Revision: source.Revision, Draft: patch,
	})
	if err != nil || preview.JSON200 == nil || strings.Contains(preview.JSON200.CompiledPrompt, *patch.SystemPrompt) ||
		preview.JSON200.LegacySource == nil || *preview.JSON200.LegacySource != "shared" {
		t.Fatalf("preview should label shared policy separately: %v", err)
	}
	shared := filepath.Join(view.Path, ".zbot", "SYSTEM_INSTRUCTIONS.md")
	if err := os.WriteFile(shared, []byte("External update."), 0o600); err != nil {
		t.Fatal(err)
	}
	updated, err := driver.Client.UpdateAgentWithResponse(ctx, ward, c.AgentUpdate{
		Ward: ptrString(ward), Revision: source.Revision, PromptPatch: &patch,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.JSON409 == nil || updated.JSON409.Code != "legacy_prompt_conflict" {
		t.Fatalf("stale legacy prompt update: %d %s", updated.StatusCode(), updated.Body)
	}
	raw, err := os.ReadFile(shared)
	if err != nil || string(raw) != "External update." {
		t.Fatalf("shared prompt replaced: %q, %v", raw, err)
	}
}

func ptrString(s string) *string { return &s }

func TestAuthoredAgentsShareWardOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	location := c.AgentSetupLocation{Name: "shared-notes"}
	incomplete, err := driver.Client.PreviewAgentPromptWithResponse(ctx, c.AgentPromptPreviewRequest{
		Mode: "create", Draft: c.AgentPromptPatch{OperatingInstructions: &c.AgentOperatingInstructions{Identity: ptrString("Preview role")}},
	})
	if err != nil || incomplete.JSON200 == nil || !strings.Contains(incomplete.JSON200.CompiledPrompt, "Preview role") {
		t.Fatalf("incomplete preview: %v", err)
	}
	if _, err := os.Stat(filepath.Join(d.VaultRoot(), location.Name)); !os.IsNotExist(err) {
		t.Fatalf("preview created a ward: %v", err)
	}
	open := func(name, soul, operation string, enabled *bool) c.AgentDetail {
		t.Helper()
		view, err := driver.Client.InspectAgentSetupWithResponse(ctx, location)
		if err != nil || view.JSON200 == nil || len(view.JSON200.Actions) == 0 {
			t.Fatalf("inspect: %v", err)
		}
		role := c.AgentTypeWard
		payload := c.AgentSetupCommit{Action: view.JSON200.Actions[0], OperationId: operation, Fingerprint: view.JSON200.Fingerprint,
			Location: location, Agent: c.AgentCreate{Name: name, Ward: &location.Name, Type: &role, GenerativeUi: enabled,
				OperatingInstructions: &c.AgentOperatingInstructions{Soul: &soul, Goal: ptrString("Keep decisions findable."), Workflow: ptrString("Find the source."), Guardrails: ptrString("Ask before editing.")}}}
		preview, err := driver.Client.PreviewAgentPromptWithResponse(ctx, c.AgentPromptPreviewRequest{
			Mode: "create", Draft: c.AgentPromptPatch{OperatingInstructions: payload.Agent.OperatingInstructions},
		})
		if err != nil || preview.JSON200 == nil {
			t.Fatalf("preview create %s: %v", name, err)
		}
		got, err := driver.Client.CommitAgentSetupWithResponse(ctx, payload)
		if err != nil {
			t.Fatal(err)
		}
		if got.JSON201 == nil || got.JSON201.Soul == nil || *got.JSON201.Soul != soul || got.JSON201.OperatingInstructions == nil {
			t.Fatalf("create %s: %s", name, got.Body)
		}
		retry, err := driver.Client.CommitAgentSetupWithResponse(ctx, payload)
		if err != nil || retry.JSON201 == nil || *retry.JSON201.Revision != *got.JSON201.Revision {
			t.Fatalf("retry %s: %v", name, err)
		}
		saved, err := driver.Client.PreviewAgentPromptWithResponse(ctx, c.AgentPromptPreviewRequest{
			Mode: "configure", Name: &name, Revision: got.JSON201.Revision, Draft: c.AgentPromptPatch{},
		})
		if err != nil || saved.JSON200 == nil || saved.JSON200.CompiledPrompt != preview.JSON200.CompiledPrompt {
			t.Fatalf("create/configure prompt drift for %s: %v", name, err)
		}
		return *got.JSON201
	}
	first := open("ward-reader", "# Read carefully\n", "00000000-0000-0000-0000-000000000001", nil)
	// The ward's SYSTEM_INSTRUCTIONS.md is its DEFAULT agent's compiled definition (the
	// user's rule, 2026-12-22): the first agent — the ward's default — with its goal, marked
	// as a compile. Until then it was a placeholder nothing ever replaced.
	shared := filepath.Join(d.VaultRoot(), location.Name, ".zbot", "SYSTEM_INSTRUCTIONS.md")
	rules, err := os.ReadFile(shared)
	if err != nil || !strings.Contains(string(rules), "> Compiled from the agent definition ward-reader") || !strings.Contains(string(rules), *first.OperatingInstructions.Goal) {
		t.Fatalf("shared instructions: %q, %v", rules, err)
	}
	off := false
	second := open("ward-editor", "# Edit carefully\n", "00000000-0000-0000-0000-000000000002", &off)
	rulesAfter, err := os.ReadFile(shared)
	// The second agent is isolated: the shared file is exactly as it was (the default
	// agent's), and the second agent's instructions never enter it. A compiled file is
	// never appended to a prompt either (the vault's ReadRunInstructions; its unit test),
	// so neither agent is told to follow the other's instructions.
	// (The two agents share a goal in this fixture; what is theirs alone is the soul.)
	if err != nil || string(rulesAfter) != string(rules) || strings.Contains(string(rulesAfter), *second.Soul) ||
		!*first.GenerativeUi || *second.GenerativeUi || !*first.WardDefault || *second.WardDefault {
		t.Fatalf("isolated setup: rules=%q, %v, first=%+v, second=%+v", rulesAfter, err, first, second)
	}

	instructions := c.AgentOperatingInstructions{
		Identity: ptrString("Act as a librarian."), Procedure: ptrString("Date each entry."), Guardrails: ptrString(""),
		ToolsAndMemory: ptrString("Look in MEMORY.md for naming preferences."),
	}
	role := c.AgentTypeWard
	updated, err := driver.Client.UpdateAgentWithResponse(ctx, c.AgentName(first.Name), c.AgentUpdate{
		Revision: first.Revision, Ward: &location.Name, Type: &role, PromptPatch: &c.AgentPromptPatch{OperatingInstructions: &instructions},
	})
	if err != nil || updated.JSON200 == nil {
		t.Fatalf("update instruction sections: %v", err)
	}
	reloaded, err := driver.Client.GetAgentWithResponse(ctx, c.AgentName(first.Name))
	if err != nil || reloaded.JSON200 == nil {
		t.Fatalf("read instruction sections: %v", err)
	}
	stale, err := driver.Client.PreviewAgentPromptWithResponse(ctx, c.AgentPromptPreviewRequest{
		Mode: "configure", Name: &first.Name, Revision: first.Revision, Draft: c.AgentPromptPatch{},
	})
	if err != nil || stale.StatusCode() != 409 {
		t.Fatalf("stale preview: %v", err)
	}
	duplicate, err := driver.Client.UpdateAgentWithResponse(ctx, c.AgentName(first.Name), c.AgentUpdate{
		Soul: ptrString("Old"), OperatingInstructions: &c.AgentOperatingInstructions{Soul: ptrString("New")},
	})
	if err != nil || duplicate.StatusCode() != 400 {
		t.Fatalf("ambiguous Soul input: %v", err)
	}
	got := reloaded.JSON200.OperatingInstructions
	if got == nil || got.Identity == nil || got.Procedure == nil || got.ToolsAndMemory == nil ||
		*got.Identity != *instructions.Identity || *got.Procedure != *instructions.Procedure || *got.ToolsAndMemory != *instructions.ToolsAndMemory ||
		got.Goal == nil || *got.Goal != *first.OperatingInstructions.Goal ||
		got.Workflow == nil || *got.Workflow != *first.OperatingInstructions.Workflow || got.Guardrails != nil || reloaded.JSON200.Soul == nil || *reloaded.JSON200.Soul != *first.Soul {
		t.Fatalf("unexpected reopened agent: %+v", reloaded.JSON200)
	}
}
