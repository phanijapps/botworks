//go:build !einohand

package boot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
	tools "zbot/shard/tools/core"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func TestProductionPolicyRecoversBuiltInFetchWithoutRepeatingIt(t *testing.T) {
	var sourceCalls, modelCalls atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sourceCalls.Add(1)
		_, _ = w.Write([]byte("approved public evidence from test source"))
	}))
	defer source.Close()
	var synthesisInput atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		n := modelCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n == 1 {
			args, _ := json.Marshal(map[string]string{"url": source.URL})
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "first", "object": "chat.completion", "choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls", "message": map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{"id": "fetch-1", "type": "function", "function": map[string]any{"name": "karta_fetch_url", "arguments": string(args)}}}}}}, "usage": map[string]int{"prompt_tokens": 20, "completion_tokens": 4}})
			return
		}
		if n == 2 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"fixture failure"}}`))
			return
		}
		raw, _ := json.Marshal(body)
		synthesisInput.Store(strings.Contains(string(raw), "approved public evidence"))
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "retry", "object": "chat.completion", "choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "Partial answer from saved evidence."}}}, "usage": map[string]int{"prompt_tokens": 20, "completion_tokens": 4}})
	}))
	defer model.Close()
	db, err := store.Open(filepath.Join(t.TempDir(), "production-retry.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0o755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "fake", Type: "openai-compatible", BaseURL: model.URL + "/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ps.Close)
	reg := registry.New()
	bus := eventbus.New()
	engine := einoengine.New(ps, db, bus, tools.BuiltinProvider{}, reg.Snapshot)
	engine.SetResolvedCloudModel(func(providers.Provider, string) bool { return true })
	events, err := engine.RunGoal(t.Context(), domain.GoalRequest{SessionID: "production-retry", Goal: "Find a public fact", Model: "fake/model", Budget: domain.GoalExecutionBudget{RetrievalTimeoutMS: 5000, RetrievalAttemptsPerHost: 2}})
	if err != nil {
		t.Fatal(err)
	}
	for range events {
	}
	attempt, err := db.LatestRecoverableAttempt("production-retry")
	if err != nil || attempt == nil {
		t.Fatalf("no failed attempt: %+v %v", attempt, err)
	}
	service := &synthesis.Service{Store: db, Providers: ps, Completer: providers.NewChatClient(), AuthorizeReuse: synthesis.ReusePolicy(reg.Snapshot), DispatchModel: boundSynthesisModel(providers.NewCatalog(), ps, reg, nil, synthesisSourceGuard(engine, db)), CommitEvidence: synthesisCommitGuard(engine, db)}
	id, retry, err := service.Start(context.Background(), "production-retry", attempt.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	for range retry {
	}
	_, _, status, err := db.ExecutionUsage(id)
	if err != nil || status != "partial" {
		t.Fatalf("retry: %s %v", status, err)
	}
	if sourceCalls.Load() != 1 || modelCalls.Load() != 3 || !synthesisInput.Load() {
		t.Fatalf("source calls=%d model calls=%d packet=%t", sourceCalls.Load(), modelCalls.Load(), synthesisInput.Load())
	}
}
