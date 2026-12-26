//go:build unix

package apiconformance

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"

	"testing"
	"time"
	"zbot/daemon/apiclient"
)

func TestConnectorDesktopSessionOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	const ticket = "fixture-ticket-not-an-operator-secret"
	t.Setenv("KARTA_DESKTOP_CONNECTOR_TICKET", ticket)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	d := StartDaemon(ctx, t)
	defer d.Stop(context.WithoutCancel(ctx))
	client := &http.Client{Timeout: 5 * time.Second}
	var session string
	const reviewZIP = "/api/admin/connectors/packages/review-zip"
	request := func(method, path, origin, body string, want int) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, method, d.Address()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if path == reviewZIP {
			req.Header.Set("Content-Type", "application/zip")
		} else if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		if session != "" {
			req.Header.Set("X-Karta-Connector-Session", session)
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d, err %v", method, path, res.StatusCode, want, err)
		}
		return res, raw
	}

	digest := sha256.Sum256([]byte(ticket))
	// The product keeps booting after /healthz first answers — the memory
	// store and the graph open behind it — so a probe can stall past a
	// client's timeout while the machine is busy. Ask until it answers,
	// within a bound, as StartDaemon does for the first answer.
	var health *http.Response
	for start := time.Now(); ; {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, d.Address()+"/healthz", nil)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Do(req)
		if err == nil && res.StatusCode == http.StatusOK {
			health = res
			break
		}
		if res != nil {
			_ = res.Body.Close()
		}
		if time.Since(start) > 30*time.Second {
			t.Fatalf("the product's /healthz did not answer within 30s of starting: status %v, err %v", res, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	defer health.Body.Close()
	if health.Header.Get("X-Karta-Desktop-Proof") != hex.EncodeToString(digest[:]) {
		t.Fatal("desktop startup proof missing")
	}
	const root = "/api/admin/connectors"
	const bootstrap = `{"ticket":"fixture-ticket-not-an-operator-secret"}`
	request(http.MethodGet, root, "", "", 403)
	request(http.MethodPost, reviewZIP, d.Address(), "invalid zip", 403)
	request(http.MethodPost, root+"/desktop-session", "http://localhost:1", bootstrap, 403)
	response, raw := request(http.MethodPost, root+"/desktop-session", d.Address(), bootstrap, 200)
	var opened struct {
		Session string `json:"session"`
	}
	if response.Header.Get("Set-Cookie") != "" || json.Unmarshal(raw, &opened) != nil || opened.Session == "" {
		t.Fatal("desktop did not obtain an explicit origin-scoped session")
	}
	session = opened.Session

	request(http.MethodPost, root+"/desktop-session", d.Address(), bootstrap, 403)
	request(http.MethodGet, root, "", "", 200)
	request(http.MethodPost, root+"/packages/review", "http://localhost:1", `{"git_url":"file:///tmp/connector"}`, 403)
	request(http.MethodPost, root+"/packages/review", d.Address(), `{"git_url":"file:///tmp/connector"}`, 400)
	request(http.MethodPost, reviewZIP, "http://localhost:1", "invalid zip", 403)
	request(http.MethodPost, reviewZIP, d.Address(), "invalid zip", 400)

	archive := desktopConnectorZIP(t)
	_, preview := request(http.MethodPost, reviewZIP, d.Address(), string(archive), 200)
	var review apiclient.ConnectorPackageReview
	sum := sha256.Sum256(archive)
	if err := json.Unmarshal(preview, &review); err != nil || review.Commit != hex.EncodeToString(sum[:]) || review.GitUrl != nil || review.Id != "fixture-zip" {
		t.Fatalf("ZIP review did not describe the selected bytes: %v", err)
	}
	approval, err := json.Marshal(apiclient.ConnectorPackageApproval{Commit: review.Commit})
	if err != nil {
		t.Fatal(err)
	}
	_, inventory := request(http.MethodGet, root, "", "", 200)
	if bytes.Contains(inventory, []byte(review.Id)) {
		t.Fatal("review registered a connector before confirmation")
	}
	installPath := root + "/packages/" + review.ReviewId
	request(http.MethodPut, installPath, d.Address(), `{"commit":"`+strings.Repeat("0", 64)+`"}`, 409)
	request(http.MethodPut, installPath, d.Address(), string(approval), 200)
	request(http.MethodPut, installPath, d.Address(), string(approval), 200)
	_, inventory = request(http.MethodGet, root, "", "", 200)
	var installed apiclient.ConnectorInventory
	if err := json.Unmarshal(inventory, &installed); err != nil || len(installed.Apps) != 1 ||
		len(installed.Apps[0].Connections) != 1 || installed.Apps[0].Connections[0].Enabled {
		t.Fatalf("ZIP did not create exactly one disabled connection: %v", err)
	}
	previousSession := session
	session = ""
	response, raw = request(http.MethodGet, "/api/connectors", "", "", 200)
	var summaries apiclient.ConnectorSummaryList
	if err := json.Unmarshal(raw, &summaries); err != nil || len(summaries.Apps) != 1 || summaries.Apps[0].Id != review.Id || summaries.Apps[0].Enabled || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("read-only summary: %v", err)
	}
	if bytes.Contains(raw, []byte("connections")) || bytes.Contains(raw, []byte("action_grants")) {
		t.Fatal("summary leaked operator details")
	}
	request(http.MethodGet, root, "", "", 403)
	session = previousSession
	_, preview = request(http.MethodPost, reviewZIP, d.Address(), string(archive), 200)
	if err := json.Unmarshal(preview, &review); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, root+"/packages/"+review.ReviewId, d.Address(), string(approval), 409)

	// No explicit worker address was configured for this desktop launch.
	// Install Echo and exercise its managed local listener and worker.
	repo, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	echoZIP, err := os.ReadFile(filepath.Join(repo, "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	_, preview = request(http.MethodPost, reviewZIP, d.Address(), string(echoZIP), 200)
	if err := json.Unmarshal(preview, &review); err != nil || review.Id != "echo" {
		t.Fatalf("review Echo: %v", err)
	}
	if review.Activation == nil {
		t.Fatal("Echo review did not offer activation")
	}
	request(http.MethodPost, "/api/wards", d.Address(), `{"name":"echo-fixture","mode":"create"}`, 201)
	request(http.MethodPost, "/api/agents", d.Address(), `{"name":"echo-lead","type":"ward","ward":"echo-fixture"}`, 201)
	approval, err = json.Marshal(apiclient.ConnectorPackageApproval{Commit: review.Commit, Activation: &apiclient.ConnectorActivation{Agent: "echo-lead", Scope: "local", AutomaticStart: new(runtime.GOOS == "linux")}})
	if err != nil {
		t.Fatal(err)
	}
	_, raw = request(http.MethodPut, root+"/packages/"+review.ReviewId, d.Address(), string(approval), 200)
	var outcome apiclient.ConnectorPackageReview
	if err := json.Unmarshal(raw, &outcome); err != nil || outcome.ActivationResult == nil || *outcome.ActivationResult != "enabled" {
		t.Fatalf("install and enable: %v", err)
	}
	_, inventory = request(http.MethodGet, root, "", "", 200)
	if err := json.Unmarshal(inventory, &installed); err != nil {
		t.Fatal(err)
	}
	var ready bool
	for _, app := range installed.Apps {
		if app.Id == "echo" && len(app.Connections) == 1 {
			account := app.Connections[0]
			ready = app.Documentation != nil && strings.Contains(*app.Documentation, "echo.text") && account.Enabled && account.WorkerStatus == "manifest_received" &&
				len(account.ActionGrants) == 1 && account.ActionGrants[0].Agent == "echo-lead" && account.ActionGrants[0].Effective
		}
	}
	if !ready {
		t.Fatal("desktop-managed Echo did not announce its scoped action")
	}

	if runtime.GOOS != "linux" {
		return
	}
	var round atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)
			return
		}
		if round.Add(1)%2 == 1 {
			command := `karta connector call --json '{"connection":"echo","scope":"local","operation":{"name":"echo.text","version":1},"input":{"text":"resume proof"}}'`
			writeCompletion(w, "", []map[string]any{{"id": "echo-call", "type": "function", "function": map[string]any{"name": "bash", "arguments": mustJSON(map[string]string{"command": command, "description": "Invoke Echo"})}}}, "tool_calls")
			return
		}
		writeCompletion(w, "Echo completed", nil, "stop")
	}))
	defer model.Close()
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	if err := oneSchemaProvider(driver, model.URL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", model.URL); err != nil {
		t.Fatal(err)
	}
	callEcho := func() {
		t.Helper()
		created, err := driver.Client.CreateSessionWithResponse(ctx, apiclient.CreateSessionRequest{Agent: new("echo-lead")})
		if err != nil || created.JSON201 == nil {
			t.Fatalf("create assigned session: %v", err)
		}
		response, err := driver.Client.SendChatMessageWithResponse(ctx, apiclient.ChatSend{Model: "fake/m", SessionId: &created.JSON201.Id, Text: "Use Echo."})
		if err != nil || response.JSON200 == nil {
			t.Fatalf("Echo run: %v", err)
		}
		for _, message := range response.JSON200.Messages {
			if message.ToolName != nil && *message.ToolName == "karta_connector_action" && strings.Contains(message.Content, "resume proof") {
				return
			}
		}
		t.Fatal("Echo invocation result missing")
	}
	callEcho()
	reopen := func(abrupt bool) {
		t.Helper()
		restartConnectorProduct(ctx, t, d, abrupt)
		session = ""
		_, raw := request(http.MethodPost, root+"/desktop-session", d.Address(), bootstrap, 200)
		if err := json.Unmarshal(raw, &opened); err != nil || opened.Session == "" {
			t.Fatal("missing new desktop session")
		}
		session = opened.Session
	}
	waitEcho := func(want bool) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) {
			_, raw := request(http.MethodGet, root, "", "", 200)
			var current apiclient.ConnectorInventory
			if json.Unmarshal(raw, &current) == nil {
				for _, app := range current.Apps {
					if app.Id != "echo" || len(app.Connections) != 1 {
						continue
					}
					a := app.Connections[0]
					if a.Resume != nil && a.Resume.DesiredEnabled == want && a.Enabled == want && (!want || a.WorkerStatus == "manifest_received") {
						return
					}
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("Echo did not reach enabled=%v", want)
	}
	reopen(false)
	waitEcho(true)
	callEcho()
	reopen(true)
	waitEcho(true)
	callEcho()
	_, raw = request(http.MethodPost, root+"/lifecycle/preview", d.Address(), `{"action":"disable","scope":"connection","target_id":"echo"}`, 200)
	var plan apiclient.ConnectorLifecyclePreview
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	request(http.MethodPut, root+"/lifecycle/operations/disable-echo-resume", d.Address(), mustJSON(apiclient.ConnectorLifecycleApply{Input: plan.Input, Revision: plan.Revision}), 200)
	reopen(false)
	waitEcho(false)

}

func desktopConnectorZIP(t *testing.T) []byte {
	t.Helper()
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	manifest := `{"id":"fixture-zip","version":"1.0.0","runtime":"python","entrypoint":"worker.py","event_types":[],"job_kinds":[],
		"setup":{"schema_version":1,"label":"ZIP fixture","fields":[],"steps":[]}}`
	for name, value := range map[string]string{"connector.json": manifest, "worker.py": "raise RuntimeError('do not start on import')"} {
		file, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// restartConnectorProduct preserves the throwaway home and environment while
// replacing the actual product process, with both clean and abrupt exits.
func restartConnectorProduct(ctx context.Context, t *testing.T, d *Daemon, abrupt bool) {
	t.Helper()
	signal := syscall.SIGTERM
	if abrupt {
		signal = syscall.SIGKILL
	}
	if err := syscall.Kill(-d.cmd.Process.Pid, signal); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-d.done:
		if err != nil && !abrupt {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	previous := d.cmd
	command := exec.Command(previous.Path, previous.Args[1:]...)
	command.Dir, command.Env = previous.Dir, previous.Env
	log, err := os.OpenFile(d.logPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	command.Stdout, command.Stderr = log, log
	setProcessGroup(command)
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	d.cmd = command
	done := make(chan error, 1)
	d.done = done
	go func() { done <- command.Wait() }()
	if err := d.waitHealthy(ctx, t); err != nil {
		t.Fatal(err)
	}
}
