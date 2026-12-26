//go:build unix

package connectorworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	operator "zbot/daemon/server/apigen"
	api "zbot/daemon/server/apigen/worker"
	"zbot/zh/domain"
)

func TestEchoPackageImportAndAction(t *testing.T) {
	const id = "echo"
	example := filepath.Join("..", "..", "scripts", "connectors")
	archive, err := os.ReadFile(filepath.Join(example, "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	router, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
	defer stop()
	review, err := lifecycle.ReviewArchive(t.Context(), archive)
	if err != nil || review.Id != id {
		t.Fatalf("review Echo: %v", err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatal(err)
	}
	inventory, err := lifecycle.Inventory(t.Context())
	if err != nil || len(inventory.Apps) != 1 || len(inventory.Apps[0].Connections) != 1 || inventory.Apps[0].Connections[0].Enabled {
		t.Fatalf("Echo should be imported disabled: %v", err)
	}
	summaries, err := lifecycle.Summaries(t.Context())
	if err != nil || len(summaries.Apps) != 1 || summaries.Apps[0].Id != id || summaries.Apps[0].Enabled {
		t.Fatalf("disabled Echo summary: %+v %v", summaries, err)
	}
	workerPath := filepath.Join(home, "connectors", id, review.Commit, "worker.py")
	source, err := os.ReadFile(filepath.Join(example, id, "worker.py"))
	if err != nil {
		t.Fatal(err)
	}
	installed, err := os.ReadFile(workerPath)
	if err != nil || !bytes.Equal(source, installed) {
		t.Fatalf("archive does not match worker source: %v", err)
	}

	// Explicitly approve only Echo's read action in this disposable test home.
	registration, err := readSnapshot(home)
	if err != nil {
		t.Fatal(err)
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Fatal(err)
	}
	record := registration.Connections[id]
	record.Generation++
	record.Enabled = true
	record.Grants.JobKinds = []api.ConnectorWorkerJobKind{api.Action}
	record.ActionGrants = []actionGrant{{Operation: api.ConnectorWorkerActionVersion{Name: "echo.text", Version: 1}, Agent: "lead", Scope: "local", Revision: 1}}
	registration.Connections[id] = record
	registration.Launches[id] = launch{Definition: id, Approved: true, Executable: python, Args: []string{"-B", workerPath}}
	token := testCredential(registration, "echo-worker", id, 43)
	credentialRecord := registration.Credentials["echo-worker"]
	credentialRecord.Generation = record.Generation
	registration.Credentials["echo-worker"] = credentialRecord
	saveSnapshot(t, home, registration)
	summaries, err = lifecycle.Summaries(t.Context())
	if err != nil || len(summaries.Apps) != 1 || !summaries.Apps[0].Enabled {
		t.Fatalf("enabled Echo summary: %+v %v", summaries, err)
	}

	server := httptest.NewServer(router)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	launchDoc, err := json.Marshal(map[string]string{"worker": server.URL, "connection": id, "token": token})
	if err != nil {
		t.Fatal(err)
	}
	command := exec.CommandContext(ctx, python, "-B", workerPath, "--once")
	command.Stdin = bytes.NewReader(launchDoc)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()

	waitForEchoAnnouncement(t, ctx, router, token)
	request := json.RawMessage(`{"connection":"echo","scope":"local","operation":{"name":"echo.text","version":1},"input":{"text":"Hello Karta 🌿\nsecond line"}}`)
	result, err := lifecycle.InvokeAction(ctx, domain.ConnectorActionCall{
		Execution: "echo-test", Invocation: "call-one", Agent: "lead", RootAgent: "lead", Request: request,
	})
	var output map[string]string
	if err != nil || json.Unmarshal(result, &output) != nil || len(output) != 1 || output["text"] != "Hello Karta 🌿\nsecond line" {
		t.Fatalf("Echo action did not preserve the text: %v %s", err, result)
	}
	if err := <-done; err != nil {
		t.Fatalf("Echo worker failed: %v %s", err, stderr.String())
	}
}

func waitForEchoAnnouncement(t *testing.T, ctx context.Context, router http.Handler, token string) {
	t.Helper()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	for {
		response := workerRequest(router, "GET", selfPath, token, "")
		var profile api.ConnectorWorkerSelf
		if response.Code == 200 && json.Unmarshal(response.Body.Bytes(), &profile) == nil &&
			hasAction(profile.Capabilities, api.ConnectorWorkerActionVersion{Name: "echo.text", Version: 1}) {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("Echo worker never announced its action")
		case <-tick.C:
		}
	}
}

func TestInstallApprovedEchoAndUsageGuide(t *testing.T) {
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"lead", "missing"} {
		t.Run(agent, func(t *testing.T) {
			home := t.TempDir()
			ledger := eventTestLedger(t, home)
			router, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
			defer stop()
			server := httptest.NewServer(router)
			defer server.Close()
			if err := lifecycle.ConfigureManagedWorkers(t.Context(), server.URL); err != nil {
				t.Fatal(err)
			}
			defer lifecycle.StopManagedWorkers()
			review, err := lifecycle.ReviewArchive(t.Context(), archive)
			if err != nil || review.Activation == nil || !review.Activation.IntegrityRecorded {
				t.Fatalf("activation review: %v", err)
			}
			grant := operator.ConnectorActivation{Agent: agent, Scope: "local"}
			installed, err := lifecycle.InstallApprovedPackage(t.Context(), review.ReviewId, review.Commit, &grant)
			want := operator.ConnectorPackageReviewActivationResult("failed")
			if agent == "lead" {
				want = "enabled"
			}
			if err != nil || installed.ActivationResult == nil || *installed.ActivationResult != want {
				t.Fatalf("install activation: %+v %v", installed, err)
			}
			inventory, err := lifecycle.Inventory(t.Context())
			if err != nil || len(inventory.Apps) != 1 {
				t.Fatalf("inventory: %v", err)
			}
			app := inventory.Apps[0]
			if app.Version == nil || *app.Version != "1.0.0" || app.Documentation == nil || !strings.Contains(*app.Documentation, "echo.text") || app.Connections[0].Enabled != (agent == "lead") {
				t.Fatalf("installed connector or guide missing: %+v", app)
			}
			if agent == "lead" && app.Connections[0].WorkerStatus != "manifest_received" {
				t.Fatal("worker did not announce")
			}
			repeated, err := lifecycle.InstallApprovedPackage(t.Context(), review.ReviewId, review.Commit, &grant)
			if err != nil || repeated.ActivationResult == nil || *repeated.ActivationResult != want {
				t.Fatalf("repeat approval: %v", err)
			}
			if _, err := lifecycle.InstallApprovedPackage(t.Context(), review.ReviewId, review.Commit, &operator.ConnectorActivation{Agent: "lead", Scope: "other"}); !errors.Is(err, ErrPackageConflict) {
				t.Fatalf("changed approval accepted: %v", err)
			}
		})
	}
}

func TestManagedEchoActivation(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "pinned"
		if legacy {
			name = "legacy"
		}
		t.Run(name, func(t *testing.T) { testManagedEchoActivation(t, legacy) })
	}
}

func testManagedEchoActivation(t *testing.T, legacy bool) {
	t.Helper()
	archive, err := os.ReadFile(filepath.Join("..", "..", "scripts", "connectors", "echo.zip"))
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	router, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{}, nil)
	defer stop()
	server := httptest.NewServer(router)
	defer server.Close()
	if err := lifecycle.ConfigureManagedWorkers(t.Context(), server.URL); err != nil {
		t.Fatal(err)
	}
	defer lifecycle.StopManagedWorkers()
	review, err := lifecycle.ReviewArchive(t.Context(), archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatal(err)
	}
	if legacy {
		provenance := filepath.Join(home, "connectors", "echo", review.Commit, packageProvenance)
		original, err := json.Marshal(map[string]string{"sha256": review.Commit})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(provenance, original, 0o600); err != nil {
			t.Fatal(err)
		}
		registration, err := readSnapshot(home)
		if err != nil {
			t.Fatal(err)
		}
		registration.Credentials = nil
		entry := registration.Apps["echo"]
		entry.Package = nil
		registration.Apps["echo"] = entry
		saveSnapshot(t, home, registration)
	}
	inventory, err := lifecycle.Inventory(t.Context())
	if err != nil || inventory.Apps[0].Connections[0].Activation == nil || inventory.Apps[0].Connections[0].Enabled ||
		inventory.Apps[0].Connections[0].Activation.IntegrityRecorded == legacy {
		t.Fatalf("disabled Echo should offer activation: %v %+v", err, inventory)
	}
	if err := lifecycle.Activate(t.Context(), "echo", operator.ConnectorActivation{Agent: "missing", Scope: "local"}); !errors.Is(err, ErrLifecycleInvalid) {
		t.Fatalf("accepted an unavailable agent: %v", err)
	}
	input := operator.ConnectorActivation{Agent: "lead", Scope: "local"}
	if !legacy {
		path := filepath.Join(home, "connectors", "echo", review.Commit, "worker.py")
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# changed"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := lifecycle.Activate(t.Context(), "echo", input); !errors.Is(err, ErrPackageIntegrity) {
			t.Fatalf("modified pinned package activation returned %v", err)
		}
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := lifecycle.Activate(t.Context(), "echo", input); err != nil {
		t.Fatalf("activate Echo: %v", err)
	}
	if err := lifecycle.Activate(t.Context(), "echo", input); err != nil {
		t.Fatalf("repeat activation: %v", err)
	}
	inventory, err = lifecycle.Inventory(t.Context())
	if err != nil || !inventory.Apps[0].Connections[0].Enabled || inventory.Apps[0].Connections[0].WorkerStatus != "manifest_received" {
		t.Fatalf("Echo is not ready: %v %+v", err, inventory)
	}
	result, err := lifecycle.InvokeAction(t.Context(), domain.ConnectorActionCall{
		Execution: "managed-echo", Invocation: "call-one", Agent: "lead", RootAgent: "lead",
		Request: json.RawMessage(`{"connection":"echo","scope":"local","operation":{"name":"echo.text","version":1},"input":{"text":"Hello Karta"}}`),
	})
	if err != nil || string(result) != `{"text":"Hello Karta"}` {
		t.Fatalf("managed Echo result: %v %s", err, result)
	}
	if !legacy {
		preview, err := lifecycle.Preview(t.Context(), operator.ConnectorLifecycleInput{Action: operator.Disable, Scope: operator.Connection, TargetId: "echo"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := lifecycle.Apply(t.Context(), "disable-managed-echo", operator.ConnectorLifecycleApply{Input: preview.Input, Revision: preview.Revision}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			lifecycle.worker.mu.Lock()
			stopped := lifecycle.managed.processes["echo"] == nil
			lifecycle.worker.mu.Unlock()
			if stopped {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("disabled Echo did not stop")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := lifecycle.Activate(t.Context(), "echo", input); err != nil {
			t.Fatalf("could not re-enable after cutoff: %v", err)
		}
	}
	lifecycle.StopManagedWorkers()
	inventory, err = lifecycle.Inventory(t.Context())
	if err != nil || inventory.Apps[0].Connections[0].Enabled {
		t.Fatalf("stopped worker remained enabled: %v %+v", err, inventory)
	}
}
