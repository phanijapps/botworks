package modelrouting

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"zbot/engine/einohand/lib/wardtest"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
)

// defaultSessionID is the eternal quick-chat conversation\'s id (the
// donor\'s chat.DefaultSessionID); a test-local name because no engine
// production code names it (reviewer P2-14).
const defaultSessionID = "default"

type allowedWardTool struct{}

func (allowedWardTool) Def() domain.Def { return domain.Def{Name: "ward_use"} }
func (allowedWardTool) Exec(context.Context, string) domain.Result {
	return domain.Result{Output: "entered"}
}

func localPolicyFixture(t *testing.T) (*wardtest.Provider, *store.Store) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "wards")
	prov, err := wardtest.New(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "private-ward", ".zbot")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("local_only: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(t.TempDir(), "policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return prov, db
}

func TestWardLocalPolicySurvivesLeavingAndChecksActiveHost(t *testing.T) {
	vault, db := localPolicyFixture(t)
	if _, err := db.EnsureSession("s", "research"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSessionWard("s", "private-ward"); err != nil {
		t.Fatal(err)
	}
	policy := WardLocalOnly(vault, db, func(string) string { return "" })
	if local, err := policy("s"); err != nil || !local {
		t.Fatalf("ward policy: %t %v", local, err)
	}
	if err := db.SetSessionWard("s", ""); err != nil {
		t.Fatal(err)
	}
	if local, err := policy("s"); err != nil || !local {
		t.Fatalf("lost local history restriction: %t %v", local, err)
	}
	if err := db.ClearSession("s"); err != nil {
		t.Fatal(err)
	}
	if local, err := policy("s"); err != nil || local {
		t.Fatalf("clear did not reset restriction: %t %v", local, err)
	}
	mismatch := WardLocalOnly(vault, db, func(string) string { return "private-ward" })
	if _, err := mismatch("s"); err == nil {
		t.Fatal("unbound active host accepted")
	}
}

func TestQuickChatLocalWardRequiresLocalModelAndTaintsSession(t *testing.T) {
	vault, db := localPolicyFixture(t)
	if _, err := db.EnsureSession(defaultSessionID, "chat"); err != nil {
		t.Fatal(err)
	}
	host := vault.NewHost()
	guard := wardGuard{inner: allowedWardTool{}, host: host, db: db, sessionID: defaultSessionID}
	if got := guard.Exec(t.Context(), `{"name":"private-ward"}`); got.Err == nil {
		t.Fatal("cloud chat entered local-only ward")
	}
	guard.local = true
	if got := guard.Exec(t.Context(), `{"name":"private-ward"}`); got.Err != nil {
		t.Fatal(got.Err)
	}
	catalog := providers.NewCatalog()
	local := providers.Provider{Name: "p", Type: "openai-compatible", BaseURL: "http://127.0.0.1:11434/v1"}
	catalog.Set("p", []providers.Model{{ID: "local", Tier: "local", ProviderFingerprint: providers.Fingerprint(local)}})
	policy := ChatLocalModelPolicy(host, db, catalog)
	if err := policy(defaultSessionID, local, "local"); err != nil {
		t.Fatal(err)
	}
	remote := local
	remote.BaseURL = "https://remote.example/v1"
	if err := policy(defaultSessionID, remote, "local"); err == nil {
		t.Fatal("tainted quick chat sent to changed remote endpoint")
	}
}

func TestNonDefaultLeanSessionRetainsLocalRestrictionAfterSwitch(t *testing.T) {
	vault, db := localPolicyFixture(t)
	if _, err := db.EnsureSession("external-chat", "chat"); err != nil {
		t.Fatal(err)
	}
	host := vault.NewHost()
	guard := wardGuard{inner: allowedWardTool{}, host: host, db: db, sessionID: "external-chat", local: true}
	if got := guard.Exec(t.Context(), `{"name":"private-ward"}`); got.Err != nil {
		t.Fatal(got.Err)
	}
	if got := guard.Exec(t.Context(), `{"name":"public-ward"}`); got.Err != nil {
		t.Fatal(got.Err)
	}
	local, err := db.SessionLocalOnly("external-chat")
	if err != nil || !local {
		t.Fatalf("non-default session not restricted: %t %v", local, err)
	}
	if got := (memoryGuard{inner: allowedWardTool{}, db: db, sessionID: "external-chat"}).Exec(t.Context(), `{}`); got.Err == nil {
		t.Fatal("local-only lean session wrote shared memory")
	}
	if _, err := db.Append(store.Message{ID: "private-message", SessionID: "external-chat", ExecutionID: "exec-root-external-chat", Role: "user", Content: "PRIVATE_SENTINEL"}); err != nil {
		t.Fatal(err)
	}
}

// TestPoliciesTolerateNoWardSeam (07, reviewer P0/P1): a wards-less daemon
// binds no WardHost and no WardVault; the chat policy and the orchestrator
// model must answer without touching the nil seam — the chat one
// panicked the quick chat on every send before the guard.
func TestPoliciesTolerateNoWardSeam(t *testing.T) {
	t.Parallel()
	_, db := localPolicyFixture(t)
	catalog := providers.NewCatalog()
	policy := ChatLocalModelPolicy(nil, db, catalog)
	if err := policy(defaultSessionID, providers.Provider{Name: "p"}, "m"); err != nil {
		t.Fatalf("chat policy with no ward host: %v", err)
	}
	if got := WardOrchestratorModel(nil, db)(defaultSessionID); got != "" {
		t.Fatalf("orchestrator model with no vault: %q, want \"\"", got)
	}
	if _, err := WardLocalOnly(nil, db, func(string) string { return "" })(defaultSessionID); err != nil {
		t.Fatalf("local-only with no vault: %v", err)
	}
}
