package einohand

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
)

// Within a live run the model keeps its train of thought: the request the
// engine's chat model builds carries each earlier assistant reply's
// reasoning_content — with its tool calls and without. This is the vendors'
// preserved / interleaved thinking (Z.ai's `clear_thinking` keeps it on the
// Coding Plan; DeepSeek's thinking mode requires it between two user
// messages), and it rests on a dependency: an eino-ext upgrade that stopped
// serialising the field would take it away silently.
func TestLiveLoopSendsReasoningBack(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"x","object":"chat.completion","created":1,"model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`)
	}))
	defer srv.Close()
	m, err := einoopenai.NewChatModel(context.Background(), &einoopenai.ChatModelConfig{BaseURL: srv.URL, APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	// The live conversation after two replies: one that called a tool, one that
	// only spoke — the shapes the driver appends (surfaceHistoryMessage keeps
	// ReasoningContent on both).
	_, err = m.Generate(context.Background(), []*schema.Message{
		schema.UserMessage("q"),
		{Role: schema.Assistant, Content: "", ReasoningContent: "THINK_WITH_TOOL_CALL", ToolCalls: []schema.ToolCall{{ID: "c1", Type: "function", Function: schema.FunctionCall{Name: "bash", Arguments: "{}"}}}},
		{Role: schema.Tool, Content: "out", ToolCallID: "c1", ToolName: "bash"},
		{Role: schema.Assistant, Content: "visible", ReasoningContent: "THINK_PLAIN"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var req struct {
		Messages []struct {
			Role             string `json:"role"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		t.Fatalf("the request body is JSON: %v", err)
	}
	var withTool, plain string
	for _, msg := range req.Messages {
		if msg.Role != "assistant" && msg.ReasoningContent != "" {
			t.Fatalf("a %s row carries no reasoning: %q", msg.Role, msg.ReasoningContent)
		}
		switch msg.ReasoningContent {
		case "THINK_WITH_TOOL_CALL":
			withTool = msg.ReasoningContent
		case "THINK_PLAIN":
			plain = msg.ReasoningContent
		}
	}
	if withTool == "" || plain == "" {
		t.Fatalf("both replies' reasoning went back on the wire (tool-call reply %q, plain reply %q); body: %s", withTool, plain, strings.ReplaceAll(string(body), "\n", " ")[:min(600, len(body))])
	}
}

// The one place OUR code copies a reply is the redaction of a result-card
// script: the copy the live conversation keeps must still carry the reasoning.
func TestSurfaceHistoryKeepsReasoning(t *testing.T) {
	script := `karta ui publish --json '{"blocks":[{"component":"Summary","title":"Fixture","text":"Accepted result"}]}'`
	resp := &schema.Message{Role: schema.Assistant, Content: "a card", ReasoningContent: "THINK_BEFORE_THE_CARD",
		ToolCalls: []schema.ToolCall{{ID: "first", Function: schema.FunctionCall{Name: ToolName, Arguments: toolArgs(script)}}}}
	history := surfaceHistoryMessage(resp)
	if history == resp {
		t.Fatal("the fixture must take the redacting copy's path")
	}
	if history.ReasoningContent != "THINK_BEFORE_THE_CARD" || resp.ReasoningContent != "THINK_BEFORE_THE_CARD" {
		t.Fatalf("the copy keeps the reasoning: copy %q, original %q", history.ReasoningContent, resp.ReasoningContent)
	}
}
