package apiconformance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	c "zbot/daemon/apiclient"
)

// scenarioResearchDelegation (40): a research run whose scripted model
// delegates a review to a described agent — `karta delegate run` starts a
// CHILD: a separate execution in the same session under that agent, with
// its own context; `karta delegate wait` returns its answer; the
// delegation is on the Timeline. The proof that the wiring reaches the
// product: the config's hold, the roster, the engine, the rows.

// delegationChildMark ends a child's system prompt (the engine's own words).
const delegationChildMark = "You are a delegated specialist in a Karta session."

var delegationID = regexp.MustCompile(`(exec-child-[\w-]+)`)

type delegationModel struct {
	mu          sync.Mutex
	parentCalls int
	childCalls  int
}

func (m *delegationModel) counts() (int, int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.parentCalls, m.childCalls
}

func startDelegationModel() (*httptest.Server, *delegationModel) {
	m := &delegationModel{}
	call := func(id, command string) []map[string]any {
		return []map[string]any{{"id": id, "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]any{"command": command, "description": "test"})}}}
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			if strings.HasSuffix(r.URL.Path, "/models") {
				w.Header().Set("Content-Type", "application/json")
				if _, err := w.Write([]byte(`{"object":"list","data":[{"id":"m","object":"model"}]}`)); err != nil {
					return
				}
				return
			}
			http.Error(w, "not a chat completion", http.StatusNotFound)
			return
		}
		var req struct {
			Messages []struct {
				Role       string `json:"role"`
				Content    string `json:"content"`
				ToolCallID string `json:"tool_call_id"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		child, lastTool := false, ""
		for _, msg := range req.Messages {
			if msg.Role == "system" && strings.Contains(msg.Content, delegationChildMark) {
				child = true
			}
			if msg.Role == "tool" {
				lastTool = msg.Content
			}
		}
		if child {
			m.childCalls++
			writeCompletion(w, "the review: three flaws", nil, "stop")
			return
		}
		m.parentCalls++
		switch m.parentCalls {
		case 1:
			writeCompletion(w, "", call("c_run", "karta delegate run --agent reviewer-agent -- review the plan"), "tool_calls")
		case 2:
			id := delegationID.FindString(lastTool)
			if id == "" {
				http.Error(w, "no child id in the run's result", http.StatusInternalServerError)
				return
			}
			writeCompletion(w, "", call("c_wait", "karta delegate wait "+id+" --timeout 60"), "tool_calls")
		default:
			writeCompletion(w, "root: got the review", nil, "stop")
		}
	})), m
}

func scenarioResearchDelegation(ctx context.Context, d *Driver) error {
	defer func() { _ = os.Remove(filepath.Join(d.daemon.home, "config", "providers", "fake.yaml")) }()
	srv, model := startDelegationModel()
	defer srv.Close()
	if err := oneSchemaProvider(d, srv.URL); err != nil {
		return err
	}
	if err := waitForProvider(ctx, d, "fake", srv.URL); err != nil {
		return err
	}
	title := "delegated review"
	created, err := d.Client.CreateSessionWithResponse(ctx, c.CreateSessionJSONRequestBody{Title: &title})
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	if created.JSON201 == nil {
		return fmt.Errorf("create session: status %s", status(created.HTTPResponse))
	}
	session := created.JSON201.Id
	r, err := d.Client.SendChatMessageWithResponse(ctx, c.SendChatMessageJSONRequestBody{Model: "fake/m", Text: "get the plan reviewed", SessionId: &session})
	if err != nil {
		return fmt.Errorf("send: %w", err)
	}
	if r.JSON200 == nil {
		if r.JSON502 != nil {
			return fmt.Errorf("the research run failed: %s", r.JSON502.Error.Message)
		}
		return fmt.Errorf("status %s", status(r.HTTPResponse))
	}
	var runRow, waitRow, rootAnswer string
	for _, m := range r.JSON200.Messages {
		if m.ToolName != nil && *m.ToolName == "delegate_run" {
			runRow = m.Content
		}
		if m.ToolName != nil && *m.ToolName == "delegate_wait" {
			waitRow = m.Content
		}
		if m.Role == "assistant" && (m.ToolCalls == nil || *m.ToolCalls == "") && m.Content != "" {
			rootAnswer = m.Content
		}
	}
	if !strings.Contains(runRow, "started exec-child-") || !strings.Contains(waitRow, "the review: three flaws") || !strings.Contains(rootAnswer, "root: got the review") {
		return fmt.Errorf("run = %q; wait = %q; root answer = %q", runRow, waitRow, rootAnswer)
	}
	parentCalls, childCalls := model.counts()
	if parentCalls != 3 || childCalls != 1 {
		return fmt.Errorf("model calls: parent %d, child %d; want 3 and 1", parentCalls, childCalls)
	}
	return delegationOverAPI(ctx, d, session)
}

// delegationOverAPI reads what a client reads: the session's state (the
// child execution tied to the root's) and the events stream's replay (the
// two delegation events naming the child). Nothing reaches into the
// daemon's database: a client sees a process, not a function.
func delegationOverAPI(ctx context.Context, d *Driver, session string) error {
	state, err := d.Client.GetSessionStateWithResponse(ctx, session)
	if err != nil || state.JSON200 == nil {
		return fmt.Errorf("the session's state: %w (status %s)", err, status(state.HTTPResponse))
	}
	var child *c.SessionExecution
	if state.JSON200.Executions == nil {
		return fmt.Errorf("the session's state lists no execution")
	}
	execs := *state.JSON200.Executions
	for i := range execs {
		e := &execs[i]
		if e.ParentId != nil && *e.ParentId == "exec-root-"+session && e.Role == "delegated" {
			if child != nil {
				return fmt.Errorf("two children under the root: %s, %s", child.Id, e.Id)
			}
			child = e
		}
	}
	if child == nil {
		return fmt.Errorf("the session's state holds no child execution under the root: %+v", execs)
	}
	if child.Agent != "reviewer-agent" || child.Status != "completed" {
		return fmt.Errorf("the child %s: agent %q, status %q", child.Id, child.Agent, child.Status)
	}
	frames, errs, stop, err := d.Stream(ctx, session)
	if err != nil {
		return err
	}
	defer stop()
	seen := map[string]bool{}
	for {
		select {
		case f, open := <-frames:
			if !open {
				return fmt.Errorf("the stream closed before its replay ended: %v", seen)
			}
			if (f.Event == "delegation_started" || f.Event == "delegation_completed") && strings.Contains(f.Data, child.Id) {
				seen[f.Event] = true
			}
			if f.Event == "replay_done" {
				if seen["delegation_started"] && seen["delegation_completed"] {
					return nil
				}
				return fmt.Errorf("the replayed stream lacks a delegation event naming the child: %v", seen)
			}
		case err := <-errs:
			return fmt.Errorf("the events stream: %w", err)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}
