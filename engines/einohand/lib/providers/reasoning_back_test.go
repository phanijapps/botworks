package providers

import (
	"encoding/json"
	"strings"
	"testing"
)

// Freehand's list, borrowed: by the model's name first (a GLM or a DeepSeek
// behind any gateway keeps its maker's expectation), then by the endpoint.
func TestSendsReasoningBack(t *testing.T) {
	prov := func(base string) Provider { return Provider{Type: "openai-compatible", BaseURL: base} }
	for _, c := range []struct {
		base, model string
		want        bool
	}{
		{"https://api.z.ai/api/paas/v4", "glm-5.3", true},
		{"https://open.bigmodel.cn/api/paas/v4", "glm-5.3", true},
		{"https://ollama.com/v1", "glm-5.3-flash:cloud", true}, // by name: the host is not on the list
		{"http://127.0.0.1:11434/v1", "deepseek-v4.1-flash:cloud", true},
		{"https://api.deepseek.com/v1", "deepseek-reasoner", true},
		{"https://openrouter.ai/api/v1", "z-ai/glm-5.4", true},
		{"https://api.moonshot.cn/v1", "kimi-k2.7", true},
		{"https://api.openai.com/v1", "gpt-5.2", false},
		{"http://127.0.0.1:8080/v1", "llama-3.1-8b-instruct", false}, // a generic server may reject the field
		{"", "", false},
	} {
		if got := SendsReasoningBack(prov(c.base), c.model); got != c.want {
			t.Errorf("SendsReasoningBack(%q, %q) = %v, want %v", c.base, c.model, got, c.want)
		}
	}
}

// The wire field: present when there is thinking to send, absent when there is
// none — a server that rejects unknown fields never sees an empty one.
func TestChatMessageCarriesReasoningOnlyWhenPresent(t *testing.T) {
	b, _ := json.Marshal(ChatMessage{Role: "assistant", Content: "a", Reasoning: "THINK"})
	if !strings.Contains(string(b), `"reasoning_content":"THINK"`) {
		t.Fatalf("a reply's reasoning is on the wire: %s", b)
	}
	b, _ = json.Marshal(ChatMessage{Role: "assistant", Content: "a"})
	if strings.Contains(string(b), "reasoning_content") {
		t.Fatalf("no reasoning, no field: %s", b)
	}
}
