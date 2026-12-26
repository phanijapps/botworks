package providers

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"testing"
	"zbot/engine/einohand/lib/config"
)

func TestProviderLocalityPersistsAndURLChangeClearsIt(t *testing.T) {
	s, _, _ := newTestStore(t)
	entry, err := s.Create(context.Background(), Provider{Name: "cloud", Type: configProviderType, BaseURL: "https://example.invalid/v1", Locality: "cloud"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if entry.Locality != "cloud" {
		t.Fatalf("create locality: %+v", entry)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	current, err := s.Lookup("cloud")
	if err != nil || current.Locality != "cloud" {
		t.Fatalf("reload locality: %+v %v", current, err)
	}
	before := RoutingFingerprint(current)
	url := "http://127.0.0.1:4321/v1"
	current, err = s.Update(context.Background(), "cloud", ProviderPatch{BaseURL: &url})
	if err != nil || current.Locality != "" {
		t.Fatalf("changed URL retained locality: %+v %v", current, err)
	}
	if RoutingFingerprint(current) == before {
		t.Fatal("routing binding ignored endpoint change")
	}
	previous := RoutingFingerprint(current)
	local := "local"
	current, err = s.Update(context.Background(), "cloud", ProviderPatch{Locality: &local})
	if err != nil || current.Locality != "local" {
		t.Fatalf("locality update: %+v %v", current, err)
	}
	if RoutingFingerprint(current) == previous {
		t.Fatal("routing binding ignored locality change")
	}
	invalid := "maybe"
	if _, err := s.Update(context.Background(), "cloud", ProviderPatch{Locality: &invalid}); err == nil {
		t.Fatal("invalid locality accepted")
	}
}

func TestManualEndpointChangeDoesNotRetainLocality(t *testing.T) {
	s, secrets, paths := newTestStore(t)
	_, err := s.Create(context.Background(), Provider{Name: "cloud", Type: configProviderType, BaseURL: "https://example.invalid/v1", Locality: "cloud"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(paths.ProvidersDir, "cloud.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw = []byte(strings.Replace(string(raw), "https://example.invalid/v1", "http://localhost:4321/v1", 1))
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	p, err := s.Lookup("cloud")
	if err != nil || p.Locality != "" {
		t.Fatalf("reload retained locality: %+v %v", p, err)
	}
	restarted, err := NewStore(paths, config.Default(), secrets)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	p, err = restarted.Lookup("cloud")
	if err != nil || p.Locality != "" {
		t.Fatalf("restart retained locality: %+v %v", p, err)
	}
}

func TestConfigLocalityRequiresEndpointBinding(t *testing.T) {
	p := config.ProviderConfig{Name: "p", Type: configProviderType, BaseURL: "https://example.invalid/v1", Locality: "cloud"}
	if got, _ := New([]config.ProviderConfig{p}).Lookup("p"); got.Locality != "" {
		t.Fatal("unbound locality accepted")
	}
	p.LocalityEndpoint = Fingerprint(Provider{Type: p.Type, BaseURL: p.BaseURL})
	if got, _ := New([]config.ProviderConfig{p}).Lookup("p"); got.Locality != "cloud" {
		t.Fatal("bound locality rejected")
	}
	p.BaseURL = "http://localhost:4321/v1"
	if got, _ := New([]config.ProviderConfig{p}).Lookup("p"); got.Locality != "" {
		t.Fatal("changed config endpoint retained locality")
	}
}
