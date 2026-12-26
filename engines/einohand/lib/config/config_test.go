package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"zbot/engine/einohand/lib/registry"
)

func tempHome(t *testing.T) (string, Paths) {
	t.Helper()
	home := filepath.Join(t.TempDir(), "zbot-home")
	return home, NewPaths(home)
}

// writeConfig writes a config.yaml directly (creating the home dir), for
// tests that need a pre-made file without full bootstrap.
func writeConfig(t *testing.T, paths Paths, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(paths.ConfigFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.ConfigFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolveHomePrecedence(t *testing.T) {
	t.Run("default is ~/.zbot", func(t *testing.T) {
		t.Setenv("ZBOT_HOME", "") // neutralize a leaked environment override
		got, err := ResolveHome("")
		if err != nil {
			t.Fatalf("ResolveHome: %v", err)
		}
		home, _ := os.UserHomeDir()
		if want := filepath.Join(home, ".zbot"); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	})

	t.Run("env override", func(t *testing.T) {
		alt := filepath.Join(t.TempDir(), "alt")
		t.Setenv("ZBOT_HOME", alt)
		got, err := ResolveHome("")
		if err != nil {
			t.Fatalf("ResolveHome: %v", err)
		}
		if got != alt {
			t.Fatalf("got %s, want %s", got, alt)
		}
	})

	t.Run("flag beats env", func(t *testing.T) {
		alt := filepath.Join(t.TempDir(), "alt")
		flagHome := filepath.Join(t.TempDir(), "flag-home")
		t.Setenv("ZBOT_HOME", alt)
		got, err := ResolveHome(flagHome)
		if err != nil {
			t.Fatalf("ResolveHome: %v", err)
		}
		if got != flagHome {
			t.Fatalf("got %s, want %s", got, flagHome)
		}
	})
}

func TestBootstrapFirstRunCreatesStructureOnly(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}

	// Tree: config.yaml + six config dirs + data (the ward vault is NOT
	// part of the home — it lives outside ~/.zbot; see zh/domain (the ward seam)).
	if _, err := os.Stat(paths.ConfigFile); err != nil {
		t.Fatalf("config.yaml missing: %v", err)
	}
	for _, dir := range append(paths.AllConfigDirs(), paths.DataDir) {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Fatalf("%s missing or not a dir: %v", dir, err)
		}
	}
	// Structure, never content — the ONE exception is the EXAMPLE
	// roster (seed-operator-roster): agents/ seeds six agent examples
	// and the top-level skills root seeds five prompt-craft skills (user-owned
	// after first bootstrap; deleted examples do not resurrect). Every
	// other registry dir stays empty.
	for _, dir := range paths.AllConfigDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("ReadDir %s: %v", dir, err)
		}
		if dir == paths.ConfigDir("prompts") {
			if len(entries) != 10 { // role, soul, three os files, method, hand-research, delegation-handoff, compaction + the kinds/ dir (38d: tools, intent-analysis, intent-plan and research-protocol no longer seed)
				t.Fatalf("prompt seed count: %d", len(entries))
			}
			continue
		}
		if len(entries) != 0 {
			t.Fatalf("%s seeded with content: %v", dir, entries)
		}
	}
	skills, err := os.ReadDir(paths.SkillsDir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", paths.SkillsDir, err)
	}
	if len(skills) != 5 {
		t.Fatalf("skills seed count at the top-level root: %d", len(skills))
	}
	// Fresh homes never create the legacy roots.
	if _, err := os.Stat(paths.ConfigDir("skills")); !os.IsNotExist(err) {
		t.Fatal("fresh home must not create legacy config/skills")
	}
	agents, err := os.ReadDir(paths.AgentsDir)
	if err != nil {
		t.Fatalf("ReadDir %s: %v", paths.AgentsDir, err)
	}
	// Six example agents — no system agent since the analyst's seed left (38d).
	if len(agents) != 6 {
		t.Fatalf("agents seed count: %d", len(agents))
	}
	// The default file parses back as the typed defaults.
	cfg, err := Load(paths)
	if err != nil {
		t.Fatalf("Load after bootstrap: %v", err)
	}
	if !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("bootstrapped config %+v != defaults %+v", cfg, Default())
	}
}

