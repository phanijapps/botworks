package server

import (
	"database/sql"
	"testing"

	"zbot/daemon/chat"
	"zbot/engine/einohand/lib/store"
)

// The transcript row carries the thinking and, when the provider reported
// the split, how many of its completion tokens were thinking.
func TestChatViewKeepsReasoningAndItsTokens(t *testing.T) {
	view := chatView(store.Message{ID: "msg-1", Seq: 2, Role: "assistant", Content: "a", Reasoning: "THINK",
		CompletionTokens: sql.NullInt64{Int64: 3438, Valid: true}, ReasoningTokens: sql.NullInt64{Int64: 3360, Valid: true}})
	if view.Reasoning == nil || *view.Reasoning != "THINK" || view.ReasoningTokens == nil || *view.ReasoningTokens != 3360 {
		t.Fatalf("reasoning and its tokens on the wire: %+v", view)
	}
	// A provider that does not report the split: the field is absent, never a zero that reads as "no thinking".
	view = chatView(store.Message{ID: "msg-2", Seq: 3, Role: "assistant", Content: "b"})
	if view.ReasoningTokens != nil || view.Reasoning != nil {
		t.Fatalf("absent when unknown: %+v", view)
	}
}

func TestChatViewIncomplete(t *testing.T) {
	err := chatErrorView(chat.ErrIncomplete)
	if err.Code != "chat_incomplete" || err.Reason != "incomplete" {
		t.Fatal(err)
	}
}

// The transcript row carries the input the provider served from its prompt
// cache when a round reported it — zero included — and leaves the field
// absent when none did (S0).
func TestChatViewKeepsCachedTokens(t *testing.T) {
	view := chatView(store.Message{ID: "msg-1", Seq: 2, Role: "assistant", Content: "a",
		PromptTokens: sql.NullInt64{Int64: 1200, Valid: true}, CachedTokens: sql.NullInt64{Int64: 800, Valid: true}})
	if view.CachedTokens == nil || *view.CachedTokens != 800 {
		t.Fatalf("the cached count on the wire: %+v", view)
	}
	view = chatView(store.Message{ID: "msg-2", Seq: 3, Role: "assistant", Content: "b", CachedTokens: sql.NullInt64{Int64: 0, Valid: true}})
	if view.CachedTokens == nil || *view.CachedTokens != 0 {
		t.Fatalf("a reported zero is on the wire as zero: %+v", view)
	}
	view = chatView(store.Message{ID: "msg-3", Seq: 4, Role: "assistant", Content: "c"})
	if view.CachedTokens != nil {
		t.Fatalf("absent when no round reported: %+v", view)
	}
}

// TestChatViewCarriesTurnSkills (U1): what a person's row remembers — the
// pick, or the offer and its tier — is on the view the Log reads; a row that
// remembers nothing, or remembers something unreadable, carries no skills.
func TestChatViewCarriesTurnSkills(t *testing.T) {
	picked := chatView(store.Message{ID: "u1", Role: "user", Content: "a", Skills: `{"picked":"alpha"}`})
	if picked.Skills == nil || picked.Skills.Picked == nil || *picked.Skills.Picked != "alpha" || picked.Skills.Offered != nil {
		t.Fatalf("the pick is on the view:\n%+v", picked.Skills)
	}
	offered := chatView(store.Message{ID: "u2", Role: "user", Content: "b", Skills: `{"offered":["beta","gamma"],"tier":1}`})
	if offered.Skills == nil || len(*offered.Skills.Offered) != 2 || *offered.Skills.Offered != nil && (*offered.Skills.Offered)[1] != "gamma" || offered.Skills.Tier == nil || *offered.Skills.Tier != 1 {
		t.Fatalf("the offer and its tier are on the view:\n%+v", offered.Skills)
	}
	for _, raw := range []string{"", "{}", "{not json"} {
		if v := chatView(store.Message{ID: "u", Role: "user", Content: "c", Skills: raw}); v.Skills != nil {
			t.Fatalf("a row that remembers nothing (%q) carries no skills:\n%+v", raw, v.Skills)
		}
	}
}
