//go:build !einohand

package boot

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"zbot/shard/engine/config"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
)

func TestSynthesisModelReauthorizesAfterConcurrentLocalityChange(t *testing.T) {
	paths := config.NewPaths(t.TempDir())
	if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
		t.Fatal(err)
	}
	ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1234/v1"}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ps.Close()
	p, err := ps.Lookup("p")
	if err != nil {
		t.Fatal(err)
	}
	catalog := providers.NewCatalog()
	entry := providers.Model{ID: "m", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}
	catalog.Set("p", []providers.Model{entry})
	dispatch := boundSynthesisModel(catalog, ps, registry.New(), nil, testSynthesisGuard)
	evidence := []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "source")}
	entry.Tier = "cloud"
	catalog.Set("p", []providers.Model{entry})
	called := false
	if err := dispatch(t.Context(), "s", "root", evidence, p, "m", true, func(providers.Provider, string) error { called = true; return nil }, func() error { return nil }); err == nil || called {
		t.Fatal("changed locality reached model")
	}
	entry.Tier = "local"
	catalog.Set("p", []providers.Model{entry})
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	committed := false
	go func() {
		done <- dispatch(context.Background(), "s", "root", evidence, p, "m", true, func(providers.Provider, string) error { close(entered); <-release; return nil }, func() error { committed = true; return nil })
	}() // ctx-ok: test releases the bounded callback
	<-entered
	changed := make(chan struct{})
	go func() { entry.Tier = "cloud"; catalog.Set("p", []providers.Model{entry}); close(changed) }()
	select {
	case <-changed:
	case <-time.After(time.Second):
		t.Fatal("catalog update blocked by inference")
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("changed locality committed")
	}
	if committed {
		t.Fatal("result published after locality changed")
	}
}

func TestSynthesisRejectsEvidenceExpiringDuringAdmissionOrCommit(t *testing.T) {
	for _, expireOn := range []int{1, 2} {
		t.Run(fmt.Sprint(expireOn), func(t *testing.T) {
			paths := config.NewPaths(t.TempDir())
			if err := os.MkdirAll(paths.ProvidersDir, 0755); err != nil {
				t.Fatal(err)
			}
			ps, err := providers.NewStore(paths, config.Config{Providers: []config.ProviderConfig{{Name: "p", Type: "openai-compatible", BaseURL: "http://localhost:1234/v1"}}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer ps.Close()
			p, err := ps.Lookup("p")
			if err != nil {
				t.Fatal(err)
			}
			catalog := providers.NewCatalog()
			catalog.Set("p", []providers.Model{{ID: "m", Tier: "local", ProviderFingerprint: providers.Fingerprint(p)}})
			evidence := []store.SynthesisEvidence{testRecoveryEvidence("s", "root", "source")}
			checks := 0
			dispatch := boundSynthesisModel(catalog, ps, registry.New(), func(string) (bool, error) {
				checks++
				if checks == expireOn {
					evidence[0].FetchedAt = time.Now().Add(-store.SourceReuseTTL)
				}
				return true, nil
			}, testSynthesisGuard)
			called, committed := false, false
			err = dispatch(t.Context(), "s", "root", evidence, p, "m", true, func(providers.Provider, string) error { called = true; return nil }, func() error { committed = true; return nil })
			if err == nil || committed || called != (expireOn == 2) {
				t.Fatalf("err=%v called=%v committed=%v", err, called, committed)
			}
		})
	}
}

func testSynthesisGuard(_ context.Context, _ string, _ []store.SynthesisEvidence, _ bool, bind func() error) error {
	return bind()
}
