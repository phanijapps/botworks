package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	c "zbot/daemon/apiclient"
)

func TestConnectorLifecycleCLIUsesSavedPreviewAndOperatorToken(t *testing.T) {
	t.Setenv("ZBOT_API_TOKEN", "fixture-operator")
	input := c.ConnectorLifecycleInput{Action: "disconnect", Scope: "connection", TargetId: "account-a"}
	preview := c.ConnectorLifecyclePreview{Input: input, Revision: strings.Repeat("a", 64)}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-operator" {
			t.Error("missing operator token")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/preview"):
			var got c.ConnectorLifecycleInput
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got.TargetId != input.TargetId {
				t.Errorf("unexpected lifecycle preview: %+v %v", got, err)
			}
			_ = json.NewEncoder(w).Encode(preview)
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/operations/remove-one"):
			var got c.ConnectorLifecycleApply
			if err := json.NewDecoder(r.Body).Decode(&got); err != nil || got.Revision != preview.Revision || got.Input.TargetId != input.TargetId {
				t.Errorf("CLI failed to apply the saved revision: %+v %v", got, err)
			}
			_ = json.NewEncoder(w).Encode(c.ConnectorLifecycleOperation{OperationId: "remove-one", LocalStatus: "applied"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	client, err := newGenAPI(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	provider := func() API { return client }
	cmd := rootCmd(provider)
	var saved bytes.Buffer
	cmd.SetOut(&saved)
	cmd.SetArgs([]string{"connectors", "preview", "disconnect", "connection", "account-a"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	cmd = rootCmd(provider)
	cmd.SetIn(strings.NewReader(saved.String()))
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetArgs([]string{"connectors", "apply", "remove-one", "-"})
	if err := cmd.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := localConnectorOperator("https://192.0.2.1"); err == nil {
		t.Fatal("remote endpoint could receive the operator token")
	}
}
