package compaction

import (
	"reflect"
	"testing"
)

// The clearing policy (39): one context policy for both planes — when the
// estimate reaches Threshold of the model's input limit, the OLDEST tool
// results are cleared (their bodies replaced by a stub) until it is under
// Target; the newest Keep stay; the persona, the person's words and the
// model's own are never touched. Tests first — failed on alpha-hand
// 36d467c with the symbols undefined.

func roles(msgs []Message) []string {
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.Role
	}
	return out
}

func TestClearingPlan(t *testing.T) {
	c := Clearing{Threshold: 0.5, Target: 0.3, Keep: 2}
	kb := 3000 // bytes ≈ 1000 tokens
	// system, user, then six tool results of ~1000 tokens each
	var msgs []Message
	msgs = append(msgs, Message{Role: "system", Bytes: kb}, Message{Role: "user", Bytes: kb})
	for i := 0; i < 6; i++ {
		msgs = append(msgs, Message{Role: "assistant", Bytes: 300}, Message{Role: "tool", Bytes: kb})
	}
	// under the threshold: nothing
	if p := c.Plan(100000, msgs); len(p.Clear) != 0 || p.Before != p.After {
		t.Fatalf("under the threshold: %+v", p)
	}
	// limit 12000 tokens: the estimate (≈ 8.2k) is over the 6k threshold →
	// the oldest tool results clear until under 3.6k, keeping the newest two
	p := c.Plan(12000, msgs)
	// 8.2k → clear tool #1 → 7.2k → #2 → 6.2k → #3 → 5.2k → #4 → 4.2k (> 3.6k) but only Keep=2 left → stop
	if !reflect.DeepEqual(p.Clear, []int{3, 5, 7, 9}) {
		t.Fatalf("clear = %v (roles %v)", p.Clear, roles(msgs))
	}
	if p.After < 0 || p.After >= p.Before {
		t.Fatalf("before=%d after=%d", p.Before, p.After)
	}
	// the estimate after counts each stub's bytes (a stub is not free) and never double-counts the headroom
	if want := EstimateTokens(25800 - 4*(kb-len(Stub(kb)))); p.After != want {
		t.Fatalf("after=%d want=%d", p.After, want)
	}
	// no limit (unknown): nothing is cleared — the guard refuses nothing either
	if p := c.Plan(0, msgs); len(p.Clear) != 0 {
		t.Fatalf("no limit, cleared %v", p.Clear)
	}
	// junk alone is never enough when the whole is under the threshold
	small := []Message{{Role: "system", Bytes: kb}, {Role: "tool", Bytes: kb}}
	if p := c.Plan(60000, small); len(p.Clear) != 0 {
		t.Fatalf("cleared under the threshold: %v", p.Clear)
	}
	// unread results stay: tool results after the model's last message are
	// never cleared — the model has not seen them yet
	// (two read results before the model's last message, five unread after it)
	tail := []Message{{Role: "user", Bytes: kb * 20}, {Role: "tool", Bytes: kb * 20}, {Role: "tool", Bytes: kb * 20}, {Role: "assistant", Bytes: 300}}
	for i := 0; i < 5; i++ {
		tail = append(tail, Message{Role: "tool", Bytes: kb * 20})
	}
	if p := c.Plan(10000, tail); !reflect.DeepEqual(p.Clear, []int{1, 2}) || p.After < 0 || p.After >= p.Before {
		t.Fatalf("unread results: %+v", p)
	}
	// a stub is never cleared again, and a row that would not shrink is left
	stubs := []Message{{Role: "user", Bytes: kb * 20}, {Role: "assistant", Bytes: 300}, {Role: "tool", Bytes: 154, Cleared: true}, {Role: "tool", Bytes: 100}, {Role: "tool", Bytes: kb}, {Role: "tool", Bytes: kb}, {Role: "tool", Bytes: kb}, {Role: "tool", Bytes: kb}, {Role: "assistant", Bytes: 300}}
	// (the 100-byte row at 3 would not shrink: left as it is)
	if p := (Clearing{Keep: 2}).Plan(10000, stubs); !reflect.DeepEqual(p.Clear, []int{4, 5}) || p.After < 0 || p.After >= p.Before {
		t.Fatalf("stubs and short rows: %+v", p)
	}
	// a row's size once cleared is measured like its size: a short result whose
	// stub (with its framing) would be bigger is left; a long one counts the stub's size, not the bare text's
	framed := []Message{{Role: "user", Bytes: kb * 20}, {Role: "assistant", Bytes: 300}, {Role: "tool", Bytes: kb * 5, StubBytes: 240}, {Role: "tool", Bytes: 180, StubBytes: 233}, {Role: "tool", Bytes: kb * 5}, {Role: "tool", Bytes: kb * 5}, {Role: "tool", Bytes: kb * 5}, {Role: "tool", Bytes: kb * 5}, {Role: "assistant", Bytes: 300}}
	if p := (Clearing{Keep: 4}).Plan(10000, framed); !reflect.DeepEqual(p.Clear, []int{2}) || p.After != EstimateTokens(20*kb+600+5*kb*5+180-5*kb+240) {
		t.Fatalf("framed stubs: %+v want after %d", p, EstimateTokens(20*kb+600+5*kb*5+180-5*kb+240))
	}
	// a limit no request could ever fit clears nothing (the guard's own case)
	if p := c.Plan(1, stubs); len(p.Clear) != 0 {
		t.Fatalf("a fail-closed limit cleared: %v", p.Clear)
	}
	// only tool results are candidates: a context of assistant words over the threshold clears nothing
	words := []Message{{Role: "user", Bytes: kb * 20}}
	if p := c.Plan(10000, words); len(p.Clear) != 0 || p.Before <= 0 {
		t.Fatalf("words: %+v", p)
	}
}
