//go:build unix

package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
	"zbot/daemon/apiclient/sse"
)

func TestManagedJobsOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.WithoutCancel(ctx)) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	const ward = "observatory"
	const agent = "new-observer"
	root := filepath.Join(d.VaultRoot(), ward)
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model"}]}`))
			return
		}
		var input struct {
			Messages []struct{ Role, Content string } `json:"messages"`
		}
		if json.NewDecoder(r.Body).Decode(&input) != nil || len(input.Messages) == 0 {
			http.Error(w, "bad request", 400)
			return
		}
		calls.Add(1)
		last := input.Messages[len(input.Messages)-1]
		if last.Role == "tool" {
			if !strings.Contains(last.Content, "Managed job") {
				http.Error(w, "missing receipt", 400)
				return
			}
			writeCompletion(w, "Job result received.", nil, "stop")
			return
		}
		command := "printf ready >> count"
		switch {
		case strings.Contains(last.Content, "interrupted fixture"):
			command = "printf once >> interrupted; exec sleep 2"
		case strings.Contains(last.Content, "cancel fixture"):
			command = "exec sleep 30"
		case strings.Contains(last.Content, "timeout fixture"):
			command = "exec sleep 30"
		case strings.Contains(last.Content, "failure fixture"):
			command = "exit 3"
		}
		timeout := 30
		if strings.Contains(last.Content, "timeout fixture") {
			timeout = 1
		}
		direct := "karta job run --json " + mustJSON(map[string]any{"command": command, "timeout_seconds": timeout})
		writeCompletion(w, "", []map[string]any{{"id": "job-call", "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]string{"command": direct, "description": "Run the fixture"})}}}, "tool_calls")
	}))
	defer model.Close()
	if err := oneSchemaProvider(driver, model.URL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", model.URL); err != nil {
		t.Fatal(err)
	}
	role := c.AgentTypeWard
	created, err := driver.Client.CreateAgentWithResponse(ctx, c.AgentCreate{Name: agent, Ward: ptrString(ward), Type: &role, Model: ptrString("fake/m")})
	if err != nil || created.JSON201 == nil {
		t.Fatalf("agent creation: %v %+v", err, created)
	}
	session := func() string {
		t.Helper()
		res, err := driver.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Agent: ptrString(agent)})
		if err != nil || res.JSON201 == nil {
			t.Fatalf("session creation: %v %+v", err, res)
		}
		return res.JSON201.Id
	}
	other := session()
	var lastID, lastSession string
	for _, tc := range []struct{ task, state string }{
		{"success fixture", "succeeded"}, {"failure fixture", "failed"}, {"timeout fixture", "timed_out"}, {"cancel fixture", "cancelled"},
	} {
		sid := session()
		frames, _, stop, err := driver.Stream(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		defer stop()
		done := make(chan error, 1)
		go func() {
			response, err := driver.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: tc.task, SessionId: &sid})
			if err == nil && (response.JSON200 == nil || len(response.JSON200.Messages) == 0 || response.JSON200.Messages[len(response.JSON200.Messages)-1].Content != "Job result received.") {
				err = fmt.Errorf("missing final answer: %s", response.Body)
			}
			done <- err
		}()
		start := jobFrame(t, ctx, frames, "running")
		lastID, lastSession = start.Id, sid
		denied, err := driver.Client.CancelManagedJobWithResponse(ctx, other, start.Id, c.CancelManagedJobJSONRequestBody{})
		if err != nil || denied.StatusCode() != 404 {
			t.Fatalf("wrong owner: %v %s %s", err, denied.Status(), denied.Body)
		}
		if tc.state == "cancelled" {
			if calls.Load() != 7 {
				t.Fatal("provider called while waiting", calls.Load())
			}
			requested, err := driver.Client.CancelManagedJobWithResponse(ctx, sid, start.Id, c.CancelManagedJobJSONRequestBody{})
			if err != nil || requested.JSON200 == nil || requested.JSON200.Status != c.ManagedJobStatusCancelling {
				t.Fatal("cancel", err)
			}
		}
		terminal := jobFrame(t, ctx, frames, tc.state)
		stop()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		status, err := driver.Client.GetManagedJobWithResponse(ctx, sid, start.Id)
		if err != nil || status.JSON200 == nil || *status.JSON200 != terminal {
			t.Fatal("status differs from stream", err)
		}
		replay, _, disconnect, err := driver.Stream(ctx, sid)
		if err != nil {
			t.Fatal(err)
		}
		if got := jobFrame(t, ctx, replay, tc.state); got != terminal {
			t.Fatal("replay mismatch", got, terminal)
		}
		disconnect()
	}
	if data, err := os.ReadFile(filepath.Join(root, "count")); err != nil || string(data) != "ready" {
		t.Fatal("execution count", err)
	}
	if calls.Load() != 8 {
		t.Fatal("unexpected provider calls", calls.Load())
	}
	restartConnectorProduct(ctx, t, d, false)
	status, err := driver.Client.GetManagedJobWithResponse(ctx, lastSession, lastID)
	if err != nil || status.JSON200 == nil || status.JSON200.Status != c.ManagedJobStatusCancelled || calls.Load() != 8 {
		t.Fatal("lost receipt or relaunched", err)
	}
	sid := session()
	frames, _, stop, err := driver.Stream(ctx, sid)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = driver.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "interrupted fixture", SessionId: &sid})
	}()
	start := jobFrame(t, ctx, frames, "running")
	stop()
	// A small, bounded child can outlive the test daemon. No PID is
	// trusted on startup and no second process is launched.
	restartConnectorProduct(ctx, t, d, true)
	<-done
	recovered, err := driver.Client.GetManagedJobWithResponse(ctx, sid, start.Id)
	if err != nil || recovered.JSON200 == nil || recovered.JSON200.Status != c.ManagedJobStatusInterrupted || calls.Load() != 9 {
		t.Fatal("restart did not settle the interrupted job", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "interrupted")); err != nil || string(data) != "once" {
		t.Fatal("interrupted process ran more than once", err)
	}
}

func jobFrame(t *testing.T, ctx context.Context, frames <-chan sse.Frame, status string) c.ManagedJob {
	t.Helper()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case frame, ok := <-frames:
			if !ok {
				t.Fatal("closed stream")
			}
			if frame.Event != "managed_job" {
				continue
			}
			var event c.TimelineEvent
			if err := json.Unmarshal([]byte(frame.Data), &event); err != nil || event.ManagedJob == nil || strings.Contains(frame.Data, "printf") || strings.Contains(frame.Data, "sleep") {
				t.Fatal("invalid job frame", err)
			}
			if string(event.ManagedJob.Status) == status {
				return *event.ManagedJob
			}
		}
	}
}
