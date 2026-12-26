package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateLegacyAgentsHappyPathCrashRecoveryAndConflicts(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(home)
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. Valid .md agent migrates to .yaml and archives original under data/legacy-agents/.
	mdSrc := "---\nname: coder\ndescription: Writes Go\n---\nLine one.\nLine two.\n"
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "coder.md"), []byte(mdSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. Legacy .yml agent migrates to .yaml.
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "helper.yml"), []byte("name: helper\ndescription: Helps\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 3. Conflicting .md where .yaml already has different content: neither touched.
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "clash.yaml"), []byte("name: clash\ndescription: canonical\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "clash.md"), []byte("---\nname: clash\ndescription: legacy\n---\nold\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 4. Crash-recovery simulation: converted .yaml already matches .md byte-for-byte.
	crashMD := "---\nname: crash\ndescription: Recoverable\n---\nBody.\n"
	expectedCrashYAML, err := convertMarkdownAgentToYAML([]byte(crashMD))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "crash.md"), []byte(crashMD), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "crash.yaml"), expectedCrashYAML, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := migrateAgentFilesToYAML(context.Background(), paths); err != nil {
		t.Fatalf("migrateAgentFilesToYAML: %v", err)
	}

	// coder.yaml created and coder.md archived outside agents/.
	coderYAML, err := os.ReadFile(filepath.Join(paths.AgentsDir, "coder.yaml"))
	if err != nil || !strings.Contains(string(coderYAML), "name: coder") || !strings.Contains(string(coderYAML), "Line two.") {
		t.Fatalf("coder.yaml: %q %v", coderYAML, err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "coder.md")); !os.IsNotExist(err) {
		t.Fatal("coder.md should be archived out of agents/")
	}
	if _, err := os.Stat(filepath.Join(paths.DataDir, "legacy-agents", "coder.md")); err != nil {
		t.Fatalf("coder.md archive missing: %v", err)
	}

	// helper.yaml created and helper.yml archived.
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "helper.yaml")); err != nil {
		t.Fatalf("helper.yaml missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "helper.yml")); !os.IsNotExist(err) {
		t.Fatal("helper.yml should be archived")
	}

	// crash.md archived cleanly on recovery.
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "crash.md")); !os.IsNotExist(err) {
		t.Fatal("crash.md should finish archiving on restart")
	}

	// clash.md + clash.yaml both preserved untouched.
	clashYAML, _ := os.ReadFile(filepath.Join(paths.AgentsDir, "clash.yaml"))
	if !strings.Contains(string(clashYAML), "canonical") {
		t.Fatalf("clash.yaml was overwritten: %q", clashYAML)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "clash.md")); err != nil {
		t.Fatal("conflicting clash.md must remain in place for LoadError")
	}
}

func TestMigrateLegacyAgentsBOMEmptySystemPromptAndUppercaseYAML(t *testing.T) {
	home := t.TempDir()
	paths := NewPaths(home)
	if err := os.MkdirAll(paths.AgentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(paths.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// 1. UTF-8 BOM + empty `system_prompt: ""` in frontmatter + non-empty body must not emit duplicate keys.
	bomMD := "\ufeff---\r\nname: bom-agent\r\nsystem_prompt: \"\"\r\n---\r\nActual prompt body.\r\n"
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "bom-agent.md"), []byte(bomMD), 0o644); err != nil {
		t.Fatal(err)
	}
	// 2. Uppercase .YAML normalizes cleanly to lowercase .yaml.
	if err := os.WriteFile(filepath.Join(paths.AgentsDir, "upper.YAML"), []byte("name: upper\ndescription: Uppercase ext\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := migrateAgentFilesToYAML(context.Background(), paths); err != nil {
		t.Fatalf("migrateAgentFilesToYAML: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(paths.AgentsDir, "bom-agent.yaml"))
	if err != nil {
		t.Fatalf("bom-agent.yaml missing: %v", err)
	}
	if strings.Count(string(got), "system_prompt:") != 1 || !strings.Contains(string(got), "Actual prompt body.") {
		t.Fatalf("expected single system_prompt with body, got:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(paths.AgentsDir, "upper.yaml")); err != nil {
		t.Fatalf("upper.yaml missing: %v", err)
	}
}