func TestBootstrapNeverOverwrites(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	// User edits their config.
	user := "engine: custom\nserver:\n    address: 127.0.0.1:9999\ncompaction:\n    max_context_tokens: 1000\n    reserve_output_tokens: 100\nwards:\n    vault_root: ~/karta-wards\n"
	if err := os.WriteFile(paths.ConfigFile, []byte(user), 0o644); err != nil {
		t.Fatalf("write user config: %v", err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("second Bootstrap: %v", err)
	}
	got, _ := os.ReadFile(paths.ConfigFile)
	if string(got) != user {
		t.Fatalf("user config overwritten:\n%s", got)
	}
}

func TestBootstrapIdempotent(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	first, _ := os.ReadFile(paths.ConfigFile)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatalf("second Bootstrap: %v", err)
	}
	second, _ := os.ReadFile(paths.ConfigFile)
	if string(first) != string(second) {
		t.Fatal("second bootstrap changed the config file")
	}
}

func TestLoadStrict(t *testing.T) {
	t.Run("valid config loads", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n")
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Engine != "eino" || cfg.Server.Address != "127.0.0.1:1" {
			t.Fatalf("unexpected config: %+v", cfg)
		}
	})

	t.Run("unknown key rejected with key name", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nsurprise: yes\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "surprise") || !strings.Contains(err.Error(), "config.yaml") {
			t.Fatalf("want error naming key and file, got: %v", err)
		}
	})

	t.Run("invalid yaml rejected with path", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: [unclosed\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "config.yaml") {
			t.Fatalf("want parse error with path, got: %v", err)
		}
	})

	t.Run("absent file rejected", func(t *testing.T) {
		_, paths := tempHome(t)
		if err := Bootstrap(context.Background(), paths); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(paths.ConfigFile); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(paths); err == nil {
			t.Fatal("absent config.yaml must be a hard error")
		}
	})
}

func TestLoadSelfHealsMissingDirs(t *testing.T) {
	_, paths := tempHome(t)
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	// Delete two directories.
	if err := os.RemoveAll(paths.SkillsDir); err != nil { // the NEW top-level root
		t.Fatal(err)
	}
	if err := os.RemoveAll(paths.DataDir); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(paths.ConfigFile)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(paths); err != nil {
		t.Fatalf("Load should self-heal: %v", err)
	}
	for _, dir := range []string{paths.SkillsDir, paths.DataDir} {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			t.Fatalf("self-heal failed for %s: %v", dir, err)
		}
	}
	// And the untouched user file survives with its bytes.
	after, _ := os.ReadFile(paths.ConfigFile)
	if string(before) != string(after) {
		t.Fatal("self-heal modified config.yaml")
	}
}

func TestLoadWardsVaultRoot(t *testing.T) {
	t.Run("vault_root loads verbatim (wards.ResolveVaultRoot resolves it)", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/karta-wards\n")
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Wards.VaultRoot != "~/karta-wards" {
			t.Fatalf("vault_root not loaded: %q", cfg.Wards.VaultRoot)
		}
	})

	t.Run("deprecated default wards.root is ignored", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    root: wards\n")
		if _, err := Load(paths); err != nil {
			t.Fatalf("old default root must be ignored, got: %v", err)
		}
	})

	t.Run("customized deprecated wards.root errors with migration path", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    root: elsewhere\n")
		_, err := Load(paths)
		var de *DeprecatedWardsRootError
		if !errors.As(err, &de) {
			t.Fatalf("want typed DeprecatedWardsRootError, got %T: %v", err, err)
		}
		if de.Value != "elsewhere" || !strings.Contains(err.Error(), "wards.vault_root") {
			t.Fatalf("migration error must carry value + path: %+v %v", de, err)
		}
	})
}

