//go:build unix

package apiconformance

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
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

func TestConnectorReplyRoundTripOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	registration := replyTestRegistration(t, root, public)
	credentials := make(map[string]connectorTestCredential)
	first := connectorTestToken(t, credentials, "sender", "acct-a")
	reconciler := connectorTestToken(t, credentials, "observer", "acct-a")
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
	provider := newReplyTestProvider(t, private)
	defer provider.server.Close()
	replyJobWorker(ctx, t, workerURL, first, http.MethodPut, connectorPrefix+"/manifest",
		map[string]any{"protocol_version": 1, "event_types": []string{"message.received"}, "job_kinds": []string{"reply"}}, 200, nil)

	for _, test := range []struct{ id, action string }{{"happy", "send"}, {"lost-result", "crash"}, {"sealed", "crash-before-provider"}} {
		_, status := connectorEventRequest(ctx, t, workerURL, first, test.id, fixtureConnectorEvent("Connector reply "+test.id))
		if status != 202 {
			t.Fatalf("accept %s: %d", test.id, status)
		}
		job := awaitReplyJob(ctx, t, workerURL, first, test.id)
		runReplyWorker(ctx, t, root, workerURL, provider.server.URL, first, job, test.action)
		if strings.HasPrefix(test.action, "crash") {
			restartConnectorDaemon(ctx, t, d)
			awaitJobStatus(ctx, t, workerURL, reconciler, job, "unknown")
			replyJobWorker(ctx, t, workerURL, first, http.MethodPut, connectorPrefix+"/manifest",
				map[string]any{"protocol_version": 1, "event_types": []string{"message.received"}, "job_kinds": []string{"reply"}}, 200, nil)
			replyJobWorker(ctx, t, workerURL, first, http.MethodPost, connectorPrefix+"/jobs/claim",
				map[string]string{"claim_id": "no-resend", "mode": "execute"}, 204, nil)
			if test.action == "crash-before-provider" {
				runReplyWorker(ctx, t, root, workerURL, provider.server.URL, reconciler, job, "seal")
				replyJobWorker(ctx, t, provider.server.URL, "", http.MethodPost, "/send", map[string]any{
					"job": job, "attempt": 1,
				}, http.StatusConflict, nil)
				runReplyWorker(ctx, t, root, workerURL, provider.server.URL, first, job, "send")
			} else {
				runReplyWorker(ctx, t, root, workerURL, provider.server.URL, reconciler, job, "reconcile")
			}
		}
		awaitJobStatus(ctx, t, workerURL, first, job, "succeeded")
		if got := provider.count(job); got != 1 {
			t.Fatalf("provider effect count for %s: %d", job, got)
		}
	}
}

func replyTestRegistration(t *testing.T, root string, key ed25519.PublicKey) map[string]json.RawMessage {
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
	record["synthetic_reply_evidence_key"] = base64.RawURLEncoding.EncodeToString(key)
	record["grants"].(map[string]any)["job_kinds"] = []string{"reply"}
	record["limits"].(map[string]any)["lease_seconds"] = 4
	routes["synthetic-inbox"]["reply_mode"] = "same_origin"
	registration["connections"] = json.RawMessage(mustJSON(connections))
	registration["routes"] = json.RawMessage(mustJSON(routes))
	return registration
}

type replyTestProvider struct {
	mu       sync.Mutex
	server   *httptest.Server
	sends    map[string]int
	attempts map[string]int
	sealed   map[string]map[int]bool
}

