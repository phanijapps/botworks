package einohand

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

type artifactFixture struct {
	data      string
	committed bool
	source    domain.ArtifactSource
}

func (f *artifactFixture) Enabled() bool { return true }
func (f *artifactFixture) Prepare(_ context.Context, source domain.ArtifactSource, reader io.Reader) (domain.ArtifactPublication, error) {
	f.source = source
	data, err := io.ReadAll(reader)
	f.data = string(data)
	return f, err
}
func (f *artifactFixture) Commit(context.Context) (domain.ArtifactReceipt, error) {
	f.committed = true
	return domain.ArtifactReceipt{ID: "fixture", Revision: "revision", Viewer: "/a/fixture"}, nil
}
func (f *artifactFixture) Abort() {}

func TestArtifactCommand(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "runs", "fixture")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "report.txt"), []byte("fixture text"), 0600); err != nil {
		t.Fatal(err)
	}
	pinned, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &artifactFixture{}
	engine := New(Deps{Artifacts: fixture, AttachmentHome: pinned})
	rc := runScope{artifactAllowed: true, sessionID: "fixture", agent: "root", rundir: dir, losses: &lossLog{}}
	command, err := Parse(`karta artifact publish report.txt --json '{"title":"Report"}'`)
	if err != nil {
		t.Fatal(err)
	}
	result := engine.dispatch(context.Background(), rc, nil, nil, command, time.Now())
	if result.err != "" || !fixture.committed || fixture.data != "fixture text" || !strings.Contains(result.output, "/a/fixture") {
		t.Fatalf("publication result: %+v", result)
	}
	rc.artifactAllowed = false
	result = engine.dispatch(context.Background(), rc, nil, nil, command, time.Now())
	if result.code != CodeNotOffered {
		t.Fatalf("allowlist: %+v", result)
	}
}

type artifactWard struct{ domain.WardHost }

func (artifactWard) LocalOnlyWard(string) (bool, error) { return false, nil }
func (artifactWard) SourceIdentity() (domain.WardSourceIdentity, error) {
	return domain.WardSourceIdentity{Ward: "test-ward", Epoch: 1}, nil
}
func (artifactWard) ReadWardArtifact(_ domain.WardSourceIdentity, _ string, read func(io.Reader) error) error {
	return read(strings.NewReader("ward report"))
}
func (artifactWard) WithSourceCommitSameEpoch(_ domain.WardSourceIdentity, prepare, commit func() error) error {
	if err := prepare(); err != nil {
		return err
	}
	return commit()
}

func TestQuickChatArtifactUsesExchangeHost(t *testing.T) {
	fixture := &artifactFixture{}
	tool := NewCommandTool(CommandToolOptions{Artifacts: fixture, SessionID: "fixture", WardHost: func(string) domain.WardHost { return artifactWard{} }})
	ctx := domain.WithRunScope(t.Context(), domain.RunScope{SessionID: "fixture", ExecutionID: "exec-chat", Agent: "root"})
	command := mustJSON(map[string]string{"description": "Publish report", "command": `karta artifact publish report.txt --json '{"title":"Report"}'`})
	result := tool.Exec(ctx, string(command))
	if result.Err != nil || !fixture.committed || fixture.data != "ward report" || fixture.source.ExecutionID != "exec-chat" || fixture.source.Ward != "test-ward" {
		t.Fatalf("quick chat: %+v / %+v", result, fixture)
	}
}
