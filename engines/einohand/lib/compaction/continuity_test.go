package compaction

import (
	"strings"
	"testing"
)

func TestFocusedOmissionCannotAnchorEvidence(t *testing.T) {
	body := strings.Repeat("a", 12000)
	preview := EvidenceExcerpt("shell", body, "")
	read := Message{Role: RoleTool, Bytes: len(body), Excerpt: preview, ExcerptBytes: len(preview), Evidence: RepeatableEvidence("shell", body, "")}
	omitted := read
	omitted.SourceSeq = 22
	msgs := []Message{read, omitted, {Role: "assistant"}}
	// The most recent result is protected from omission, so put a later
	// independent result behind it to make the middle result eligible.
	msgs = append(msgs, Message{Role: RoleTool, Bytes: 10})
	plan := Clearing{WorkingTokens: 1000, Keep: 1}.Plan(128000, msgs)
	if plan.Focused != 1 || plan.Excerpts[0] != preview || !strings.HasPrefix(plan.Excerpts[1], focusedPrefix) {
		t.Fatal("a reference points at an omitted result", plan)
	}
}

func TestContinuityRepeatedEvidence(t *testing.T) {
	body := strings.Repeat("a", 12000)
	other := body[:5000] + "b" + body[5001:]
	describe := func(content, ref string) Message {
		excerpt := EvidenceExcerpt("shell", content, ref)
		return Message{Role: RoleTool, Bytes: len(content), Excerpt: excerpt, ExcerptBytes: len(excerpt), Evidence: RepeatableEvidence("shell", content, ref)}
	}
	msgs := []Message{describe(body, ""), describe(other, ""), describe(body, "/verified"), describe(body, ""), {Role: "assistant"}, describe(body, "")}
	c := Clearing{WorkingTokens: 16384}
	plan := c.Plan(128000, msgs)
	if !strings.Contains(plan.Excerpts[0], "tool result 5") || plan.Excerpts[1] != msgs[1].Excerpt || plan.Excerpts[2] != msgs[2].Excerpt || plan.Excerpts[4] != "" || plan.Excerpts[5] != "" {
		t.Fatal("independent evidence or newest result lost")
	}
	if got := c.Plan(0, msgs); len(got.Clear) != 0 {
		t.Fatal("unknown limit changed context")
	}
}
