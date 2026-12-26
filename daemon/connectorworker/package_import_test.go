//go:build unix

package connectorworker

import (
	"archive/tar"
	"bytes"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	operator "zbot/daemon/server/apigen"
)

func TestConnectorGitPackageImport(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	workspace := t.TempDir()
	local := filepath.Join(workspace, "checkout")
	if err := os.Mkdir(local, 0o700); err != nil {
		t.Fatal(err)
	}
	gitRun := func(dir string, args ...string) {
		t.Helper()
		command := exec.CommandContext(t.Context(), git, args...)
		command.Dir = dir
		if raw, err := command.CombinedOutput(); err != nil {
			t.Fatalf("fixture Git: %v %s", err, raw)
		}
	}
	gitRun(local, "init", "--initial-branch=main")
	for name, contents := range map[string]string{packageManifest: fixtureConnector, "worker.py": "raise RuntimeError('import must not run this')\n"} {
		if err := os.WriteFile(filepath.Join(local, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gitRun(local, "add", "--", packageManifest, "worker.py")
	gitRun(local, "-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-m", "Connector package")
	gitRun(workspace, "clone", "--bare", local, "smtp.git")
	server := httptest.NewTLSServer(&cgi.Handler{Path: git, Args: []string{"http-backend"}, Dir: workspace,
		Env: []string{"GIT_PROJECT_ROOT=" + workspace, "GIT_HTTP_EXPORT_ALL=1"}})
	t.Cleanup(server.Close)
	ca := filepath.Join(workspace, "fixture-ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_SSL_CAINFO", ca)

	home := t.TempDir()
	ledger := eventTestLedger(t, home)
	_, lifecycle, stop := StartLifecycle(t.Context(), home, "", EventIntake(ledger, testTargetPolicy()), Dispatch{SuspendAdmissions: true}, nil)
	defer stop()
	inventory, err := lifecycle.Inventory(t.Context())
	if err != nil || len(inventory.Apps) != 0 {
		t.Fatalf("fresh inventory: %+v %v", inventory, err)
	}
	review, err := lifecycle.ReviewPackage(t.Context(), server.URL+"/smtp.git")
	if err != nil || review.Label != "SMTP Mail" || review.Commit == "" || len(review.Fields) != 1 {
		t.Fatalf("review: %+v %v", review, err)
	}
	if _, err := os.Stat(filepath.Join(home, snapshotFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("review wrote a registration: %v", err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, strings.Repeat("0", 40)); !errors.Is(err, ErrPackageConflict) {
		t.Fatalf("approval was not pinned to the commit: %v", err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatal(err)
	}
	if _, err := lifecycle.InstallPackage(t.Context(), review.ReviewId, review.Commit); err != nil {
		t.Fatalf("repeat approval changed the outcome: %v", err)
	}
	inventory, err = lifecycle.Inventory(t.Context())
	if err != nil || len(inventory.Apps) != 1 || len(inventory.Apps[0].Connections) != 1 || inventory.Apps[0].Connections[0].Enabled {
		t.Fatalf("installed inventory: %+v %v", inventory, err)
	}
	persisted := filepath.Join(home, "connectors", review.Id, review.Commit, packageProvenance)
	if body, err := os.ReadFile(persisted); err != nil || !strings.Contains(string(body), review.Commit) {
		t.Fatalf("missing pinned provenance: %v", err)
	}
}

func TestConnectorGitImportRejectsUnsafeSourcesAndArchivePaths(t *testing.T) {
	for _, source := range []string{"ssh://git@example.test/adapter", "/tmp/adapter", "https://user:secret@example.test/adapter", "https://example.test/a?token=value"} {
		if _, err := parsePackageURL(source); !errors.Is(err, ErrPackageInvalid) {
			t.Fatalf("unsafe URL accepted: %q", source)
		}
	}
	for _, item := range []tar.Header{
		{Name: "../outside", Typeflag: tar.TypeReg},
		{Name: "linked", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: packageProvenance, Typeflag: tar.TypeReg},
	} {
		var data bytes.Buffer
		tw := tar.NewWriter(&data)
		if err := tw.WriteHeader(&item); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readPackage(&data); !errors.Is(err, ErrPackageInvalid) {
			t.Fatalf("unsafe archive entry accepted: %s", item.Name)
		}
	}
}

func TestInstallOAuthPackageRecoversBeforeRegistration(t *testing.T) {
	var descriptor packageDescriptor
	if err := json.Unmarshal([]byte(fixtureConnector), &descriptor); err != nil {
		t.Fatal(err)
	}
	descriptor.Setup.Fields = append(descriptor.Setup.Fields, setupField{Key: "client_id", Label: "Client ID", Scope: "app", Kind: "text", Required: new(true)})
	descriptor.Setup.OAuth = &oauthProfile{
		AuthorizationURL: "http://127.0.0.1:19000/auth", TokenURL: "http://127.0.0.1:19000/token",
		AccountURL: "http://127.0.0.1:19000/account", RedirectURL: "http://127.0.0.1:19001/callback",
		ClientIDField: "client_id", Scopes: []string{"read"},
	}
	if !validPackageDescriptor(descriptor) {
		t.Fatal("test OAuth descriptor is invalid")
	}
	staged := &packageReview{
		view:       operator.ConnectorPackageReview{Id: descriptor.ID, Commit: strings.Repeat("a", 40), GitUrl: new("https://example.invalid/smtp.git")},
		descriptor: descriptor,
		files:      []packageFile{{path: descriptor.Entrypoint, data: []byte("# must remain inactive"), mode: 0o600}},
	}
	home := t.TempDir()
	registration := filepath.Join(home, registrationDir)
	if err := os.MkdirAll(registration, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := installReviewedPackage(home, staged); !errors.Is(err, errRegistration) {
		t.Fatalf("public registration directory was accepted: %v", err)
	}
	if err := os.Chmod(registration, 0o700); err != nil {
		t.Fatal(err)
	}

	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	parent := filepath.Join("connectors", descriptor.ID)
	if err := root.MkdirAll(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	files, err := reviewedPackageFiles(staged)
	if err != nil {
		t.Fatal(err)
	}
	if err := publishReviewedFiles(root, parent, filepath.Join(parent, staged.view.Commit), files); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, staged.view.Commit, descriptor.Entrypoint)
	if err := root.Chmod(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := installReviewedPackage(home, staged); !errors.Is(err, ErrPackageConflict) {
		t.Fatalf("recovered a package with altered file permissions: %v", err)
	}
	if err := root.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installReviewedPackage(home, staged); err != nil {
		t.Fatalf("could not recover the confirmed package: %v", err)
	}
	snapshot, err := readSnapshot(home)
	if err != nil || snapshot.Apps[descriptor.ID].Definition != descriptor.ID || len(snapshot.Connections) != 0 {
		t.Fatalf("expected app setup without an assumed OAuth account: %v", err)
	}
}
