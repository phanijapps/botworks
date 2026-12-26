package apiconformance

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGoalStdioOnProduct(t *testing.T) {
	if !optIn() || Target() != "product" {
		t.Skip("requires product conformance")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	root, err := DaemonDir()
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(t.TempDir(), "zbot")
	build := exec.CommandContext(ctx, "go", "build", "-o", cli, "./cmd/zbot")
	build.Dir = filepath.Join(root, "..", "agent-jk")
	build.Env = append(os.Environ(), "GOWORK=off")
	if log, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build CLI: %v\n%s", err, log)
	}
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.WithoutCancel(t.Context())) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":128000}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "could not read prompt", http.StatusBadRequest)
			return
		}
		if strings.Contains(string(body), "wait for cancellation") {
			select {
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
				writeCompletion(w, "cancellation timed out", nil, "stop")
			}
			return
		}
		writeCompletion(w, "fixture answer", nil, "stop")
	}))
	defer model.Close()
	if err := oneSchemaProvider(driver, model.URL); err != nil {
		t.Fatal(err)
	}
	if err := waitForProvider(ctx, driver, "fake", model.URL); err != nil {
		t.Fatal(err)
	}
	client := exec.CommandContext(ctx, "python3", filepath.Join(root, "apiconformance", "testdata", "goal_stdio.py"), cli, d.Address())
	if out, err := client.CombinedOutput(); err != nil {
		t.Fatalf("Python stdio client: %v\n%s", err, out)
	}
}
