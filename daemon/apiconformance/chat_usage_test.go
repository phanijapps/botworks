package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/engine/einohand/lib/shellroute"
)

// Eight local replies, with nine managed help calls and one refused
// final-round intent. The test measures elapsed time through the real daemon.
func TestChatUsageScopes(t *testing.T) {
	if !optIn() {
		t.Skip("requires conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model"}]}`))
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		n := int(calls.Add(1))
		input, output, cache := 1446168, 63236, 0
		msg := map[string]any{"role": "assistant", "content": "Saved answer"}
		finish := "stop"
		if n > 1 && n <= 9 {
			i := n - 2
			input = []int{5000, 11000, 11000, 11000, 11000, 11000, 11500, 12355}[i]
			output = []int{500, 600, 600, 600, 600, 600, 600, 1118}[i]
			cache = []int{0, 7000, 7000, 7000, 7000, 7000, 8000, 8712}[i]
			if i < 7 {
				count := 1
				if i == 0 {
					count = 4
				}
				var tools []map[string]any
				for j := range count {
					tools = append(tools, map[string]any{"id": fmt.Sprintf("c%d-%d", i, j), "type": "function", "function": map[string]any{"name": shellroute.Names()[0], "arguments": mustJSON(map[string]string{"command": "karta help", "description": "List allowed commands"})}})
				}
				msg["content"] = ""
				msg["tool_calls"] = tools
				finish = "tool_calls"
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(8340 * time.Millisecond):
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "fixture", "object": "chat.completion", "model": "m", "choices": []any{map[string]any{"index": 0, "message": msg, "finish_reason": finish}}, "usage": map[string]any{"prompt_tokens": input, "completion_tokens": output, "prompt_tokens_details": map[string]int{"cached_tokens": cache}}})
	}))
	defer model.Close()
	if err := oneSchemaProvider(driver, model.URL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", model.URL); err != nil {
		t.Fatal(err)
	}
	send := func(text string) {
		res, err := driver.Client.SendChatMessageWithResponse(ctx, c.ChatSend{Model: "fake/m", Text: text})
		if err != nil || res.JSON200 == nil || res.JSON200.Error != nil {
			t.Fatalf("send: %v %+v", err, res)
		}
	}
	state := func() *c.ChatUsage {
		res, err := driver.Client.GetSessionStateWithResponse(ctx, "default")
		if err != nil || res.JSON200 == nil || res.JSON200.ChatUsage == nil {
			t.Fatalf("state: %v %+v", err, res)
		}
		return res.JSON200.ChatUsage
	}
	check := func(count c.ChatTokenCount, want int64) {
		t.Helper()
		if count.Status != "known" || count.Value == nil || *count.Value != want {
			t.Fatalf("expected %d, got %+v", want, count)
		}
	}
	send("First fixture")
	check(state().HistoricalUsage.Input, 1446168)
	cleared, err := driver.Client.ClearChatWithResponse(ctx, &c.ClearChatParams{})
	if err != nil || cleared.StatusCode() != 204 {
		t.Fatal(err, cleared)
	}
	after := state()
	if after.LastResponse != nil {
		t.Fatal("prior response survived clear")
	}
	check(after.CurrentConversation.Input, 0)
	check(after.CurrentConversation.Output, 0)
	check(after.HistoricalUsage.Input, 1446168)
	check(after.HistoricalUsage.Output, 63236)
	send("Run the multi-step fixture")
	limit := 1
	page, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{Limit: &limit})
	if err != nil || page.JSON200 == nil || !page.JSON200.Truncated {
		t.Fatal("expected partial transcript", err)
	}
	usage := state()
	last := usage.LastResponse
	if last == nil || last.ProviderRequests != 8 || last.ToolCount != 9 || last.DurationMs < 66720 || calls.Load() != 9 {
		t.Fatal(last, calls.Load())
	}
	for _, totals := range []c.ChatUsageTotals{last.Usage, usage.CurrentConversation} {
		check(totals.Input, 83855)
		check(totals.Output, 5218)
		check(totals.Cached, 51712)
		check(totals.Uncached, 32143)
	}
	check(usage.HistoricalUsage.Input, 1530023)
	check(usage.HistoricalUsage.Output, 68454)
	t.Logf("measured %d ms, %d requests, %d tools", last.DurationMs, last.ProviderRequests, last.ToolCount)
}
