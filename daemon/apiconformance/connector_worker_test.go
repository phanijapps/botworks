//go:build unix

package apiconformance

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const connectorPrefix = "/api/connectors/v1"

type connectorTestCredential struct {
	Connection string `json:"connection_id"`
	Generation int    `json:"generation"`
	Verifier   string `json:"token_sha256"`
}

type connectorProbe struct {
	Address    string `json:"address"`
	Connection string `json:"connection"`
	Token      string `json:"token"`
	Event      string `json:"event"`
	Fresh      bool   `json:"fresh"`
}

func TestConnectorPortCollisionPreservesGeneralAPI(t *testing.T) {
	if !optIn() {
		t.Skip("requires daemon conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	d := startDaemonWithConfig(ctx, t, func(_, config string) (string, error) {
		prefix := "address: 127.0.0.1:"
		_, after, _ := strings.Cut(config, prefix)
		port, _, _ := strings.Cut(after, "\n")
		config = strings.Replace(config, prefix, "address: 0.0.0.0:", 1)
		return strings.Replace(config, "wards:\n", "  connector_address: 127.0.0.1:"+port+"\nwards:\n", 1), nil
	})
	defer d.Stop(context.WithoutCancel(ctx))
	connectorStatus(ctx, t, d.Address()+"/healthz", http.MethodGet, "", http.StatusOK)
	connectorStatus(ctx, t, d.Address()+connectorPrefix+"/self", http.MethodGet, "", http.StatusNotFound)
}

func TestLocalConnectorWorkers(t *testing.T) {
	if !optIn() {
		t.Skip("requires daemon conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	configFile, err := os.ReadFile(filepath.Join(root, "connectorworker", "testdata", "registrations.json"))
	if err != nil {
		t.Fatal(err)
	}
	var registration map[string]json.RawMessage
	if err := json.Unmarshal(configFile, &registration); err != nil {
		t.Fatal(err)
	}
	credentials := make(map[string]connectorTestCredential)
	tokenA := connectorTestToken(t, credentials, "python", "acct-a")
	tokenB := connectorTestToken(t, credentials, "node", "acct-b")
	var address string
	daemon := startDaemonWithConfig(ctx, t, func(home, config string) (string, error) {
		port, err := freePort()
		if err != nil {
			return "", err
		}
		address = fmt.Sprintf("127.0.0.1:%d", port)
		if err := writeConnectorTestRegistration(home, registration, credentials); err != nil {
			return "", err
		}
		// Exercise the real router in its wildcard posture. Both workers still
		// connect to a separate loopback-only server on another port.
		config = strings.Replace(config, "address: 127.0.0.1:", "address: 0.0.0.0:", 1)
		return strings.Replace(config, "wards:\n", "  connector_address: "+address+"\nwards:\n", 1), nil
	})
	stopped := false
	defer func() {
		if !stopped {
			daemon.Stop(context.WithoutCancel(ctx))
		}
	}()

	workerURL := "http://" + address
	a := connectorProbe{workerURL, "acct-a", tokenA, "message.received", true}
	b := connectorProbe{workerURL, "acct-b", tokenB, "resource.changed", true}
	runConnectorProbe(ctx, t, root, "python3", "connector_worker.py", a)
	runConnectorProbe(ctx, t, root, "node", "connector_worker.mjs", b)
	connectorStatus(ctx, t, workerURL+"/healthz", http.MethodGet, tokenA, 404)
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/events/event-1", http.MethodPut, tokenA, 415)
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/events/event-1", http.MethodGet, tokenA, 404)
	connectorStatus(ctx, t, daemon.Address()+connectorPrefix+"/events/event-1", http.MethodGet, tokenA, 404)
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/jobs/claim", http.MethodPost, tokenA, 415)
	connectorStatus(ctx, t, daemon.Address()+connectorPrefix+"/self", http.MethodGet, tokenA, 404)
	checkConnectorEventIntake(ctx, t, daemon, workerURL, tokenA, tokenB)

	delete(credentials, "python")
	if err := writeConnectorTestRegistration(daemon.home, registration, credentials); err != nil {
		t.Fatal(err)
	}
	connectorStatus(ctx, t, workerURL+connectorPrefix+"/self", http.MethodGet, tokenA, 401)
	b.Fresh = false
	runConnectorProbe(ctx, t, root, "node", "connector_worker.mjs", b)

	daemon.Stop(context.WithoutCancel(ctx))
	stopped = true
	connection, err := (&net.Dialer{Timeout: time.Second}).DialContext(ctx, "tcp", address)
	if err == nil {
		_ = connection.Close()
		t.Fatal("the worker port remained open after daemon shutdown")
	}
}

func checkConnectorEventIntake(ctx context.Context, t *testing.T, d *Daemon, workerURL, tokenA, tokenB string) {
	t.Helper()
	if Target() == "product" {
		checkConnectorDispatch(ctx, t, d, workerURL, tokenA, tokenB)
		return
	}
	_, status := connectorEventRequest(ctx, t, workerURL, tokenA, "fixture", fixtureConnectorEvent("headless fixture"))
	if status != http.StatusForbidden {
		t.Fatalf("without a ward vault: status %d, want 403", status)
	}
}

func restartConnectorDaemon(ctx context.Context, t *testing.T, d *Daemon) {
	t.Helper()
	old := d.cmd
	if err := old.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-d.done:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cmd := exec.Command(old.Path, old.Args[1:]...)
	cmd.Dir, cmd.Env, cmd.Stdout, cmd.Stderr = old.Dir, old.Env, old.Stdout, old.Stderr
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	d.cmd = cmd
	done := make(chan error, 1)
	d.done = done
	go func() { done <- cmd.Wait() }()
	if err := d.waitHealthy(ctx, t); err != nil {
		t.Fatal(err)
	}
}

func connectorTestToken(t *testing.T, credentials map[string]connectorTestCredential, worker, connection string) string {
	t.Helper()
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		t.Fatal(err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	sum := sha256.Sum256([]byte(token))
	credentials[worker] = connectorTestCredential{connection, 1, hex.EncodeToString(sum[:])}
	return token
}

func writeConnectorTestRegistration(home string, registration map[string]json.RawMessage, credentials map[string]connectorTestCredential) error {
	body, err := json.Marshal(credentials)
	if err != nil {
		return err
	}
	registration["credentials"] = body
	body, err = json.Marshal(registration)
	if err != nil {
		return err
	}
	dir := filepath.Join(home, "config", "connectors")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	temp := filepath.Join(dir, "registrations.next")
	if err := os.WriteFile(temp, body, 0o600); err != nil {
		return err
	}
	return os.Rename(temp, filepath.Join(dir, "registrations.json"))
}

func runConnectorProbe(ctx context.Context, t *testing.T, root, executable, file string, probe connectorProbe) {
	t.Helper()
	raw, err := json.Marshal(probe)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, executable, filepath.Join(root, "apiconformance", "testdata", file))
	cmd.Stdin = bytes.NewReader(raw)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s connector probe failed: %v\n%s", executable, err, bytes.ReplaceAll(output, []byte(probe.Token), []byte("[redacted]")))
	}
}

func connectorStatus(ctx context.Context, t *testing.T, url, method, token string, want int) {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	request.Close = true
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != want {
		t.Fatalf("%s %s returned %d, want %d", method, url, response.StatusCode, want)
	}
}
