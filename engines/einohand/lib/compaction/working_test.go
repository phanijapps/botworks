package compaction

import (
	"strings"
	"testing"
)

func TestFocusedReadLimits(t *testing.T) {
	body := strings.Repeat("evidence ", 1300)
	read := Message{Role: RoleTool, Bytes: len(body), Excerpt: EvidenceExcerpt("shell", body, ""), Evidence: RepeatableEvidence("shell", body, ""), SourceSeq: 3}
	read.ExcerptBytes = len(read.Excerpt)
	c := Clearing{WorkingTokens: 16384}
	short := []Message{read, {Role: "assistant", Bytes: 10}}
	short[0].SourceSeq = 0
	short[0].RequiredSource = true
	if plan := c.Plan(128000, short); plan.Focused != 0 || plan.Replacement(0, read.Bytes) != read.Excerpt {
		t.Fatal("changed ordinary preview", plan)
	}
	msgs := []Message{read, read, read, read, read, read, {Role: "assistant", Bytes: 10}}
	if plan := c.Plan(0, msgs); len(plan.Clear) != 0 {
		t.Fatal("changed unknown limit")
	}
	plan := c.Plan(128000, msgs)
	if plan.Focused != 2 || !strings.Contains(plan.Replacement(0, read.Bytes), "transcript row 3") || plan.After >= plan.Before {
		t.Fatal(plan)
	}
	msgs[0].RequiredSource = true
	msgs[1].Evidence = EvidenceKey{}
	if plan := c.Plan(128000, msgs); plan.Focused != 0 || plan.Excerpts[0] != "" {
		t.Fatal("changed protected source", plan)
	}
}

func TestWorkingTargets(t *testing.T) {
	for _, target := range []int{16384, 32768, 65536} {
		c := Clearing{WorkingTokens: target}
		msgs := []Message{{Role: "system", Bytes: 1000}, {Role: "user", Bytes: 1000}, {Role: RoleTool, Bytes: 3000, Protected: true}, {Role: RoleTool, Bytes: 3000}, {Role: "assistant", Bytes: 1000}}
		for range 4 {
			msgs = append(msgs, Message{Role: RoleTool, Bytes: 3000})
		}
		defs := Message{Role: RoleDef, Bytes: 3*(target-requestHeadroom) - 21000}
		msgs = append(msgs, defs)
		if got := c.Plan(200000, msgs); got.Before != target || len(got.Clear) != 0 {
			t.Fatal(got)
		}
		msgs[len(msgs)-1].Bytes++
		got := c.Plan(200000, msgs)
		if got.Before != target+1 || len(got.Clear) != 1 || got.Clear[0] != 3 || got.After >= got.Before {
			t.Fatal(got)
		}
		if len(c.Plan(0, msgs).Clear) != 0 {
			t.Fatal("invented input window")
		}
		if err := CheckRequest("model", target, 3*(target-requestHeadroom)); err != nil {
			t.Fatal(err)
		}
		if err := CheckRequest("model", target, 3*(target-requestHeadroom)+1); err == nil {
			t.Fatal("oversize accepted")
		}
	}
}

func TestWorkingPolicySelection(t *testing.T) {
	for _, policy := range []ContextPolicy{InputGuard{}, NoopPolicy{}, One{Clearing: Clearing{WorkingTokens: 65536}}} {
		if got := WithWorkingTarget(policy, ChatWorkingTokens); got != policy {
			t.Fatalf("overrode %T", policy)
		}
	}
	if got := WithWorkingTarget(One{}, AgentWorkingTokens).(One); got.WorkingTokens != 32768 {
		t.Fatal(got)
	}
}
