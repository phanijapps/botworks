package apiconformance

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	c "zbot/daemon/apiclient"
)

// The generated client must see a passive status and the same fail-closed
// boundary on both binaries, without creating account state.
func TestChatGPTAccountReadiness(t *testing.T) {
	if !optIn() {
		t.Skip("requires real daemon conformance")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	d := StartDaemon(ctx, t)
	t.Cleanup(func() { d.Stop(context.Background()) })
	driver, err := NewDriver(d)
	if err != nil {
		t.Fatal(err)
	}
	status, err := driver.Client.GetChatGPTAccountStatusWithResponse(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.JSON200 == nil || !status.JSON200.Available || status.JSON200.Reason != nil || len(status.JSON200.Accounts) != 0 ||
		status.HTTPResponse.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected status: %s", status.Body)
	}
	name := "Invalid Name"
	begin, err := driver.Client.BeginChatGPTAuthorizationWithResponse(ctx, c.ChatGPTAuthorizationStart{
		Mode: c.Register, ProviderName: &name,
	})
	if err != nil {
		t.Fatal(err)
	}
	if begin.StatusCode() != http.StatusBadRequest {
		t.Fatalf("invalid authorization unexpectedly admitted: %s", begin.Body)
	}
	if _, err := os.Stat(filepath.Join(d.Home(), "config", "model-accounts", "chatgpt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readiness check created account storage: %v", err)
	}
}
