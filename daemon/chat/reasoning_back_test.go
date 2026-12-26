package chat

import (
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
)

// A stored reply's reasoning goes back in the request's history for a model
// whose maker takes it, and for no other.
func TestHistorySendsReasoningBackOnlyWhereExpected(t *testing.T) {
	hw := store.HistoryWindow{Rows: []store.Message{
		{Role: "user", Content: "q"},
		{Role: "assistant", Content: "a", Reasoning: "THINK"},
	}}
	zai := providers.Provider{Name: "zai", Type: "openai-compatible", BaseURL: "https://api.z.ai/api/paas/v4"}
	generic := providers.Provider{Name: "local", Type: "openai-compatible", BaseURL: "http://127.0.0.1:8080/v1"}
	if got := windowToChatMessages(hw, zai, "glm-5.3")[1].Reasoning; got != "THINK" {
		t.Fatalf("zai/glm-5.3 takes it back: %q", got)
	}
	if got := windowToChatMessages(hw, generic, "llama-3.1")[1].Reasoning; got != "" {
		t.Fatalf("a generic server does not: %q", got)
	}
}