func TestLoadProviders(t *testing.T) {
	base := "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n"

	t.Run("absent providers key loads as empty list", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base)
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(cfg.Providers) != 0 {
			t.Fatalf("want empty providers, got %+v", cfg.Providers)
		}
	})

	t.Run("valid provider loads with fields intact", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: ollama\n      type: openai-compatible\n      base_url: http://localhost:11434/v1\n    - name: zai\n      type: openai-compatible\n      base_url: https://api.z.ai/v1\n      api_key_env: ZAI_API_KEY\n")
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if len(cfg.Providers) != 2 {
			t.Fatalf("want 2 providers, got %+v", cfg.Providers)
		}
		got := cfg.Providers[0]
		if got.Name != "ollama" || got.Type != "openai-compatible" || got.BaseURL != "http://localhost:11434/v1" || got.APIKeyEnv != "" {
			t.Fatalf("unexpected provider: %+v", got)
		}
		if cfg.Providers[1].APIKeyEnv != "ZAI_API_KEY" {
			t.Fatalf("unexpected credential ref: %+v", cfg.Providers[1])
		}
	})

	t.Run("base url used verbatim without version prefix", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: ollama\n      type: openai-compatible\n      base_url: http://localhost:11434\n")
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Providers[0].BaseURL != "http://localhost:11434" {
			t.Fatalf("base_url must round-trip verbatim, got %q", cfg.Providers[0].BaseURL)
		}
	})

	t.Run("duplicate names rejected naming entry", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: ollama\n      type: openai-compatible\n      base_url: http://localhost:11434/v1\n    - name: ollama\n      type: openai-compatible\n      base_url: http://other:1/v1\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "duplicate provider name") || !strings.Contains(err.Error(), "ollama") || !strings.Contains(err.Error(), "config.yaml") {
			t.Fatalf("want duplicate-name error naming file and entry, got: %v", err)
		}
	})

	t.Run("unsupported type rejected naming entry", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: x\n      type: anthropic\n      base_url: https://api.example/v1\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "unsupported provider type") || !strings.Contains(err.Error(), "anthropic") {
			t.Fatalf("want unsupported-type error, got: %v", err)
		}
	})

	t.Run("invalid base url rejected", func(t *testing.T) {
		for _, bad := range []string{"", "localhost:11434/v1", "ftp://localhost:11434/v1", "/v1"} {
			_, paths := tempHome(t)
			writeConfig(t, paths, base+"providers:\n    - name: x\n      type: openai-compatible\n      base_url: "+strconv.Quote(bad)+"\n")
			_, err := Load(paths)
			if err == nil || !strings.Contains(err.Error(), "base_url") {
				t.Fatalf("base_url %q: want error, got: %v", bad, err)
			}
		}
	})

	t.Run("malformed api_key_env rejected", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: x\n      type: openai-compatible\n      base_url: http://localhost:1/v1\n      api_key_env: \"$SECRET\"\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "api_key_env") {
			t.Fatalf("want api_key_env error, got: %v", err)
		}
	})
}

func TestLoadProviderBoundaries(t *testing.T) {
	base := "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n"

	t.Run("name outside contract Id pattern rejected", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: my provider\n      type: openai-compatible\n      base_url: http://localhost:1/v1\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "name must match") {
			t.Fatalf("want Id-pattern error, got: %v", err)
		}
	})

	t.Run("ChatGPT plan provider cannot be hand configured", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, base+"providers:\n    - name: chatgpt\n      type: chatgpt-plan\n      base_url: https://api.openai.com/v1\n")
		if _, err := Load(paths); err == nil || !strings.Contains(err.Error(), "unsupported provider type") {
			t.Fatalf("want reserved provider type rejection, got: %v", err)
		}
	})

	t.Run("more than 64 providers rejected", func(t *testing.T) {
		_, paths := tempHome(t)
		yaml := base + "providers:\n"
		for i := 0; i < 65; i++ {
			yaml += fmt.Sprintf("    - name: p%d\n      type: openai-compatible\n      base_url: http://localhost:1/v1\n", i)
		}
		writeConfig(t, paths, yaml)
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "more than 64") {
			t.Fatalf("want provider-count error, got: %v", err)
		}
	})
}

func TestServerAddressBinds(t *testing.T) {
	t.Run("loopback and wildcard addresses accepted", func(t *testing.T) {
		for _, addr := range []string{"127.0.0.1:8787", "localhost:8787", "0.0.0.0:8787", "192.168.1.10:8787"} {
			if err := validateBind(addr, "config.yaml"); err != nil {
				t.Fatalf("%s: want accepted, got: %v", addr, err)
			}
		}
	})
	t.Run("malformed and non-IP hosts rejected", func(t *testing.T) {
		for _, addr := range []string{"no-port", "not a host:8787", "http://x:8787"} {
			if err := validateBind(addr, "config.yaml"); err == nil || !strings.Contains(err.Error(), "config.yaml") {
				t.Fatalf("%s: want typed error naming the file, got: %v", addr, err)
			}
		}
	})
}

