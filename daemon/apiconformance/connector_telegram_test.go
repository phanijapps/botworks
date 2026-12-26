//go:build unix

package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestTelegramSimulatorRoundTripOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	registration := telegramTestRegistration(t, root)
	credentials := make(map[string]connectorTestCredential)
	token := connectorTestToken(t, credentials, "telegram-worker", "acct-a")
	var workerURL string
	d := startDaemonWithConfig(ctx, t, func(home, config string) (string, error) {
		port, err := freePort()
		if err != nil {
			return "", err
		}
		address := fmt.Sprintf("127.0.0.1:%d", port)
		workerURL = "http://" + address
		if err := writeConnectorTestRegistration(home, registration, credentials); err != nil {
			return "", err
		}
		return strings.Replace(config, "wards:\n", "  connector_address: "+address+"\nwards:\n", 1), nil
	})
	defer d.Stop(context.WithoutCancel(ctx))
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	model := connectorModel(t, new(atomic.Int32), make(chan struct{}, 1))
	defer model.Close()
	setupConnectorLead(ctx, t, d, driver, model.URL)
	fake := newTelegramSimulator(t)
	defer fake.server.Close()
	config := map[string]any{
		"karta_origin": workerURL, "worker_token": token, "connection_id": "acct-a",
		"simulator_origin": fake.server.URL, "bot_token": "700:synthetic", "bot_id": "700",
		"allow": []map[string]any{{"chat_id": "-10051", "topic_id": "3", "sender_ids": []string{"42"}}},
	}
	worker := func(action, want string) {
		t.Helper()
		script := filepath.Join(root, "..", "scripts", "connectors", "telegram_worker.py")
		command := exec.CommandContext(ctx, "python3", "-B", script, "--simulate", "--home", d.home, "--once", action)
		command.Stdin = strings.NewReader(mustJSON(config))
		out, err := command.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatalf("Telegram worker %s: %v, got %q, want %q", action, err, out, want)
		}
	}
	fake.enqueue(8, 4)
	worker("poll", "acknowledged")
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/events/telegram-700-8", http.MethodGet, token, 404)

	fake.enqueue(9, 3)
	fake.loseAck.Store(true)
	worker("poll", "inbound-confirmation-unavailable")
	first := awaitConnectorReceipt(ctx, t, workerURL, token, "telegram-700-9", c.ConnectorWorkerReceiptStatusCompleted)
	if first.RunId == nil {
		t.Fatal("allowlisted Telegram update did not start its configured lead")
	}
	worker("poll", "idle")
	// Re-delivery from the fake provider after a new Python process starts.
	fake.enqueue(9, 3)
	worker("poll", "acknowledged")
	matched := awaitConnectorReceipt(ctx, t, workerURL, token, "telegram-700-9", c.ConnectorWorkerReceiptStatusCompleted)
	if matched.RunId == nil || *matched.RunId != *first.RunId {
		t.Fatal("redelivery did not return the original run")
	}
	happyJob := awaitReplyJob(ctx, t, workerURL, token, "telegram-700-9")
	worker("reply", "outbound-succeeded")
	awaitJobStatus(ctx, t, workerURL, token, happyJob, "succeeded")

	fake.enqueue(10, 3)
	worker("poll", "acknowledged")
	unknownJob := awaitReplyJob(ctx, t, workerURL, token, "telegram-700-10")
	fake.loseSend.Store(true)
	worker("reply", "outbound-unknown")
	awaitJobStatus(ctx, t, workerURL, token, unknownJob, "unknown")
	restartConnectorDaemon(ctx, t, d)
	worker("reply", "outbound-idle")
	awaitJobStatus(ctx, t, workerURL, token, unknownJob, "unknown")

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.sends) != 2 || fake.sends[0] != 1009 || fake.sends[1] != 1010 {
		t.Fatalf("unexpected Telegram sends: %v", fake.sends)
	}
}

