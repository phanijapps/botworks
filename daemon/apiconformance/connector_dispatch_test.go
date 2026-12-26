//go:build unix

package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

const interruptedConnectorText = "connector-interrupt-fixture"

func fixtureConnectorEvent(text string) string {
	return fmt.Sprintf(`{"type":"message.received","source":{"conversation_id":"group-a"},"data":{"message_id":"p1","text":%q}}`, text)
}

func checkConnectorDispatch(ctx context.Context, t *testing.T, d *Daemon, workerURL, tokenA, tokenB string) {
	t.Helper()
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	var interruptedCalls atomic.Int32
	atModel := make(chan struct{}, 1)
	model := connectorModel(t, &interruptedCalls, atModel)
	defer model.Close()
	setupConnectorLead(ctx, t, d, driver, model.URL)

	const finished = "lost-response"
	text := fixtureConnectorEvent("$nonexistent-agent The connector owns this route.")
	dropResponse := unreadConnectorAcceptance(ctx, t, workerURL, tokenA, finished, text)
	completed := awaitConnectorReceipt(ctx, t, workerURL, tokenA, finished, c.ConnectorWorkerReceiptStatusCompleted)
	dropResponse()
	if completed.RunId == nil {
		t.Fatalf("completed event did not expose a run ID: %+v", completed)
	}
	same, code := connectorEventRequest(ctx, t, workerURL, tokenA, finished, text)
	if code != 200 || same.RunId == nil || *same.RunId != *completed.RunId {
		t.Fatalf("duplicate did not return original admission: %d %+v", code, same)
	}
	session := verifyConnectorTimeline(ctx, t, driver)

	const interrupted = "force-restart"
	first, code := connectorEventRequest(ctx, t, workerURL, tokenA, interrupted, fixtureConnectorEvent(interruptedConnectorText))
	if code != 202 || first.Status != c.ConnectorWorkerReceiptStatusQueued {
		t.Fatalf("new dispatch acceptance: %d %+v", code, first)
	}
	select {
	case <-atModel:
	case <-ctx.Done():
		t.Fatal("the connector run never entered its lead's model")
	}
	running := awaitConnectorReceipt(ctx, t, workerURL, tokenA, interrupted, c.ConnectorWorkerReceiptStatusRunning)
	if running.RunId == nil || *running.RunId == *completed.RunId {
		t.Fatalf("second event did not start a new keyed attempt: %+v", running)
	}
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/events/"+interrupted, http.MethodGet, tokenB, 404)
	restartConnectorDaemon(ctx, t, d)

	recovered := awaitConnectorReceipt(ctx, t, workerURL, tokenA, interrupted, c.ConnectorWorkerReceiptStatusInterrupted)
	if recovered.RunId == nil || *recovered.RunId != *running.RunId || interruptedCalls.Load() != 1 {
		t.Fatalf("restart did not preserve original interrupted run: %+v, model calls %d", recovered, interruptedCalls.Load())
	}
	again := awaitConnectorReceipt(ctx, t, workerURL, tokenA, finished, c.ConnectorWorkerReceiptStatusCompleted)
	if again.RunId == nil || *again.RunId != *completed.RunId {
		t.Fatalf("completed receipt changed after restart: %+v", again)
	}
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/events/"+interrupted, http.MethodGet, tokenB, 404)
	assertGeneralJobRouteAbsent(ctx, t, d.Address(), tokenA)
	state, err := driver.Client.GetSessionStateWithResponse(ctx, session)
	if err != nil || state.JSON200 == nil || state.JSON200.Executions == nil {
		t.Fatalf("read restarted session: %v %+v", err, state)
	}
	if len(*state.JSON200.Executions) != 1 || (*state.JSON200.Executions)[0].Agent != "lead" || (*state.JSON200.Executions)[0].Status != "interrupted" {
		t.Fatalf("interruption missing from normal session state: %+v", *state.JSON200.Executions)
	}
}

func setupConnectorLead(ctx context.Context, t *testing.T, d *Daemon, driver *Driver, modelURL string) {
	t.Helper()
	const ward = "connector-fixture"
	if err := os.MkdirAll(filepath.Join(d.VaultRoot(), ward), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := oneSchemaProvider(driver, modelURL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", modelURL); err != nil {
		t.Fatal(err)
	}
	role := c.AgentTypeWard
	res, err := driver.Client.CreateAgentWithResponse(ctx, c.AgentCreate{
		Name: "lead", Ward: ptrString(ward), Type: &role, Model: ptrString("fake/m"),
	})
	if err != nil || res.JSON201 == nil {
		t.Fatalf("create route lead: %v %+v", err, res)
	}
}

func connectorModel(t *testing.T, interrupted *atomic.Int32, atModel chan<- struct{}) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "could not read model input", http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body), interruptedConnectorText) {
			interrupted.Add(1)
			select {
			case atModel <- struct{}{}:
			default:
			}
			select {
			case <-r.Context().Done():
			case <-t.Context().Done():
			case <-time.After(20 * time.Second):
				t.Error("interrupted model request outlived daemon restart")
			}
			return
		}
		writeCompletion(w, "Connector lead finished.", nil, "stop")
	}))
}

