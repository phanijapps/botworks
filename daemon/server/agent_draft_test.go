package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/wardtest"
	"zbot/zh/domain"
)

type draftPolicyVault struct {
	*wardtest.Provider
	domain.WardAgentSetup
	localFolder bool
}

func (v draftPolicyVault) LocalOnlyFolder(string) (bool, error) {
	return v.localFolder, nil
}

func (v draftPolicyVault) InspectWardSetup(context.Context, string, string) (domain.WardSetupInspection, error) {
	return domain.WardSetupInspection{Fingerprint: strings.Repeat("a", 64), Actions: []string{"create"}}, nil
}

func TestDraftAgentInstructionsChecksProspectiveWardBeforeModelCall(t *testing.T) {
	var requests atomic.Int32
	_, providerStore, harness := newTestDaemon(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var input struct {
			Model    string                  `json:"model"`
			Messages []providers.ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		if r.URL.Path != "/v1/chat/completions" || input.Model != "draft-model" ||
			len(input.Messages) != 2 || !strings.Contains(input.Messages[1].Content, "Organize notes") {
			t.Errorf("unexpected model request: %s %+v", r.URL.Path, input)
		}
		finish := "stop"
		text := `{"procedures":"Keep links.","workflow":"Sort by topic.","error_handling":"Ask before deleting."}`
		if len(input.Messages) == 2 && strings.Contains(input.Messages[0].Content, "agent's procedure") {
			text = "Keep all source links."
			if strings.Contains(input.Messages[1].Content, "oversized") {
				text = strings.Repeat("Repeat this instruction. ", 32)
			}
			if strings.Contains(input.Messages[1].Content, "truncated") {
				finish = "length"
			}
			if strings.Contains(input.Messages[1].Content, "filtered") {
				finish = "content_filter"
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": providers.ChatMessage{
				Role: "assistant", Content: text,
			}, "finish_reason": finish}},
		}); err != nil {
			t.Error(err)
		}
	}, nil)
	db, err := store.Open(filepath.Join(t.TempDir(), "draft.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	vault, err := wardtest.New(filepath.Join(t.TempDir(), "vault"))
	if err != nil {
		t.Fatal(err)
	}
	s := New(providerStore, nil, harness.catalog, nil, nil, nil, db, nil, nil, nil, draftPolicyVault{Provider: vault, localFolder: true}, "test")
	h := s.Routes()
	post := func(body string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "http://localhost/api/agents/draft", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(res, req)
		return res
	}
	goal := `{"goal":"Organize notes","notes":"Keep links"}`
	if noModel := post(goal); noModel.Code != http.StatusConflict || requests.Load() != 0 {
		t.Fatalf("without default: %d %s", noModel.Code, noModel.Body)
	}
	if err := db.SetDefaultModel("ollama/draft-model"); err != nil {
		t.Fatal(err)
	}
	blocked := post(`{"goal":"Organize notes","adopt_path":"/work/notes"}`)
	if blocked.Code != http.StatusConflict || requests.Load() != 0 {
		t.Fatalf("unverified local model should be blocked: %d %s, requests %d", blocked.Code, blocked.Body, requests.Load())
	}
	if draft := post(goal); draft.Code != http.StatusOK || requests.Load() != 1 || !strings.Contains(draft.Body.String(), "Sort by topic.") {
		t.Fatalf("draft: %d %s, requests %d", draft.Code, draft.Body, requests.Load())
	}
	request := func(fingerprint, notes string) string {
		return `{"goal":"Organize notes","section":"procedure","notes":"` + notes +
			`","setup_location":{"name":"notes"},"setup_fingerprint":"` + fingerprint + `"}`
	}
	if stale := post(request(strings.Repeat("b", 64), "")); stale.Code != http.StatusConflict || requests.Load() != 1 {
		t.Fatalf("stale ward inspection reached model: %d %s", stale.Code, stale.Body)
	}
	if draft := post(request(strings.Repeat("a", 64), "")); draft.Code != http.StatusOK ||
		!strings.Contains(draft.Body.String(), "Keep all source links.") || requests.Load() != 2 {
		t.Fatalf("procedure draft: %d %s", draft.Code, draft.Body)
	}
	if oversized := post(request(strings.Repeat("a", 64), "oversized")); oversized.Code != http.StatusBadGateway || requests.Load() != 3 {
		t.Fatalf("oversized draft: %d %s", oversized.Code, oversized.Body)
	}
	if truncated := post(request(strings.Repeat("a", 64), "truncated")); truncated.Code != http.StatusBadGateway || requests.Load() != 4 {
		t.Fatalf("truncated draft: %d %s", truncated.Code, truncated.Body)
	}
	if filtered := post(request(strings.Repeat("a", 64), "filtered")); filtered.Code != http.StatusBadGateway || requests.Load() != 5 {
		t.Fatalf("filtered draft: %d %s", filtered.Code, filtered.Body)
	}
}

func TestAgentDraftSectionsAcceptConciseText(t *testing.T) {
	examples := map[string]string{
		"name": "Release Reviewer", "identity": "You review releases for unresolved risks.",
		"goal": "Identify blockers before release.", "soul": "Be direct and precise.",
		"procedure": "- Preserve source links.", "workflow": "1. Read the diff.\n2. List blockers.",
		"tools_and_memory": "- Check prior decisions in ward memory.",
		"guardrails":       "- Ask before changing files.", "verification": "- Confirm each blocker has a source.",
	}
	for section, rule := range agentDraftRules {
		t.Run(section, func(t *testing.T) {
			if !rule.accepts(examples[section]) {
				t.Fatal("concise example rejected")
			}
			if rule.accepts(strings.TrimSpace(strings.Repeat("word ", rule.maxWords+1))) ||
				rule.accepts(strings.TrimSpace(strings.Repeat("短\n", rule.maxLines+1))) ||
				rule.accepts(strings.Repeat("字", rule.maxWords*8+1)) {
				t.Fatal("verbose draft accepted")
			}
		})
	}
}
