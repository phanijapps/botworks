package store

import (
	"fmt"
	"testing"
)

func reportRead(name string, seq int64) []Message {
	return []Message{
		{Role: "user", Content: "Read the " + name + " report."},
		{Role: "assistant", ToolCalls: fmt.Sprintf(`[{"id":"%s","type":"function","function":{"name":"bash","arguments":"{\"command\":\"cat reports/%s.md\"}"}}]`, name, name)},
		{Role: "tool", ToolCallID: name, ToolName: "shell", Seq: seq, Content: "report from " + name},
		{Role: "assistant", Content: "Read the report."},
	}
}

func TestFocusedReads(t *testing.T) {
	const goal = "When is the Harbor launch?"
	rows := append(reportRead("harbor", 3), reportRead("orchard", 7)...)
	selection := FocusedReads(goal, rows)
	if len(selection) != 2 || selection["harbor"] != 0 || selection["orchard"] != 7 {
		t.Fatal("incorrect source selection", selection)
	}
	for _, q := range []string{
		"What is the difference between Harbor and Orchard?",
		"How do Harbor and Orchard compare?",
		"How does Harbor differ from the second report?",
		"How far ahead is Harbor?",
		"When is Harbor expected to beat the other report?",
		"What is the time difference for Harbor?",
		"Which report was earlier?",
		"What happened to Harbor? What about Orchard?",
		"Tell me about Harbor.",
		"What did we decide?",
		"What is mentioned in the other Harbor report?",
	} {
		if got := FocusedReads(q, rows); len(got) != 0 {
			t.Errorf("ambiguous scope %q: %v", q, got)
		}
	}
	for _, tc := range []struct {
		name   string
		change func([]Message)
	}{
		{"attachment", func(r []Message) { r[4].Attachments = []Attachment{{Name: "saved"}} }},
		{"skill", func(r []Message) { r[4].Skills = "picked" }},
		{"steering", func(r []Message) { r[4].SubmissionID = "steer" }},
		{"replay", func(r []Message) { r[5].ResponseReplay = "opaque" }},
		{"reasoning", func(r []Message) { r[7].Reasoning = "private" }},
		{"unread", func(r []Message) { r[7].Role = "user" }},
		{"partial", func(r []Message) { r[5].ToolCalls = "{" }},
		{"different execution", func(r []Message) { r[6].ExecutionID = "child" }},
		{"different realm", func(r []Message) { r[6].SessionID = "other" }},
		{"protected tool", func(r []Message) { r[6].ToolName = "skill_load" }},
		{"unresolved", func(r []Message) { r[4].Content = "Read the Orchard report and correct the date." }},
		{"multiple commands", func(r []Message) {
			r[5].ToolCalls = `[{"id":"orchard","type":"function","function":{"name":"bash","arguments":"{\"command\":\"cat orchard.md && date\"}"}}]`
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := append([]Message(nil), rows...)
			tc.change(input)
			if got := FocusedReads(goal, input); len(got) != 0 {
				t.Fatal("unsafe reduction", got)
			}
		})
	}
	withDependency := append([]Message(nil), rows...)
	withDependency[7].Content = "This is Harbor's launch dependency."
	if got := FocusedReads(goal, withDependency); len(got) != 2 || got["orchard"] != 0 {
		t.Fatal("lost dependency from assistant answer", got)
	}
	withCorrection := append(rows, Message{Role: "user", Content: "Correction: use the Orchard dates."})
	if got := FocusedReads(goal, withCorrection); len(got) != 2 || got["orchard"] != 0 {
		t.Fatal("lost later reference", got)
	}
	rows[6].Content = "Orchard also commits to Harbor's schedule."
	if got := FocusedReads(goal, rows); len(got) != 2 || got["orchard"] != 0 {
		t.Fatal("missed cross-reference", got)
	}
}