func TestProvidersDirectoryBootstrapped(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(filepath.Join(home, "zbot"))
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(paths.ProvidersDir); err != nil || !info.IsDir() {
		t.Fatalf("config/providers missing after bootstrap: %v", err)
	}
	// Self-heal recreates it when removed.
	if err := os.RemoveAll(paths.ProvidersDir); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(paths); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(paths.ProvidersDir); err != nil || !info.IsDir() {
		t.Fatalf("config/providers not self-healed: %v", err)
	}
}

func TestConfigYAMLRejectsKeyringMarker(t *testing.T) {
	// config.yaml provider entries are environment-reference only; the
	// api_key marker is rejected by strict decoding (unknown key).
	_, paths := tempHome(t)
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\nproviders:\n    - name: x\n      type: openai-compatible\n      base_url: http://localhost:1/v1\n      api_key: keyring\n")
	_, err := Load(paths)
	if err == nil || !strings.Contains(err.Error(), "api_key") {
		t.Fatalf("want unknown-key error for api_key in config.yaml, got: %v", err)
	}
}

func TestAlayaProviderValidation(t *testing.T) {
	base := func(alaya string) string {
		content := "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n"
		if alaya != "" {
			content += alaya
		}
		return content
	}
	newPaths := func(t *testing.T) Paths {
		t.Helper()
		return NewPaths(filepath.Join(t.TempDir(), "zbot-home"))
	}
	t.Run("explicit local provider loads", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: local\n"))
		if _, err := Load(paths); err != nil {
			t.Fatalf("local provider must load: %v", err)
		}
	})
	t.Run("absent section defaults to local", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base(""))
		if _, err := Load(paths); err != nil {
			t.Fatalf("no alaya section must default: %v", err)
		}
	})
	t.Run("unknown provider fails loudly", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: wat\n"))
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "wat") {
			t.Fatalf("unknown provider must fail naming it: %v", err)
		}
	})
	t.Run("reserved mcps grammar fails until implemented", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: mcps:memory-server\n"))
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "mcps:memory-server") {
			t.Fatalf("reserved mcps provider must fail loudly: %v", err)
		}
	})
}

func TestAlayaEmbeddingAdvancedConfig(t *testing.T) {
	base := func(alaya string) string {
		content := "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n"
		if alaya != "" {
			content += alaya
		}
		return content
	}
	newPaths := func(t *testing.T) Paths {
		t.Helper()
		return NewPaths(filepath.Join(t.TempDir(), "zbot-home"))
	}
	t.Run("defaults pin the decided model", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: local\n"))
		cfg, err := Load(paths)
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Alaya.Embedding.Model != DefaultAlayaEmbeddingModel || cfg.Alaya.Embedding.Dim != DefaultAlayaEmbeddingDim {
			t.Fatalf("defaults: %+v", cfg.Alaya.Embedding)
		}
	})
	t.Run("replacement model with explicit dims is accepted (advanced)", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: local\n    embedding:\n        model: BAAI/bge-base-en-v1.5\n        dim: 768\n"))
		if _, err := Load(paths); err != nil {
			t.Fatalf("replacement model must be configurable: %v", err)
		}
	})
	t.Run("replacement model without explicit dims is rejected", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: local\n    embedding:\n        model: BAAI/bge-base-en-v1.5\n"))
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "dim must be set explicitly") {
			t.Fatalf("swap without dims must fail (no reindex yet): %v", err)
		}
	})
	t.Run("out-of-range dims rejected", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("alaya:\n    provider: local\n    embedding:\n        model: BAAI/bge-base-en-v1.5\n        dim: 9999\n"))
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "[2, 4096]") {
			t.Fatalf("dim bounds: %v", err)
		}
	})
}

