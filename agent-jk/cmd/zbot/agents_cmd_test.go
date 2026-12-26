package main

import (
	"bytes"
	"strings"
	"testing"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

func TestAgentsCRUDAndSendCommands(t *testing.T) {
	ward := "markets"
	folder := "/tmp/repo"
	steps := 48
	desc := "Writes clean Go"
	f := &fakeAPI{
		agents: &c.AgentList{
			Agents: []c.Agent{
				{Name: "coder", Folder: &folder, MaxSteps: &steps, Description: &desc},
				{Name: "researcher", Ward: &ward},
			},
		},
		frames: []sse.Frame{
			{Event: "chat_delta", Data: `{"kind":"content","text":"done via $coder"}`},
			{Event: "chat_exchange", Data: `{"messages":[{"role":"assistant","content":"done via $coder"}],"end_cursor":2}`},
		},
	}

	run := func(args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		cmd := rootCmd(func() API { return f })
		cmd.SetOut(&buf)
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return buf.String()
	}

	got := run("agents", "list")
	if !strings.Contains(got, "$coder") || !strings.Contains(got, "folder:/tmp/repo") || !strings.Contains(got, "ward:markets") {
		t.Fatalf("unexpected agents list output:\n%s", got)
	}

	out := run("agents", "create", "builder", "--folder", "/tmp/work", "--description", "Builds code", "--prompt", "Build cleanly.", "--no-tools", "--max-steps", "20")
	if !strings.Contains(out, "agent $builder") || !strings.Contains(out, "Build cleanly.") {
		t.Fatalf("agents create output:\n%s", out)
	}
	if f.createdAgent == nil || f.createdAgent.Tools == nil || len(*f.createdAgent.Tools) != 0 {
		t.Fatalf("--no-tools must send explicit empty slice, got %+v", f.createdAgent)
	}

	show := run("agents", "show", "builder")
	if !strings.Contains(show, "folder:/tmp/work") || !strings.Contains(show, "Build cleanly.") {
		t.Fatalf("agents show output:\n%s", show)
	}

	// Update only --description: must preserve untouched folder and prompt from GET.
	up := run("agents", "update", "builder", "--description", "Builds Go cleanly")
	if !strings.Contains(up, "Builds Go cleanly") || !strings.Contains(up, "folder:/tmp/work") || !strings.Contains(up, "Build cleanly.") {
		t.Fatalf("agents update should preserve untouched fields:\n%s", up)
	}

	del := run("agents", "delete", "builder")
	if !strings.Contains(del, "deleted agent $builder") || f.deletedAgent != "builder" {
		t.Fatalf("agents delete output: %q deleted=%q", del, f.deletedAgent)
	}

	sendOut := run("send", "--model", "p/m", "$coder", "fix", "tests")
	if !strings.Contains(sendOut, "done via $coder") {
		t.Fatalf("unexpected send output:\n%s", sendOut)
	}
}
