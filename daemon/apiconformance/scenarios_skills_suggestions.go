package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"

	client "zbot/daemon/apiclient"
	"zbot/engine/einohand/skills"
)

// scenarioSkillsSuggestions (U2): the operator's two switches, through the
// real daemon. Off, no skill is offered. A decision model served on this
// device — a stand-in for Ollama, in process — re-ranks the offer, and the
// person's row says it was tier two. When that endpoint goes away the send
// still completes, in the built-in ranker's order. A model off this device is
// refused, because the ranker reads people's messages.
func scenarioSkillsSuggestions(ctx context.Context, d *Driver) error {
	const provider, ranker, skill = "skillsrank", "localranker", "zzz-conformance-rank"
	ask := "Please quokka a wasmble for me."
	dir := filepath.Join(d.daemon.home, "skills", skill)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: "+skill+"\ndescription: Quokka a wasmble, then frobnicate the tizzlewump.\n---\n\nBody SENTINEL=rank-4\n"), 0o644); err != nil {
		return err
	}
	providers := filepath.Join(d.daemon.home, "config", "providers")
	for _, f := range []string{provider + ".yaml", ranker + ".yaml", "offbox.yaml"} {
		defer os.Remove(filepath.Join(providers, f))
	}

	// the chat provider: answers "ok", and remembers the last turn it was sent
	var mu sync.Mutex
	var lastTurn string
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			if _, err := w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model"}]}`)); err != nil {
				return
			}
			return
		}
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		lastTurn = req.Messages[len(req.Messages)-1].Content
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "chatcmpl-rank", "object": "chat.completion", "created": 1, "model": "m",
			"choices": []map[string]any{{"index": 0, "message": map[string]any{"role": "assistant", "content": "ok"}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 100, "completion_tokens": 1}})
	}))
	defer chat.Close()
	if err := os.MkdirAll(providers, 0o755); err != nil {
		return err
	}
	write := func(name, url string) error {
		return os.WriteFile(filepath.Join(providers, name+".yaml"), []byte("name: "+name+"\ntype: openai-compatible\nbase_url: "+url+"\napi_key: \"\"\n"), 0o644)
	}
	if err := write(provider, chat.URL+"/v1"); err != nil {
		return err
	}
	if err := write("offbox", "https://api.example.com/v1"); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, provider, chat.URL); err != nil {
		return err
	}

	// the stand-in for Ollama: lists its model, and scores the seeded skill at the top of the rubric
	var asked sync.Map // state → count
	ollama := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"decision:latest"}]}`)) //nolint:errcheck // a stand-in; a failed write fails the scenario loudly
		case "/models":
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"decision:latest","object":"model"}]}`)) //nolint:errcheck // as above
		case "/v1/systemone":
			var req struct {
				State string `json:"state"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, "bad request", http.StatusBadRequest)
				return
			}
			n, _ := asked.LoadOrStore(req.State, 0)
			asked.Store(req.State, n.(int)+1)
			if _, err := w.Write([]byte(`{"model":"decision:latest","answers":{"` + skill + `":{"type":"score","score":2,"probabilities":{"0":0,"1":0,"2":1},"confidence":1}}}`)); err != nil {
				return
			}
		default:
			http.Error(w, "not ollama", http.StatusNotFound)
		}
	}))
	defer ollama.Close()
	// as an operator's Ollama provider is written: the OpenAI-compatible base, with its `/v1`
	if err := write(ranker, ollama.URL+"/v1"); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, ranker, ollama.URL); err != nil { // the daemon loads the provider file a moment later
		return err
	}

	suggestions := func() (client.SkillSuggestions, error) {
		res, err := d.Client.GetSkillSuggestions(ctx)
		if err != nil {
			return client.SkillSuggestions{}, err
		}
		defer res.Body.Close() //nolint:errcheck // read-only
		if res.StatusCode != http.StatusOK {
			raw, readErr := io.ReadAll(res.Body)
			if readErr != nil {
				raw = []byte(readErr.Error())
			}
			return client.SkillSuggestions{}, fmt.Errorf("GET /api/skills/suggestions: %d %s", res.StatusCode, raw)
		}
		var out client.SkillSuggestions
		return out, json.NewDecoder(res.Body).Decode(&out)
	}
	put := func(body client.SkillSuggestionsInput) (int, string, error) {
		res, err := d.Client.PutSkillSuggestions(ctx, body)
		if err != nil {
			return 0, "", err
		}
		defer res.Body.Close() //nolint:errcheck // read-only
		raw, readErr := io.ReadAll(res.Body)
		if readErr != nil {
			return 0, "", fmt.Errorf("the answer to the save could not be read: %w", readErr)
		}
		var e struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		return res.StatusCode, e.Code + " " + e.Message, nil
	}
	send := func() (*client.TurnSkills, bool, error) {
		mu.Lock()
		lastTurn = ""
		mu.Unlock()
		req, err := http.NewRequest(http.MethodPost, strings.TrimRight(d.Raw.Server, "/")+"/api/chat/messages", strings.NewReader(`{"text":"`+ask+`","model":"`+provider+`/m"}`))
		if err != nil {
			return nil, false, err
		}
		req.Header.Set("Content-Type", "application/json")
		res, err := (&http.Client{}).Do(req)
		if err != nil {
			return nil, false, err
		}
		raw, err := io.ReadAll(res.Body)
		_ = res.Body.Close() //nolint:errcheck // read-only
		if err != nil {
			return nil, false, fmt.Errorf("the send's answer could not be read: %w", err)
		}
		if res.StatusCode != http.StatusOK {
			return nil, false, fmt.Errorf("the send: status %d %s", res.StatusCode, raw)
		}
		listed, err := d.Client.SyncChatMessagesWithResponse(ctx, &client.SyncChatMessagesParams{})
		if err != nil || listed.JSON200 == nil {
			return nil, false, fmt.Errorf("listing: %w", err)
		}
		var remembered *client.TurnSkills
		for _, m := range listed.JSON200.Messages {
			if m.Role == "user" && m.Content == ask {
				remembered = m.Skills
			}
		}
		mu.Lock()
		offered := strings.Contains(lastTurn, skills.OfferIntro)
		mu.Unlock()
		return remembered, offered, nil
	}

	// the defaults, as installed
	got, err := suggestions()
	if err != nil || !got.Enabled || got.DecisionModel != "" || got.DecisionModelStatus != "no_model" {
		return fmt.Errorf("the defaults are suggestions on and no decision model: %+v %w", got, err)
	}
	// off: no offer reaches the model, and the row remembers none
	if code, _, err := put(client.SkillSuggestionsInput{Enabled: false}); err != nil || code != http.StatusOK {
		return fmt.Errorf("suggestions off: %d %w", code, err)
	}
	if remembered, offered, err := send(); err != nil || offered || remembered != nil {
		return fmt.Errorf("off silences the offer, in the turn and on the row: offered %v, row %+v, %w", offered, remembered, err)
	}
	// a model off this device is refused, by name
	if code, reason, err := put(client.SkillSuggestionsInput{Enabled: true, DecisionModel: "offbox/big"}); err != nil || code != http.StatusBadRequest || !strings.HasPrefix(reason, "not_local") {
		return fmt.Errorf("a decision model off this device is refused as not_local: %d %q %w", code, reason, err)
	}
	// a local decision model: ready, and the offer is ranked — tier two on the row
	code, _, err := put(client.SkillSuggestionsInput{Enabled: true, DecisionModel: ranker + "/decision"})
	if err != nil || code != http.StatusOK {
		return fmt.Errorf("a local decision model is saved: %d %w", code, err)
	}
	if got, err = suggestions(); err != nil || got.DecisionModelStatus != "ready" {
		return fmt.Errorf("the stand-in lists the model, so it is ready: %+v %w", got, err)
	}
	remembered, offered, err := send()
	if err != nil || !offered || remembered == nil || len(*remembered.Offered) != 1 || (*remembered.Offered)[0] != skill || remembered.Tier == nil || *remembered.Tier != 2 {
		return fmt.Errorf("the decision model's offer, and the row says tier two: offered %v, row %+v, %w", offered, remembered, err)
	}
	if n, _ := asked.Load(ask); n == nil {
		return fmt.Errorf("the ranker was asked, with the message as its state: %v", n)
	}
	// the endpoint goes away: the status says so, and the send still completes — in the built-in order
	ollama.Close()
	if got, err = suggestions(); err != nil || got.DecisionModelStatus != "not_reachable" {
		return fmt.Errorf("an endpoint that does not answer is not reachable: %+v %w", got, err)
	}
	if remembered, offered, err = send(); err != nil || !offered || remembered == nil || len(*remembered.Offered) != 1 || remembered.Tier == nil || *remembered.Tier != 1 {
		return fmt.Errorf("with the model gone the built-in ranker offers, tier one: offered %v, row %+v, %w", offered, remembered, err)
	}
	return nil
}