func TestAlayaRecallValidation(t *testing.T) {
	base := func(recall string) string {
		content := "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\nalaya:\n    provider: local\n"
		if recall != "" {
			content += recall
		}
		return content
	}
	newPaths := func(t *testing.T) Paths {
		t.Helper()
		return NewPaths(filepath.Join(t.TempDir(), "zbot-home"))
	}
	t.Run("valid full override loads", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("    recall:\n        weights: {keyword: 0.9, vector: 1.2, graph: 0.5}\n        halflife_days: 14\n        mmr_lambda: 0.4\n        rerank: false\n"))
		if _, err := Load(paths); err != nil {
			t.Fatalf("valid recall config must load: %v", err)
		}
	})
	t.Run("negative weight rejected", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("    recall:\n        weights: {keyword: -1}\n"))
		if _, err := Load(paths); err == nil || !strings.Contains(err.Error(), "weights.keyword") {
			t.Fatalf("negative weight must fail: %v", err)
		}
	})
	t.Run("mmr lambda out of range rejected", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("    recall:\n        mmr_lambda: 5\n"))
		if _, err := Load(paths); err == nil || !strings.Contains(err.Error(), "mmr_lambda") {
			t.Fatalf("lambda 5 must fail: %v", err)
		}
	})
	t.Run("negative rerank_top rejected", func(t *testing.T) {
		paths := newPaths(t)
		writeConfig(t, paths, base("    recall:\n        rerank_top: -3\n"))
		if _, err := Load(paths); err == nil || !strings.Contains(err.Error(), "rerank_top") {
			t.Fatalf("negative rerank_top must fail: %v", err)
		}
	})
}

// Bootstrap seeds the example agents once (user-owned afterward).
func TestBootstrapSeedsExampleAgents(t *testing.T) {
	t.Parallel()
	paths := NewPaths(t.TempDir())
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	dir := paths.AgentsDir
	for _, name := range []string{"research-agent.example.yaml", "reviewer-agent.example.yaml"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("missing seed %s: %v", name, err)
		}
	}
	// The seeds load as valid agents with delegation metadata.
	reg := registry.New()
	snap, errs := reg.LoadAll(registry.Dirs{Agents: dir, ConfigFile: paths.ConfigFile})
	if len(errs) != 0 {
		t.Fatalf("seed agents do not load: %v", errs)
	}
	if r, ok := snap.Agents["research-agent"]; !ok || r.Description == "" || r.MaxDepth != 0 {
		t.Fatalf("research-agent seed wrong: %+v", r)
	}
	// Idempotent + user-owned: editing a seed survives re-bootstrap.
	owned := filepath.Join(dir, "research-agent.example.yaml")
	if err := os.WriteFile(owned, []byte("---\nname: research-agent\ndescription: mine now\n---\nBody."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(owned)
	if !strings.Contains(string(raw), "mine now") {
		t.Fatal("bootstrap overwrote a user-owned agent file")
	}
}

// Legacy config/agents migrates one-time to ~/.zbot/agents; user edits
// survive; the legacy dir is removed afterward.
func TestBootstrapMigratesLegacyAgentsDir(t *testing.T) {
	t.Parallel()
	paths := NewPaths(t.TempDir())
	legacy := paths.ConfigDir("agents")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "my-agent.md"), []byte("---\nname: my-agent\ndescription: mine\n---\nPrompt."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "my-agent.yaml")); err != nil {
		t.Fatalf("legacy agent did not migrate to yaml: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.DataDir, "legacy-agents", "my-agent.md")); err != nil {
		t.Fatalf("legacy .md archive missing: %v", err)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("legacy dir should be removed after migration")
	}
	// User-owned afterward: edits survive re-bootstrap, no reseeding over.
	owned := filepath.Join(paths.AgentsDir, "my-agent.yaml")
	if err := os.WriteFile(owned, []byte("name: my-agent\ndescription: edited\nsystem_prompt: New.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(owned)
	if !strings.Contains(string(raw), "edited") {
		t.Fatal("re-bootstrap overwrote a migrated user file")
	}
}

// P1 regression: the migration must run for EXISTING installs too (a
// pre-existing config.yaml must not strand a populated legacy config/agents).
func TestBootstrapMigratesLegacyAgentsOnExistingInstall(t *testing.T) {
	t.Parallel()
	paths := NewPaths(t.TempDir())
	// Existing install: bootstrap once (seeds agents at the NEW home)...
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	// ...then simulate a LEGACY install: remove the new home and place
	// files in config/agents (as pre-relocation installs had).
	if err := os.RemoveAll(paths.AgentsDir); err != nil {
		t.Fatal(err)
	}
	legacy := paths.ConfigDir("agents")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "old.md"), []byte("---\nname: old\ndescription: legacy\n---\nL."), 0o644); err != nil {
		t.Fatal(err)
	}
	// config.yaml EXISTS → the old early-return path; migration must still run.
	if err := Bootstrap(context.Background(), paths); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "old.yaml")); err != nil {
		t.Fatalf("existing-install migration to yaml did not run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.DataDir, "legacy-agents", "old.md")); err != nil {
		t.Fatalf("existing-install legacy .md archive missing: %v", err)
	}
	// And Load must not resurrect config/agents.
	_, _ = Load(paths)
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Fatal("Load resurrected the legacy config/agents dir")
	}
}