func newReplyTestProvider(t *testing.T, key ed25519.PrivateKey) *replyTestProvider {
	t.Helper()
	provider := &replyTestProvider{sends: make(map[string]int), attempts: make(map[string]int), sealed: make(map[string]map[int]bool)}
	provider.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Job     string
			Attempt int
			Payload c.ConnectorWorkerClaimedJob_Payload
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			http.Error(w, "bad fixture", 400)
			return
		}
		provider.mu.Lock()
		defer provider.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		output := map[string]string{"provider_receipt_id": "fake-receipt"}
		switch r.URL.Path {
		case "/send":
			if provider.sealed[input.Job][input.Attempt] {
				http.Error(w, "this attempt is sealed", http.StatusConflict)
				return
			}
			if input.Payload.Target.ConversationId != "group-a" || input.Payload.Target.ReplyToMessageId != "p1" ||
				input.Payload.Text == nil || *input.Payload.Text != "Connector lead finished." {
				http.Error(w, "destination or reply changed", 400)
				return
			}
			provider.sends[input.Job]++
			provider.attempts[input.Job] = input.Attempt
		case "/lookup":
			if provider.sends[input.Job] == 0 || provider.attempts[input.Job] != input.Attempt {
				http.Error(w, "missing effect evidence", 404)
				return
			}
			statement := fmt.Sprintf("karta-synthetic-reply-v1\n%s\n%d\ncommitted\nfake-receipt", input.Job, input.Attempt)
			output["evidence_ref"] = base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(statement)))
			output["outcome"] = "confirmed_succeeded"
		case "/seal":
			if provider.sends[input.Job] != 0 {
				http.Error(w, "provider already committed the effect", http.StatusConflict)
				return
			}
			if provider.sealed[input.Job] == nil {
				provider.sealed[input.Job] = make(map[int]bool)
			}
			provider.sealed[input.Job][input.Attempt] = true
			statement := fmt.Sprintf("karta-synthetic-reply-v1\n%s\n%d\nsealed_unsent\n", input.Job, input.Attempt)
			output = map[string]string{"outcome": "confirmed_unsent", "evidence_ref": base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, []byte(statement)))}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(output)
	}))
	return provider
}

func (p *replyTestProvider) count(job string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sends[job]
}

func runReplyWorker(ctx context.Context, t *testing.T, root, worker, provider, token, job, action string) {
	t.Helper()
	input := map[string]string{"worker": worker, "provider": provider, "token": token, "job": job, "action": action, "claim": job + "-" + action}
	command := exec.CommandContext(ctx, "python3", filepath.Join(root, "apiconformance", "testdata", "connector_reply_worker.py"))
	command.Stdin = strings.NewReader(mustJSON(input))
	output, err := command.CombinedOutput()
	var exit *exec.ExitError
	crashing := strings.HasPrefix(action, "crash")
	if crashing && errors.As(err, &exit) && exit.ExitCode() == 23 {
		return
	}
	if err != nil || crashing {
		t.Fatalf("reply worker %s: %v %s", action, err, bytes.ReplaceAll(output, []byte(token), []byte("[redacted]")))
	}
}

func replyJobWorker(ctx context.Context, t *testing.T, worker, token, method, path string, body any, want int, out any) {
	t.Helper()
	var data string
	if body != nil {
		data = mustJSON(body)
	}
	request, err := http.NewRequestWithContext(ctx, method, worker+path, strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != want {
		t.Fatalf("%s %s: status %d, want %d", method, path, response.StatusCode, want)
	}
	if out != nil {
		if err := json.NewDecoder(response.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
}

func awaitReplyJob(ctx context.Context, t *testing.T, worker, token, event string) string {
	t.Helper()
	row := awaitConnectorReceipt(ctx, t, worker, token, event, c.ConnectorWorkerReceiptStatusCompleted)
	for until := time.Now().Add(6 * time.Second); time.Now().Before(until); {
		if row.JobId != nil {
			return *row.JobId
		}
		time.Sleep(50 * time.Millisecond)
		replyJobWorker(ctx, t, worker, token, http.MethodGet, connectorPrefix+"/events/"+event, nil, 200, &row)
	}
	t.Fatal("completed run did not materialize a reply job")
	return ""
}

func awaitJobStatus(ctx context.Context, t *testing.T, worker, token, job, want string) {
	t.Helper()
	var row c.ConnectorWorkerJobStatus
	for until := time.Now().Add(8 * time.Second); time.Now().Before(until); {
		replyJobWorker(ctx, t, worker, token, http.MethodGet, connectorPrefix+"/jobs/"+job, nil, 200, &row)
		if string(row.Status) == want {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("job status %s, want %s", row.Status, want)
}

func assertGeneralJobRouteAbsent(ctx context.Context, t *testing.T, address, token string) {
	t.Helper()
	body := strings.NewReader(`{"claim_id":"absent","mode":"execute"}`)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address+connectorPrefix+"/jobs/claim", body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	// The embedded product UI handles unknown paths with a GET-only fallback.
	if response.StatusCode != http.StatusNotFound && response.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("general listener handled a connector-only job claim: %d", response.StatusCode)
	}
}