func unreadConnectorAcceptance(ctx context.Context, t *testing.T, workerURL, token, id, body string) func() {
	t.Helper()
	address, err := url.Parse(workerURL)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address.Host)
	if err != nil {
		t.Fatal(err)
	}
	closeSocket := func() { _ = conn.Close() }
	t.Cleanup(closeSocket)
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "PUT %s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s",
		connectorPrefix+"/events/"+id, address.Host, token, len(body), body); err != nil {
		t.Fatal(err)
	}
	return closeSocket
}

func connectorEventRequest(ctx context.Context, t *testing.T, workerURL, token, id, body string) (c.ConnectorWorkerReceipt, int) {
	t.Helper()
	method := http.MethodGet
	if body != "" {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, workerURL+connectorPrefix+"/events/"+id, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Close = true
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var receipt c.ConnectorWorkerReceipt
	if res.StatusCode == http.StatusOK || res.StatusCode == http.StatusAccepted {
		if err := json.NewDecoder(res.Body).Decode(&receipt); err != nil {
			t.Fatal(err)
		}
	}
	return receipt, res.StatusCode
}

func awaitConnectorReceipt(ctx context.Context, t *testing.T, workerURL, token, id string, want c.ConnectorWorkerReceiptStatus) c.ConnectorWorkerReceipt {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for {
		row, status := connectorEventRequest(ctx, t, workerURL, token, id, "")
		switch {
		case status == 200 && row.Status == want:
			return row
		case status == 200 && row.Status != "queued" && row.Status != "running":
			t.Fatalf("event %s unexpectedly settled as %s (%v), want %s", id, row.Status, row.ErrorCode, want)
		case status != 200 && status != 404:
			t.Fatalf("event %s lookup returned %d", id, status)
		}
		select {
		case <-ctx.Done():
			t.Fatalf("await %s for event %s: %v (last receipt %+v)", want, id, ctx.Err(), row)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func verifyConnectorTimeline(ctx context.Context, t *testing.T, driver *Driver) string {
	t.Helper()
	list, err := driver.Client.ListSessionsWithResponse(ctx, &c.ListSessionsParams{})
	if err != nil || list.JSON200 == nil {
		t.Fatalf("list connector session: %v %+v", err, list)
	}
	var session string
	for _, item := range list.JSON200.Sessions {
		if item.Agent != nil && *item.Agent == "lead" && item.Ward != nil && *item.Ward == "connector-fixture" {
			session = item.Id
		}
	}
	if session == "" {
		t.Fatal("the ordinary session roster does not show the connector's pinned lead and ward")
	}
	transcript, err := driver.Client.SyncChatMessagesWithResponse(ctx, &c.SyncChatMessagesParams{SessionId: &session})
	if err != nil || transcript.JSON200 == nil {
		t.Fatalf("read connector transcript: %v %+v", err, transcript)
	}
	foundInput, foundAnswer := false, false
	for _, message := range transcript.JSON200.Messages {
		foundInput = foundInput || message.Role == "user" && strings.Contains(message.Content, "$nonexistent-agent")
		foundAnswer = foundAnswer || message.Role == "assistant" && strings.Contains(message.Content, "Connector lead finished.")
	}
	if !foundInput || !foundAnswer {
		t.Fatalf("connector input or output is missing from the normal transcript: %+v", transcript.JSON200.Messages)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	frames, errs, stop, err := driver.Stream(ctx, session)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	for {
		select {
		case frame, ok := <-frames:
			if !ok {
				t.Fatal("the Timeline stream ended before the lead's events")
			}
			var event c.TimelineEvent
			if json.Unmarshal([]byte(frame.Data), &event) == nil && event.Agent != nil && *event.Agent == "lead" && frame.Event != "replay_done" {
				return session
			}
		case err := <-errs:
			t.Fatalf("Timeline read: %v", err)
		case <-ctx.Done():
			t.Fatal("the lead's event was absent from Timeline replay")
		}
	}
}