// delegation.max_depth: absent = the hold (1); a negative value is a
// loud config error; an explicit value is kept.
func TestDelegationMaxDepth(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\n")
	cfg, err := Load(paths)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Delegation.MaxDepth != DefaultDelegationMaxDepth {
		t.Fatalf("absent delegation.max_depth must default to %d, got %d", DefaultDelegationMaxDepth, cfg.Delegation.MaxDepth)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\ndelegation:\n    max_depth: 3\n")
	cfg, err = Load(paths)
	if err != nil || cfg.Delegation.MaxDepth != 3 {
		t.Fatalf("explicit max_depth: %d %v", cfg.Delegation.MaxDepth, err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\ndelegation:\n    max_depth: -1\n")
	if _, err = Load(paths); err == nil || !strings.Contains(err.Error(), "delegation.max_depth") {
		t.Fatalf("negative max_depth must fail loudly naming the key: %v", err)
	}
	// an explicit 0 is the operator turning delegation OFF (40a): only the absent key carries the hold
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\ndelegation:\n    max_depth: 0\n")
	if cfg, err = Load(paths); err != nil || cfg.Delegation.MaxDepth != 0 {
		t.Fatalf("an explicit max_depth: 0 must stay 0 — delegation off: %d %v", cfg.Delegation.MaxDepth, err)
	}
}

// compaction.summarizer + compaction.tool_result_cap + skills.semantic_model:
// absent keys = the run's own model / the 12 KB cap / the cheapest
// configured model; explicit values load; unknown values fail loudly
// (`skills.injection` is retired — 38d).
func TestContextBudgetKnobs(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\n")
	cfg, err := Load(paths)
	if err != nil || cfg.Compaction.ToolResultCap != DefaultToolResultCap || cfg.Compaction.Summarizer != "" || cfg.Skills.SemanticModel != "" {
		t.Fatalf("absent keys must default: cap=%d summarizer=%q semantic_model=%q %v", cfg.Compaction.ToolResultCap, cfg.Compaction.Summarizer, cfg.Skills.SemanticModel, err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\nskills:\n    semantic_model: q/n\ncompaction:\n    max_context_tokens: 64000\n    reserve_output_tokens: 4096\n    summarizer: ollama/glm-5.3-flash:cloud\n    tool_result_cap: 4096\n")
	cfg, err = Load(paths)
	if err != nil || cfg.Skills.SemanticModel != "q/n" || cfg.Compaction.Summarizer != "ollama/glm-5.3-flash:cloud" || cfg.Compaction.ToolResultCap != 4096 {
		t.Fatalf("explicit knobs: %+v %v", cfg, err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\ncompaction:\n    max_context_tokens: 64000\n    reserve_output_tokens: 4096\n    summarizer: not-a-qualified-ref\n")
	if _, err = Load(paths); err == nil || !strings.Contains(err.Error(), "summarizer") {
		t.Fatalf("a malformed summarizer reference must fail loudly naming the key: %v", err)
	}
	writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:9999\ncompaction:\n    max_context_tokens: 64000\n    reserve_output_tokens: 4096\n    tool_result_cap: -1\n")
	if _, err = Load(paths); err == nil || !strings.Contains(err.Error(), "tool_result_cap") {
		t.Fatalf("negative tool_result_cap must fail loudly naming the key: %v", err)
	}
}

// daemon-parity-2 D-N2: alaya.extension_dir — absolute, or a load error
// naming the key; empty keeps the walks.
func TestAlayaExtensionDir(t *testing.T) {
	paths := NewPaths(filepath.Join(t.TempDir(), "zbot-home"))
	base := func(alaya string) string {
		return "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nwards:\n    vault_root: ~/Documents/wards\n" + alaya
	}
	writeConfig(t, paths, base("alaya:\n    provider: local\n    extension_dir: /opt/karta/ladybug-ext\n    embedding:\n        model: BAAI/bge-small-en-v1.5\n        dim: 384\n"))
	cfg, err := Load(paths)
	if err != nil {
		t.Fatalf("absolute extension_dir: %v", err)
	}
	if cfg.Alaya.ExtensionDir != "/opt/karta/ladybug-ext" {
		t.Fatalf("extension_dir = %q", cfg.Alaya.ExtensionDir)
	}
	writeConfig(t, paths, base("alaya:\n    provider: local\n    extension_dir: relative/dir\n    embedding:\n        model: BAAI/bge-small-en-v1.5\n        dim: 384\n"))
	if _, err := Load(paths); err == nil || !strings.Contains(err.Error(), "alaya.extension_dir") {
		t.Fatalf("a relative extension_dir must fail naming the key: %v", err)
	}
}

// rename-khosha-alaya D-A5 (and rename-chitta-khosha D-K5): the section
// is `alaya:`; both former keys are rejected by name (no alias); a
// former key next to the new one is still the rename error.
func TestLoadAlayaSectionAndTheRenamedKeys(t *testing.T) {
	for _, former := range []string{"khosha", "chitta"} {
		t.Run("the "+former+" key names the rename", func(t *testing.T) {
			_, paths := tempHome(t)
			writeConfig(t, paths, "engine: eino\n"+former+":\n    provider: local\n")
			_, err := Load(paths)
			if err == nil || !strings.Contains(err.Error(), "`"+former+":` section was renamed to `alaya:`") || !strings.Contains(err.Error(), "config.yaml") {
				t.Fatalf("want the rename named, got: %v", err)
			}
		})
	}
	t.Run("a former key next to the new one is still the rename error", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nkhosha:\n    provider: local\nalaya:\n    provider: local\n")
		_, err := Load(paths)
		if err == nil || !strings.Contains(err.Error(), "was renamed to `alaya:`") {
			t.Fatalf("want the rename named before anything else, got: %v", err)
		}
	})
	t.Run("the new key loads", func(t *testing.T) {
		_, paths := tempHome(t)
		writeConfig(t, paths, "engine: eino\nserver:\n    address: 127.0.0.1:1\ncompaction:\n    max_context_tokens: 10\n    reserve_output_tokens: 2\nalaya:\n    provider: local\n    recall:\n        rerank: false\n        mmr_lambda: 0.5\n")
		cfg, err := Load(paths)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Alaya.Provider != "local" || cfg.Alaya.Recall.Rerank == nil || *cfg.Alaya.Recall.Rerank || cfg.Alaya.Recall.MMRLambda != 0.5 {
			t.Fatalf("alaya section not applied: %+v", cfg.Alaya)
		}
	})
}

// TestEngineKeysAreRetired (30): one engine — a config that still names
// `engine`/`engine_loop` loads (the keys are parsed and ignored, whatever
// their value), a config without them loads, and a fresh default writes
// neither.
func TestEngineKeysAreRetired(t *testing.T) {
	paths := NewPaths(t.TempDir())
	writeConfig(t, paths, "engine: eino\nengine_loop: legacy\nserver:\n    address: 127.0.0.1:1\n")
	cfg, err := Load(paths)
	if err != nil {
		t.Fatalf("a home naming the retired keys must load: %v", err)
	}
	if cfg.Engine != "eino" || cfg.EngineLoop != "legacy" {
		t.Fatalf("the retired keys are still parsed (for the boot notice): %+v", cfg)
	}
	writeConfig(t, paths, "engine: einohand\nengine_loop: bogus\nserver:\n    address: 127.0.0.1:1\n")
	if _, err := Load(paths); err != nil {
		t.Fatalf("no value of a retired key is validated: %v", err)
	}
	writeConfig(t, paths, "server:\n    address: 127.0.0.1:1\n")
	if _, err := Load(paths); err != nil {
		t.Fatalf("a config without the keys must load: %v", err)
	}
	if raw, err := yaml.Marshal(Default()); err != nil || strings.Contains(string(raw), "engine:") || strings.Contains(string(raw), "engine_loop:") {
		t.Fatalf("a fresh default writes a retired key: %v\n%s", err, raw)
	}
}
