package eino

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/schema"
)

func TestOutputLimitReachesOpenAICompatibleProvider(t *testing.T) {
	var request struct {
		MaxTokens int `json:"max_tokens"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"test","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":"done"},"finish_reason":"stop"}]}`))
	}))
	t.Cleanup(server.Close)
	model, err := einoopenai.NewChatModel(context.Background(), &einoopenai.ChatModelConfig{BaseURL: server.URL, Model: "fake"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = model.Generate(t.Context(), []*schema.Message{schema.UserMessage("test")}, withOutputLimit(nil, 1024)...)
	if err != nil || request.MaxTokens != 1024 {
		t.Fatalf("output limit %d, error %v", request.MaxTokens, err)
	}
}