func telegramTestRegistration(t *testing.T, root string) map[string]json.RawMessage {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "connectorworker", "testdata", "registrations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var registration map[string]json.RawMessage
	var connections, routes map[string]map[string]any
	if err := json.Unmarshal(raw, &registration); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(registration["connections"], &connections); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(registration["routes"], &routes); err != nil {
		t.Fatal(err)
	}
	record := connections["acct-a"]
	record["expected_provider_account"] = "700"
	record["grants"].(map[string]any)["job_kinds"] = []string{"reply"}
	record["limits"].(map[string]any)["retention_seconds"] = 90000
	routes["synthetic-inbox"]["reply_mode"] = "same_origin"
	routes["synthetic-inbox"]["match"] = map[string]string{"scope_id": "700", "conversation_id": "-10051", "thread_id": "3"}
	registration["connections"] = json.RawMessage(mustJSON(connections))
	registration["routes"] = json.RawMessage(mustJSON(routes))
	definition, err := os.ReadFile(filepath.Join(root, "..", "scripts", "connectors", "telegram-definition.json"))
	if err != nil {
		t.Fatal(err)
	}
	registration["definitions"] = json.RawMessage(mustJSON(map[string]json.RawMessage{"telegram": definition}))
	registration["apps"] = json.RawMessage(`{"fixture-app":{"definition_id":"telegram"}}`)
	registration["launches"] = json.RawMessage(`{"fixture-launch":{"definition_id":"telegram","approved":true,"executable":"/usr/bin/python3","args":[]}}`)
	return registration
}

type telegramSimulator struct {
	mu       sync.Mutex
	server   *httptest.Server
	update   map[string]any
	sends    []int
	loseAck  atomic.Bool
	loseSend atomic.Bool
}

func newTelegramSimulator(t *testing.T) *telegramSimulator {
	t.Helper()
	f := new(telegramSimulator)
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]json.RawMessage
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error("invalid Telegram request")
			w.WriteHeader(400)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		var result any
		switch r.URL.Path {
		case "/bot700:synthetic/getMe":
			result = map[string]any{"id": 700, "is_bot": true}
		case "/bot700:synthetic/getWebhookInfo":
			result = map[string]string{"url": ""}
		case "/bot700:synthetic/getUpdates":
			result = []map[string]any{}
			if f.update != nil {
				offset := 0
				_ = json.Unmarshal(body["offset"], &offset)
				if offset > f.update["update_id"].(int) {
					f.update = nil
					if f.loseAck.Swap(false) {
						dropTelegramSimulatorResponse(t, w)
						return
					}
				} else {
					result = []map[string]any{f.update}
				}
			}
		case "/bot700:synthetic/sendMessage":
			var reply struct {
				MessageID int   `json:"message_id"`
				Fallback  *bool `json:"allow_sending_without_reply"`
			}
			if err := json.Unmarshal(body["reply_parameters"], &reply); err != nil ||
				reply.Fallback == nil || *reply.Fallback || reply.MessageID < 1000 ||
				string(body["chat_id"]) != "-10051" || string(body["message_thread_id"]) != "3" ||
				string(body["text"]) != `"Connector lead finished."` || body["parse_mode"] != nil {
				t.Error("worker changed the Telegram destination or text")
				w.WriteHeader(400)
				return
			}
			f.sends = append(f.sends, reply.MessageID)
			if f.loseSend.Swap(false) {
				dropTelegramSimulatorResponse(t, w)
				return
			}
			result = map[string]any{"message_id": 50 + len(f.sends), "message_thread_id": 3,
				"chat": map[string]int{"id": -10051}, "reply_to_message": map[string]int{"message_id": reply.MessageID}}
		default:
			t.Error("unexpected simulator method")
			w.WriteHeader(404)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	return f
}

func dropTelegramSimulatorResponse(t *testing.T, w http.ResponseWriter) {
	t.Helper()
	conn, _, err := w.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	_ = conn.Close()
}

func (f *telegramSimulator) enqueue(update, topic int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.update = map[string]any{"update_id": update, "message": map[string]any{
		"chat":             map[string]any{"id": -10051, "type": "supergroup"},
		"from":             map[string]any{"id": 42, "is_bot": false},
		"is_topic_message": true, "message_thread_id": topic, "message_id": 1000 + update, "text": "Telegram simulator input",
	}}
}
