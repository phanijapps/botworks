package eino

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/compaction"
	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

func TestReclaimDoesNotSummarizeSelectedHandoff(t *testing.T) {
	t.Parallel()
	summarizer := &faithfulCappedSummarizer{}
	policy := &historyPolicy{fullHandoffs: map[string]store.HandoffManifestReference{"selected": {}}}
	var notice string
	m := &reclaimMW{in: runInput{historyPolicy: policy}, comp: &compaction.Service{Summarizer: summarizer}, target: 100, limit: 200, emit: func(_ domain.TimelineEventKind, text string) { notice = text }}
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{schema.UserMessage(strings.Repeat("important exact evidence ", 100))}}
	_, got, err := m.reclaim(t.Context(), state, nil)
	if err != nil || got != state || summarizer.calls != 0 || !strings.Contains(notice, "retain complete delegated evidence") {
		t.Fatalf("selected evidence reached compaction: calls=%d notice=%q err=%v", summarizer.calls, notice, err)
	}
}

func TestReclaimDoesNotSummarizePendingDelegation(t *testing.T) {
	t.Parallel()
	summarizer := &faithfulCappedSummarizer{}
	var notice string
	m := &reclaimMW{comp: &compaction.Service{Summarizer: summarizer}, target: 100, limit: 200, emit: func(_ domain.TimelineEventKind, text string) { notice = text }}
	tool := &schema.Message{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: strings.Repeat("compact receipt ", 100)}
	state := &adk.ChatModelAgentState{Messages: []*schema.Message{schema.UserMessage("goal"), tool}}
	_, got, err := m.reclaim(t.Context(), state, nil)
	if err != nil || got != state || summarizer.calls != 0 || !strings.Contains(notice, "retain complete delegated evidence") {
		t.Fatalf("pending handoff reached compaction: calls=%d notice=%q err=%v", summarizer.calls, notice, err)
	}
}

func TestProjectionRejectsWrongOrAmbiguousToolIdentity(t *testing.T) {
	t.Parallel()
	ref := store.HandoffManifestReference{Delegation: store.ExactDelegationReference{MessageID: "result", ParentID: "root", CallID: "call", ToolName: "delegate_researcher"}}
	policy := &historyPolicy{fullHandoffs: map[string]store.HandoffManifestReference{"result": ref}}
	tel := &executionTelemetry{in: runInput{execID: "root", historyPolicy: policy}}
	for _, messages := range [][]*schema.Message{
		{{Role: schema.Tool, ToolCallID: "call", ToolName: "delegate_other"}},
		{{Role: schema.Tool, ToolCallID: "call", ToolName: "delegate_researcher"}, {Role: schema.Tool, ToolCallID: "call", ToolName: "delegate_researcher"}},
	} {
		if _, err := tel.projectSelectedHandoffs(t.Context(), messages); err == nil {
			t.Fatal("accepted a wrong or ambiguous tool occurrence")
		}
	}
}

func TestHandoffRoundRejectsDuplicateResultIdentity(t *testing.T) {
	t.Parallel()
	a := newADKDelegating(t, noUsageGenerator{}, agentSnap)
	const sid = "duplicate-handoff-identity"
	root, err := a.st.EnsureSession(sid, "research")
	if err != nil {
		t.Fatal(err)
	}
	in := runInput{sessionID: sid, execID: root, historyPolicy: &historyPolicy{}}
	ids := newMessageIDs()
	ids.recordResult("call", "no-exact-record")
	tel := &executionTelemetry{a: a, in: in, st: &runState{ids: ids}}
	err = tel.finalizeReadyHandoffs(t.Context(), []*schema.Message{
		{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "legacy", Content: "old receipt"},
		{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"},
		{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "call", Content: "receipt"},
	})
	if err == nil || !strings.Contains(err.Error(), "identity is missing or ambiguous") {
		t.Fatalf("unidentified handoff was not rejected: %v", err)
	}
}

func TestReplayResultIdentitySurvivesReusedCallID(t *testing.T) {
	t.Parallel()
	rows := []store.Message{
		{ID: "first", Seq: 1, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "same", Content: "first"},
		{ID: "second", Seq: 2, Role: "tool", ToolName: "delegate_researcher", ToolCallID: "same", Content: "second"},
	}
	msgs := rowsToMessages(rows)
	ids := newMessageIDs()
	ids.recordResult("same", "later-live-result")
	start := int64(3)
	ids.bindReplay(rows, msgs, &start)
	if ids.resolve(msgs[0]) != "first" || ids.resolve(msgs[1]) != "second" || !ids.isReplay(msgs[0]) || !ids.isReplay(msgs[1]) {
		t.Fatal("replayed occurrences lost their distinct row IDs")
	}
	current := &schema.Message{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "same"}
	if ids.resolve(current) != "later-live-result" || ids.isReplay(current) {
		t.Fatal("live call identity was replaced by replay identity")
	}
	ref := store.ExactDelegationReference{MessageID: "second", CallID: "same", ToolName: "delegate_researcher"}
	index, err := findHandoffMessage(msgs, ref, ids)
	if err != nil || index != 1 {
		t.Fatalf("selected the wrong replayed occurrence: index=%d err=%v", index, err)
	}
	if _, err = findHandoffMessage(append(msgs, &schema.Message{Role: schema.Tool, ToolName: "delegate_researcher", ToolCallID: "same"}), ref, ids); err == nil {
		t.Fatal("unbound duplicate must stay ambiguous")
	}
	if _, err = findHandoffMessage([]*schema.Message{current}, ref, ids); err == nil {
		t.Fatal("unbound reused call must not stand in for an absent replay occurrence")
	}
}

func TestOnlyFixedFailuresAreExemptFromEvidenceHookReview(t *testing.T) {
	t.Parallel()
	for _, view := range []store.HandoffEvidenceView{
		{Kind: "control", Text: store.ControlRefusal, Failed: true},
		{Kind: "ward_read", Text: store.WardReadFailure, Failed: true},
		{Kind: "ward_read", Text: store.WardReadDenied, Failed: true},
	} {
		if handoffHasSourceEvidence([]store.HandoffEvidenceView{view}) {
			t.Fatalf("fixed refusal treated as source: %+v", view)
		}
	}
	for _, view := range []store.HandoffEvidenceView{
		{Kind: "control", Text: "arbitrary error", Failed: true},
		{Kind: "other", Text: store.ControlRefusal, Failed: true},
		{Kind: "control", Text: store.ControlRefusal, Failed: false},
	} {
		if !handoffHasSourceEvidence([]store.HandoffEvidenceView{view}) {
			t.Fatalf("unproven view exempted: %+v", view)
		}
	}
}
