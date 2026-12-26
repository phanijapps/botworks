//go:build unix

package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

func TestScopedConnectorActionOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	registration := actionTestRegistration(t, root)
	credentials := make(map[string]connectorTestCredential)
	token := connectorTestToken(t, credentials, "action-worker", "acct-a")
	var workerURL string
	d := startDaemonWithConfig(ctx, t, func(home, cfg string) (string, error) {
		port, err := freePort()
		if err != nil {
			return "", err
		}
		address := fmt.Sprintf("127.0.0.1:%d", port)
		workerURL = "http://" + address
		if err := writeConnectorTestRegistration(home, registration, credentials); err != nil {
			return "", err
		}
		return strings.Replace(cfg, "wards:\n", "  connector_address: "+address+"\nwards:\n", 1), nil
	})
	defer d.Stop(context.WithoutCancel(ctx))
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	var modelObserved atomic.Bool
	model := actionTestModel(t, &modelObserved)
	defer model.Close()
	setupConnectorLead(ctx, t, d, driver, model.URL)

	var reads, writes atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/lookup" {
			writes.Add(1)
			http.NotFound(w, r)
			return
		}
		reads.Add(1)
		var request struct {
			Scope string `json:"scope"`
			Input struct {
				RecordID string `json:"record_id"`
			} `json:"input"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.Scope != "collection" || request.Input.RecordID != "item-1" {
			t.Error("provider scope or request changed")
			w.WriteHeader(400)
			return
		}
		_, _ = io.WriteString(w, `{"title":"Fixture record"}`)
	}))
	defer provider.Close()
	replyJobWorker(ctx, t, workerURL, token, http.MethodPut, connectorPrefix+"/manifest", json.RawMessage(
		`{"protocol_version":1,"event_types":["message.received"],"job_kinds":["action"],"actions":[{"name":"records.lookup","version":1},{"name":"records.create","version":1}]}`), 200, nil)
	const event = "scoped-action-entry"
	if _, status := connectorEventRequest(ctx, t, workerURL, token, event, fixtureConnectorEvent("Run the connector read and write proof")); status != 202 {
		t.Fatalf("event admission returned %d", status)
	}
	command := exec.CommandContext(ctx, "python3", "-B", filepath.Join(root, "apiconformance", "testdata", "connector_action_worker.py"))
	command.Stdin = strings.NewReader(mustJSON(map[string]string{"worker": workerURL, "token": token, "provider": provider.URL}))
	if out, err := command.CombinedOutput(); err != nil {
		t.Fatalf("action worker: %v %s", err, strings.ReplaceAll(string(out), token, "[redacted]"))
	}
	awaitConnectorReceipt(ctx, t, workerURL, token, event, c.ConnectorWorkerReceiptStatusCompleted)
	verifyActionTimeline(ctx, t, driver)
	replyJobWorker(ctx, t, workerURL, token, http.MethodPost, connectorPrefix+"/jobs/claim",
		map[string]string{"claim_id": "no-denied-write", "mode": "execute"}, 204, nil)
	if !modelObserved.Load() || reads.Load() != 1 || writes.Load() != 0 {
		t.Fatalf("action proof incomplete: observed=%v reads=%d writes=%d", modelObserved.Load(), reads.Load(), writes.Load())
	}
}

func verifyActionTimeline(ctx context.Context, t *testing.T, driver *Driver) {
	t.Helper()
	list, err := driver.Client.ListSessionsWithResponse(ctx, &c.ListSessionsParams{})
	if err != nil || list.JSON200 == nil {
		t.Fatalf("list action sessions: %v", err)
	}
	var session string
	for _, item := range list.JSON200.Sessions {
		if item.Agent != nil && *item.Agent == "lead" {
			session = item.Id
		}
	}
	if session == "" {
		t.Fatal("action run has no lead session")
	}
	streamCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	frames, errs, stop, err := driver.Stream(streamCtx, session)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	var success, denied bool
	for !success || !denied {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatal("Timeline ended before both connector actions")
			}
			var event c.TimelineEvent
			if json.Unmarshal([]byte(frame.Data), &event) != nil || event.ToolCall == nil || event.ToolCall.Tool != "karta_connector_action" {
				continue
			}
			if event.Agent == nil || *event.Agent != "lead" || strings.Contains(frame.Data, "Fixture record") || (event.ToolCall.Error != nil && event.ParentId == nil) {
				t.Fatalf("action outcome lost attribution or exposed its result: %s", frame.Data)
			}
			success = success || event.ToolCall.Error == nil
			denied = denied || event.ToolCall.Error != nil && *event.ToolCall.Error == "action_denied"
		case err := <-errs:
			t.Fatalf("action Timeline read: %v", err)
		case <-streamCtx.Done():
			t.Fatal("action outcomes missing from Timeline replay")
		}
	}
}

func actionTestRegistration(t *testing.T, root string) map[string]json.RawMessage {
	t.Helper()
	registration := replyTestRegistration(t, root, nil)
	raw := `{
	 "name":"records.lookup","version":1
	}`
	schemaIn := `{"type":"object","required":["record_id"],"properties":{"record_id":{"type":"string"}},"additionalProperties":false}`
	schemaOut := `{"type":"object","required":["title"],"properties":{"title":{"type":"string"}},"additionalProperties":false}`
	readAction := fmt.Sprintf(`{"operation":%s,"effect":"read","input_schema":%s,"result_schema":%s,"input_bytes":128,"result_bytes":128}`,
		raw, schemaIn, schemaOut)
	writeAction := strings.ReplaceAll(strings.ReplaceAll(readAction, "records.lookup", "records.create"), `"read"`, `"write"`)
	registration["definitions"] = json.RawMessage(fmt.Sprintf(
		`{"synthetic":{"schema_version":1,"label":"Synthetic read","fields":[],"steps":[],"actions":[%s,%s]}}`, readAction, writeAction))
	var connections, routes map[string]map[string]any
	if err := json.Unmarshal(registration["connections"], &connections); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(registration["routes"], &routes); err != nil {
		t.Fatal(err)
	}
	connections["acct-a"]["grants"].(map[string]any)["job_kinds"] = []string{"action"}
	connections["acct-a"]["action_grants"] = json.RawMessage(
		`[{"operation":{"name":"records.lookup","version":1},"agent":"lead","scope":"collection","revision":1}]`)
	routes["synthetic-inbox"]["reply_mode"] = "none"
	registration["connections"] = json.RawMessage(mustJSON(connections))
	registration["routes"] = json.RawMessage(mustJSON(routes))
	return registration
}

func actionTestModel(t *testing.T, observed *atomic.Bool) *httptest.Server {
	t.Helper()
	var round atomic.Int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)
			return
		}
		input, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			http.Error(w, "bad model input", 400)
			return
		}
		lookup := `{"connection":"acct-a","scope":"collection","operation":{"name":"records.lookup","version":1},"input":{"record_id":"item-1"}}`
		command := ""
		switch round.Add(1) {
		case 1:
			command = "karta connector list"
		case 2:
			if !strings.Contains(string(input), "records.lookup") || strings.Contains(string(input), "records.create") {
				t.Error("discovery did not expose only the authorized action")
			}
			command = fmt.Sprintf("karta connector call --json '%s'", lookup)
		case 3:
			if !strings.Contains(string(input), "Fixture record") {
				t.Error("direct connector call did not return the result")
			}
			create := strings.ReplaceAll(lookup, "records.lookup", "records.create")
			command = fmt.Sprintf("set +e; karta connector call --json '%s' 2>&1; exit 0", create)
		}
		if command != "" {
			writeCompletion(w, "", []map[string]any{{"id": fmt.Sprintf("action-proof-%d", round.Load()), "type": "function", "function": map[string]any{
				"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Exercise connector discovery and action authorization"}),
			}}}, "tool_calls")
			return
		}
		if strings.Contains(string(input), "[action_denied]") {
			observed.Store(true)
		}
		writeCompletion(w, "Connector action proof complete.", nil, "stop")
	}))
}
