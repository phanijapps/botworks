package wards

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// seedVault bootstraps a fresh vault at a temp path.
func seedVault(t *testing.T) *Vault {
	t.Helper()
	root := filepath.Join(t.TempDir(), "wards")
	if err := Bootstrap(context.Background(), root); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	v, err := Open(context.Background(), root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return v
}

func TestBootstrapSeedsTemplates(t *testing.T) {
	v := seedVault(t)
	for _, archetype := range Archetypes() {
		dir := filepath.Join(v.Root(), templatesDir, archetype)
		if _, err := os.Stat(filepath.Join(dir, "ward-conf.yaml")); err != nil {
			t.Fatalf("%s ward-conf.yaml missing: %v", archetype, err)
		}
		// Starter pages exist and the seeded conf parses.
		raw, err := os.ReadFile(filepath.Join(dir, "ward-conf.yaml"))
		if err != nil {
			t.Fatalf("read %s conf: %v", archetype, err)
		}
		conf, err := ParseConf(raw, "ward-conf.yaml")
		if err != nil {
			t.Fatalf("seeded %s conf must parse: %v", archetype, err)
		}
		if conf.Archetype != archetype {
			t.Fatalf("seeded %s conf declares %q", archetype, conf.Archetype)
		}
	}
	if _, err := os.Stat(filepath.Join(v.Root(), ".gitignore")); err != nil {
		t.Fatalf(".gitignore starter missing: %v", err)
	}
	// The seeded templates lint clean against themselves EXCEPT the
	// canonical starter (canonical.md vs {ward}.md) — templates are
	// copied and renamed on ward creation, so the mismatch is expected
	// and lives only under .templates/, which Index skips.
	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if len(infos) != 0 {
		t.Fatalf("fresh vault must index empty (templates are machinery), got %+v", infos)
	}
}

func TestBootstrapNeverOverwrites(t *testing.T) {
	v := seedVault(t)
	edited := filepath.Join(v.Root(), templatesDir, "generic", "ward-conf.yaml")
	if err := os.WriteFile(edited, []byte("# user-owned now\narchetype: mine\nlayout:\n  kind: directory\n  children: []\n"), 0o644); err != nil {
		t.Fatalf("edit template: %v", err)
	}
	if err := Bootstrap(context.Background(), v.Root()); err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	got, _ := os.ReadFile(edited)
	if !strings.Contains(string(got), "user-owned now") {
		t.Fatalf("re-bootstrap overwrote a user edit:\n%s", got)
	}
	// Also true for the .gitignore starter.
	gi := filepath.Join(v.Root(), ".gitignore")
	if err := os.WriteFile(gi, []byte("custom\n"), 0o644); err != nil {
		t.Fatalf("edit gitignore: %v", err)
	}
	if err := Bootstrap(context.Background(), v.Root()); err != nil {
		t.Fatalf("re-Bootstrap: %v", err)
	}
	gotGI, _ := os.ReadFile(gi)
	if string(gotGI) != "custom\n" {
		t.Fatalf("re-bootstrap overwrote .gitignore: %q", gotGI)
	}
}

// TestSeedTemplatesLintClean proves the SEEDED archetypes' confs and
// starter pages describe a coherent ward: copying the template dir as
// <name>/ (renaming generic's canonical.md → <name>.md) lints clean.
func TestSeedTemplatesLintClean(t *testing.T) {
	for _, archetype := range Archetypes() {
		t.Run(archetype, func(t *testing.T) {
			src := filepath.Join("templates", archetype)
			raw, err := os.ReadFile(filepath.Join(src, "ward-conf.yaml"))
			if err != nil {
				t.Fatalf("read conf: %v", err)
			}
			conf, err := ParseConf(raw, "ward-conf.yaml")
			if err != nil {
				t.Fatalf("parse conf: %v", err)
			}
			ward := t.TempDir()
			var copyTree func(from, to string) // recursive: the v2 homes are dirs
			copyTree = func(from, to string) {
				t.Helper()
				es, err := os.ReadDir(from)
				if err != nil {
					t.Fatalf("read %s: %v", from, err)
				}
				for _, e := range es {
					if e.Name() == "ward-conf.yaml" || e.Name() == "canonical.md" {
						continue // canonical lands under the ward's own name
					}
					s, d := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
					if e.IsDir() {
						if err := os.MkdirAll(d, 0o755); err != nil {
							t.Fatalf("mkdir %s: %v", d, err)
						}
						copyTree(s, d)
						continue
					}
					data, err := os.ReadFile(s)
					if err != nil {
						t.Fatalf("read %s: %v", s, err)
					}
					if err := os.WriteFile(d, data, 0o644); err != nil {
						t.Fatalf("write %s: %v", d, err)
					}
				}
			}
			copyTree(src, ward)
			// The generic archetype's canonical starter lands under the ward's
			// own name; research (28) has none — four things.
			name := "my-" + archetype
			if canonical, err := os.ReadFile(filepath.Join(src, "canonical.md")); err == nil {
				if err := os.WriteFile(filepath.Join(ward, name+".md"), canonical, 0o644); err != nil {
					t.Fatalf("write canonical: %v", err)
				}
			}
			findings, err := Lint(context.Background(), ward, name, &conf)
			if err != nil {
				t.Fatalf("Lint: %v", err)
			}
			if len(findings) != 0 {
				t.Fatalf("seeded %s template must lint clean when copied, got %+v", archetype, findings)
			}
		})
	}
}

func TestIndexAndDetail(t *testing.T) {
	v := seedVault(t)

	// A clean research ward (canonical title from its heading).
	clean := filepath.Join(v.Root(), "amdfinancials")
	writeWardFiles(t, clean, map[string]string{
		"amdfinancials.md": "# AMD financials\nthe synthesis\n",
		"AGENTS.md":        "readme\n",
		"log.md":           "log\n",
		"ward-conf.yaml":   researchConf,
	})
	// A violating ward: missing canonical (and an unexpected entry).
	dirty := filepath.Join(v.Root(), "quant-strategy")
	writeWardFiles(t, dirty, map[string]string{
		"AGENTS.md":      "readme\n",
		"log.md":         "log\n",
		"ward-conf.yaml": researchConf,
		"stray.txt":      "stray\n",
	})
	// A conf-less freeform ward.
	free := filepath.Join(v.Root(), "scraps")
	writeWardFiles(t, free, map[string]string{
		"scraps.md": "# Scraps\nfreeform\n",
	})
	// A ward with an unparseable conf.
	broken := filepath.Join(v.Root(), "broken")
	writeWardFiles(t, broken, map[string]string{
		"ward-conf.yaml": "layout:\n  kind: directory\n  children:\n    - { id: a, match: a, kind: file, bogus: 1 }\n",
	})

	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if len(infos) != 4 {
		t.Fatalf("want 4 wards, got %+v", infos)
	}
	byName := map[string]WardInfo{}
	for _, info := range infos {
		byName[info.Name] = info
	}
	if infos[0].Name != "amdfinancials" || infos[3].Name != "scraps" {
		t.Fatalf("index must be name-ordered: %+v", infos)
	}
	if got := byName["amdfinancials"]; got.Archetype != "research" || got.LintStatus() != "clean" || got.CanonicalTitle != "AMD financials" || !got.HasConf {
		t.Fatalf("clean research ward summary: %+v", got)
	}
	if got := byName["quant-strategy"]; got.Archetype != "research" || got.LintStatus() != "violations" || got.FindingCount != 2 {
		t.Fatalf("violating ward summary: %+v", got)
	}
	if got := byName["scraps"]; got.Archetype != "generic" || got.LintStatus() != "clean" || got.HasConf || got.CanonicalTitle != "Scraps" {
		t.Fatalf("freeform ward summary: %+v", got)
	}
	if got := byName["broken"]; got.Archetype != "unknown" || got.LintStatus() != "violations" {
		t.Fatalf("broken-conf ward summary: %+v", got)
	}

	t.Run("detail returns tree and findings", func(t *testing.T) {
		detail, err := v.Detail(context.Background(), "amdfinancials")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		if detail.Layout == nil || len(detail.Layout.Children) == 0 {
			t.Fatalf("detail must carry the parsed layout: %+v", detail.Layout)
		}
		if detail.Layout.Children[0].ID != "canonical" {
			t.Fatalf("tree node ids must survive: %+v", detail.Layout.Children[0])
		}
		if len(detail.Findings) != 0 {
			t.Fatalf("clean ward findings: %+v", detail.Findings)
		}
		if detail.Info.CanonicalTitle != "AMD financials" {
			t.Fatalf("canonical title: %q", detail.Info.CanonicalTitle)
		}
	})

	t.Run("detail unknown ward is typed 404", func(t *testing.T) {
		if _, err := v.Detail(context.Background(), "nope"); !errors.Is(err, ErrUnknownWard) {
			t.Fatalf("want ErrUnknownWard, got %v", err)
		}
	})

	t.Run("detail rejects path-shaped names", func(t *testing.T) {
		for _, name := range []string{"../..", "a/b", ".templates", ".git"} {
			if _, err := v.Detail(context.Background(), name); !errors.Is(err, ErrUnknownWard) {
				t.Fatalf("name %q must be typed-unknown, got %v", name, err)
			}
		}
	})

	// Membership rules match Index: a symlink (even to a real directory
	// outside the vault) and a root-level regular file are not wards.
	t.Run("detail never follows symlinks or files", func(t *testing.T) {
		external := t.TempDir()
		if err := os.WriteFile(filepath.Join(external, "stolen.md"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(external, filepath.Join(v.Root(), "linked")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		if err := os.WriteFile(filepath.Join(v.Root(), "plainfile"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"linked", "plainfile"} {
			if _, err := v.Detail(context.Background(), name); !errors.Is(err, ErrUnknownWard) {
				t.Fatalf("%q must be typed-unknown, got %v", name, err)
			}
		}
		// And the index never listed them either.
		infos, err := v.Index(context.Background())
		if err != nil {
			t.Fatalf("Index: %v", err)
		}
		for _, info := range infos {
			if info.Name == "linked" || info.Name == "plainfile" {
				t.Fatalf("non-directory entries must not index: %+v", info)
			}
		}
	})

	t.Run("detail broken conf carries invalid_conf finding", func(t *testing.T) {
		detail, err := v.Detail(context.Background(), "broken")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		if len(detail.Findings) != 1 || detail.Findings[0].Kind != FindingInvalidConf {
			t.Fatalf("want invalid_conf finding, got %+v", detail.Findings)
		}
		if detail.Layout != nil {
			t.Fatalf("unparseable conf must not yield a layout: %+v", detail.Layout)
		}
	})
}

// A canonical node nested under a declared directory is not part of the
// v1 canonical convention (root-level only, like both templates) — such
// a ward lints clean but yields no canonical title.
func TestNestedCanonicalNodeYieldsNoTitle(t *testing.T) {
	v := seedVault(t)
	conf := `archetype: nested
layout:
  kind: directory
  children:
    - id: pages
      match: pages
      kind: directory
      children:
        - { id: canonical, match: "*.md", kind: file, format: markdown }
`
	ward := filepath.Join(v.Root(), "nested")
	writeWardFiles(t, ward, map[string]string{
		"pages/page.md":  "# A page\nnot the canonical page\n",
		"ward-conf.yaml": conf,
	})
	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	var found *WardInfo
	for i := range infos {
		if infos[i].Name == "nested" {
			found = &infos[i]
		}
	}
	if found == nil {
		t.Fatal("nested ward not indexed")
	}
	if found.LintStatus() != "clean" {
		t.Fatalf("ward must lint clean: %+v", *found)
	}
	if found.CanonicalTitle != "" {
		t.Fatalf("nested canonical is outside the v1 convention — no title, got %q", found.CanonicalTitle)
	}
}

// Bootstrap never follows a dangling symlink at a seed destination:
// the vault's own files stay user-owned.
func TestBootstrapDanglingSymlinkSeed(t *testing.T) {
	root := filepath.Join(t.TempDir(), "wards")
	if err := os.MkdirAll(filepath.Join(root, templatesDir, "generic"), 0o755); err != nil {
		t.Fatal(err)
	}
	dangling := filepath.Join(root, templatesDir, "generic", "ward-conf.yaml")
	if err := os.Symlink(filepath.Join(t.TempDir(), "outside.yaml"), dangling); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := Bootstrap(context.Background(), root); err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	fi, err := os.Lstat(dangling)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("seed must not replace or follow the dangling symlink: %v %v", fi, err)
	}
	if _, err := os.Stat(filepath.Join(t.TempDir(), "outside.yaml")); !os.IsNotExist(err) {
		t.Fatal("seed wrote through the dangling symlink")
	}
}

// A canonical heading longer than the contract's 256-char cap is
// truncated (by runes) so list responses stay schema-valid.
func TestCanonicalTitleCappedAtContractLimit(t *testing.T) {
	v := seedVault(t)
	ward := filepath.Join(v.Root(), "longtitle")
	long := strings.Repeat("宽", 300) // multi-byte: the cap is runes, not bytes
	writeWardFiles(t, ward, map[string]string{
		"longtitle.md":   "# " + long + "\nbody\n",
		"AGENTS.md":      "readme\n",
		"log.md":         "log\n",
		"ward-conf.yaml": researchConf,
	})
	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if len(infos) != 1 || len([]rune(infos[0].CanonicalTitle)) != 256 {
		t.Fatalf("title must cap at 256 runes, got %d: %q", len([]rune(infos[0].CanonicalTitle)), infos[0].CanonicalTitle)
	}
}

// A ward directory whose name exceeds the old 128 cap (but is legal
// for the filesystem) indexes, details, and serializes — the contract
// bound is 255, matching what a filesystem can produce.
func TestLongWardNameRoundTrips(t *testing.T) {
	v := seedVault(t)
	name := strings.Repeat("w", 200)
	ward := filepath.Join(v.Root(), name)
	writeWardFiles(t, ward, map[string]string{name + ".md": "# Hello\nfreeform\n"})
	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if len(infos) != 1 || infos[0].Name != name || infos[0].CanonicalTitle != "Hello" {
		t.Fatalf("long-name ward must round-trip: %+v", infos)
	}
	detail, err := v.Detail(context.Background(), name)
	if err != nil || detail.Info.Name != name {
		t.Fatalf("detail must round-trip: %+v %v", detail, err)
	}
}

// An invalid conf whose unknown-field name is huge produces a
// CLAMPED diagnostic — the response message bound always holds.
func TestInvalidConfDiagnosticClamped(t *testing.T) {
	v := seedVault(t)
	ward := filepath.Join(v.Root(), "bignotes")
	writeWardFiles(t, ward, map[string]string{
		"ward-conf.yaml": "layout:\n  kind: directory\n  children:\n    - { id: a, match: a, kind: file, " + strings.Repeat("z", 2000) + ": 1 }\n",
	})
	detail, err := v.Detail(context.Background(), "bignotes")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if len(detail.Findings) != 1 || detail.Findings[0].Kind != FindingInvalidConf {
		t.Fatalf("want invalid_conf finding: %+v", detail.Findings)
	}
	if got := len([]rune(detail.Findings[0].Message)); got > maxFindingTextLen {
		t.Fatalf("diagnostic must clamp at %d runes, got %d", maxFindingTextLen, got)
	}
}

// Canonical title falls back to the file name when the page has no H1.
func TestCanonicalTitleFallback(t *testing.T) {
	v := seedVault(t)
	ward := filepath.Join(v.Root(), "plain")
	writeWardFiles(t, ward, map[string]string{
		"plain.md":       "no heading here\n",
		"AGENTS.md":      "readme\n",
		"log.md":         "log\n",
		"ward-conf.yaml": researchConf,
	})
	infos, err := v.Index(context.Background())
	if err != nil {
		t.Fatalf("Index: %v", err)
	}
	if len(infos) != 1 || infos[0].CanonicalTitle != "plain" {
		t.Fatalf("want filename fallback title, got %+v", infos)
	}
}

func TestOpenMissingVault(t *testing.T) {
	if _, err := Open(context.Background(), filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("Open on missing dir must fail")
	}
}

// writeWardFiles writes entries under an explicit directory (the vault
// fixture variant of writeWard — here the dir is not fresh).
func writeWardFiles(t *testing.T, dir string, entries map[string]string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir ward %s: %v", dir, err)
	}
	for rel, content := range entries {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir parent %s: %v", rel, err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

// TestMigrateV2 (task 1.1): existing wards gain the v2 homes
// additively (nothing moved/overwritten); last_used round-trips
// through TouchLastUsed; lint stays clean with the new dirs.
func TestMigrateV2(t *testing.T) {
	root := filepath.Join(t.TempDir(), "wards")
	if err := Bootstrap(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	// A legacy ward: v1 shape only, with a user-edited canonical.
	legacy := filepath.Join(root, "legacy-ward")
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacy, "legacy-ward.md"), []byte("# Legacy\nuser content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := MigrateV2(context.Background(), root); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	for _, home := range []string{"wiki", "reports", "apps"} {
		if _, err := os.Stat(filepath.Join(legacy, home)); err != nil {
			t.Fatalf("home %s missing: %v", home, err)
		}
	}
	cfgPath := filepath.Join(legacy, ".zbot", "config.yaml")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf(".zbot/config.yaml missing: %v", err)
	}
	// User content untouched.
	raw, _ := os.ReadFile(filepath.Join(legacy, "legacy-ward.md"))
	if string(raw) != "# Legacy\nuser content\n" {
		t.Fatalf("user file mutated: %q", raw)
	}
	// Idempotent: a user-edited config survives re-migration.
	if err := os.WriteFile(cfgPath, []byte("name: my-ward\ndescription: mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MigrateV2(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(cfgPath)
	if string(raw) != "name: my-ward\ndescription: mine\n" {
		t.Fatalf("config overwritten: %q", raw)
	}

	// TouchLastUsed: stamps in place, preserves fields.
	TouchLastUsed(legacy)
	cfg := ReadZbotConfig(legacy)
	if cfg.Name != "my-ward" || cfg.Description != "mine" {
		t.Fatalf("fields lost: %+v", cfg)
	}
	if cfg.LastUsed == "" {
		t.Fatal("last_used not stamped")
	}

	// The legacy ward lints clean (conf-less freeform + v2 homes).
	vault, err := Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	infos, err := vault.Index(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, wi := range infos {
		if wi.Name == "legacy-ward" && wi.FindingCount != 0 {
			t.Fatalf("legacy ward dirty post-migration: %+v", wi)
		}
	}
	// Index carries the v2 identity.
	for _, wi := range infos {
		if wi.Name == "legacy-ward" && (wi.Description != "mine" || wi.LastUsed == "") {
			t.Fatalf("v2 identity not indexed: %+v", wi)
		}
	}
}

// TestTouchLastUsedSurgical (gate fix): only the exact last_used key's
// scalar changes — prefixed keys, inline comments, and formatting
// survive byte-for-byte; a missing key appends.
func TestTouchLastUsedSurgical(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, ".zbot", "config.yaml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o755); err != nil {
		t.Fatal(err)
	}
	original := "name: my-ward\nlast_used: 2026-01-01T00:00:00Z # first touch\nlast_used_note: keep me\n"
	if err := os.WriteFile(cfg, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	TouchLastUsed(dir)
	raw, _ := os.ReadFile(cfg)
	got := string(raw)
	if !strings.Contains(got, "last_used_note: keep me") {
		t.Fatalf("prefixed key touched: %q", got)
	}
	if !strings.Contains(got, "# first touch") {
		t.Fatalf("inline comment lost: %q", got)
	}
	if strings.Contains(got, "last_used: 2026-01-01T00:00:00Z #") {
		t.Fatalf("scalar not updated: %q", got)
	}
	if !strings.HasPrefix(got, "name: my-ward\n") {
		t.Fatalf("formatting mutated: %q", got)
	}

	// Missing key appends (no duplicate).
	TouchLastUsed(dir)
	raw, _ = os.ReadFile(cfg)
	if n := strings.Count(string(raw), "last_used:"); n != 1 {
		t.Fatalf("want exactly 1 last_used key, got %d: %q", n, raw)
	}

	// Absent file → starter + stamp.
	dir2 := t.TempDir()
	TouchLastUsed(dir2)
	cfg2 := filepath.Join(dir2, ".zbot", "config.yaml")
	raw2, err := os.ReadFile(cfg2)
	if err != nil || !strings.Contains(string(raw2), "last_used: 20") {
		t.Fatalf("starter+stamp: %v %q", err, raw2)
	}
	cfg2parsed := ReadZbotConfig(dir2)
	if cfg2parsed.LastUsed == "" {
		t.Fatal("stamp not parseable")
	}
}

// TestOrchestratorModel (per-ward orchestrator): the .zbot provider/
// model override reads as a qualified reference; partial or empty
// config inherits ("").
func TestOrchestratorModel(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".zbot"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, ".zbot", "config.yaml")
	write := func(s string) {
		if err := os.WriteFile(cfg, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("provider: zai\nmodel: glm-5.3\n")
	if got := ReadZbotConfig(dir).OrchestratorModel(); got != "zai/glm-5.3" {
		t.Fatalf("override: %q", got)
	}
	write("provider: zai\nmodel: \"\"\n")
	if got := ReadZbotConfig(dir).OrchestratorModel(); got != "" {
		t.Fatalf("partial must inherit: %q", got)
	}
	write("provider: \"\"\nmodel: glm-5.3\n")
	if got := ReadZbotConfig(dir).OrchestratorModel(); got != "" {
		t.Fatalf("partial must inherit: %q", got)
	}
	write("name: x\n")
	if got := ReadZbotConfig(dir).OrchestratorModel(); got != "" {
		t.Fatalf("absent must inherit: %q", got)
	}
}

// TestResearchTemplateIsFourEntries (28): the embedded research archetype is
// AGENTS.md, ward-conf.yaml, wiki/, src/, .attachments/ (plus the ward
// identity file), and a ward created from it lints clean.
func TestResearchTemplateIsFourEntries(t *testing.T) {
	var names []string
	if err := fs.WalkDir(templateFS, "templates/research", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		names = append(names, filepath.ToSlash(path))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	sort.Strings(names)
	want := []string{"templates/research/.attachments/.gitkeep", "templates/research/.zbot/config.yaml", "templates/research/AGENTS.md",
		"templates/research/src/.gitkeep", "templates/research/ward-conf.yaml", "templates/research/wiki/.gitkeep"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("the research template = %v", names)
	}
	// a ward created from it: the four entries, linting clean
	dir := t.TempDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(templateFS, "templates/research", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return seedFile(filepath.Join(dir, filepath.ToSlash(path[len("templates/research/"):])), path)
	}); err != nil {
		t.Fatal(err)
	}
	confRaw, err := templateFS.ReadFile("templates/research/ward-conf.yaml")
	if err != nil {
		t.Fatal(err)
	}
	conf, err := ParseConf(confRaw, "ward-conf.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"AGENTS.md", "wiki", "src", ".attachments"} {
		if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
			t.Fatalf("created ward missing %s: %v", want, err)
		}
	}
	if findings, err := Lint(context.Background(), dir, "market-research", &conf); err != nil || len(findings) != 0 {
		t.Fatalf("a fresh research ward's lint = %v %v", findings, err)
	}
}

// plantV1 puts the pre-28 research seed back into a vault's templates
// directory, as an older home has it.
func plantV1(t *testing.T, tmpl string) {
	t.Helper()
	if err := os.RemoveAll(tmpl); err != nil {
		t.Fatal(err)
	}
	if err := fs.WalkDir(templateV1FS, "templates_v1/research", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := templateV1FS.ReadFile(path)
		if err != nil {
			return err
		}
		dest := filepath.Join(tmpl, filepath.ToSlash(path[len("templates_v1/research/"):]))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dest, raw, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
}

// assertCarried checks a templates/research that was carried forward.
func assertCarried(t *testing.T, tmpl string) {
	t.Helper()
	for _, gone := range []string{"canonical.md", "log.md", "plan.md", "spec.md", "apps", "reports"} {
		if _, err := os.Stat(filepath.Join(tmpl, gone)); !os.IsNotExist(err) {
			t.Fatalf("the carried template still has %s", gone)
		}
	}
	for _, kept := range []string{"AGENTS.md", "ward-conf.yaml", "wiki", "src", ".attachments", ".zbot/config.yaml"} {
		if _, err := os.Stat(filepath.Join(tmpl, kept)); err != nil {
			t.Fatalf("the carried template lacks %s: %v", kept, err)
		}
	}
	if raw, _ := os.ReadFile(filepath.Join(tmpl, "AGENTS.md")); !strings.Contains(string(raw), "Four things") {
		t.Fatalf("AGENTS.md was not carried:\n%s", raw)
	}
}

// assertNotCarried checks a templates/research the carry left alone: the
// v1 pages are still there, no file was rewritten, and none of the new
// entries were seeded beside them (a ward created from it lints clean
// against its own conf).
func assertNotCarried(t *testing.T, tmpl string) {
	t.Helper()
	for _, still := range []string{"canonical.md", "log.md", "plan.md", "spec.md", "apps", "reports"} {
		if _, err := os.Stat(filepath.Join(tmpl, still)); err != nil {
			t.Fatalf("an untouched template lost %s: %v", still, err)
		}
	}
	for _, fresh := range []string{"src", ".attachments"} {
		if _, err := os.Stat(filepath.Join(tmpl, fresh)); err == nil {
			t.Fatalf("an untouched template gained %s", fresh)
		}
	}
	v1, _ := templateV1FS.ReadFile("templates_v1/research/AGENTS.md")
	if raw, _ := os.ReadFile(filepath.Join(tmpl, "AGENTS.md")); !bytes.Equal(raw, v1) {
		t.Fatalf("an untouched template's AGENTS.md was rewritten:\n%s", raw)
	}
}

// TestResearchTemplateUpgrade (28): a vault whose .templates/research is
// the pre-28 seed is carried forward (and an interrupted carry resumes);
// one the owner edited, extended — even with an empty file — is untouched,
// as is every ward.
func TestResearchTemplateUpgrade(t *testing.T) {
	ctx := context.Background()
	t.Run("carried", func(t *testing.T) {
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		// an existing ward keeps its own layout whatever happens to the template
		ward := filepath.Join(v.Root(), "stock-analysis")
		if err := os.MkdirAll(ward, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ward, "canonical.md"), []byte("# old\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
		if raw, _ := os.ReadFile(filepath.Join(ward, "canonical.md")); string(raw) != "# old\n" {
			t.Fatalf("a ward was touched: %q", raw)
		}
	})
	t.Run("mode kept", func(t *testing.T) {
		// a 0600 template (a umask-077 home) stays 0600 through the carry
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		if err := os.Chmod(filepath.Join(tmpl, "AGENTS.md"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
		if info, err := os.Stat(filepath.Join(tmpl, "AGENTS.md")); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("the carried AGENTS.md changed mode: %v %v", info, err)
		}
	})
	t.Run("after an interrupted rewrite", func(t *testing.T) {
		// a .carry-*.tmp left by a hard crash is ours: the carry still runs
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		if err := os.WriteFile(filepath.Join(tmpl, ".carry-123.tmp"), []byte("half"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
		if _, err := os.Stat(filepath.Join(tmpl, ".carry-123.tmp")); !os.IsNotExist(err) {
			t.Fatal("the leftover temp file stayed")
		}
	})
	t.Run("resumed", func(t *testing.T) {
		// a carry interrupted after AGENTS.md landed: the next boot finishes it
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		fresh, _ := templateFS.ReadFile("templates/research/AGENTS.md")
		if err := os.WriteFile(filepath.Join(tmpl, "AGENTS.md"), fresh, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
	})
	untouched := map[string]func(t *testing.T, tmpl string){
		"an extra file": func(t *testing.T, tmpl string) {
			if err := os.WriteFile(filepath.Join(tmpl, "my-notes.md"), []byte("# mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"an empty extra file": func(t *testing.T, tmpl string) {
			if err := os.WriteFile(filepath.Join(tmpl, ".DS_Store"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"an edited conf": func(t *testing.T, tmpl string) {
			edited, _ := templateV1FS.ReadFile("templates_v1/research/ward-conf.yaml")
			if err := os.WriteFile(filepath.Join(tmpl, "ward-conf.yaml"), append(edited, "# mine\n"...), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"an extra empty directory": func(t *testing.T, tmpl string) {
			if err := os.MkdirAll(filepath.Join(tmpl, "pages"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"a symlinked file": func(t *testing.T, tmpl string) {
			// the seed's own text behind a link to a file outside the tree:
			// still not ours to replace (the link must survive the boot)
			v1, _ := templateV1FS.ReadFile("templates_v1/research/AGENTS.md")
			outside := filepath.Join(t.TempDir(), "agents.md")
			if err := os.WriteFile(outside, v1, 0o644); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(tmpl, "AGENTS.md")
			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, target); err != nil {
				t.Fatal(err)
			}
		},
	}
	t.Run("an empty directory is seeded", func(t *testing.T) {
		// an owner emptied it, or a crash left it so: the current tree seeds;
		// v1's empty directories and our own interrupted temp file go first
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		if err := os.RemoveAll(tmpl); err != nil {
			t.Fatal(err)
		}
		for _, sub := range []string{"apps", "reports"} {
			if err := os.MkdirAll(filepath.Join(tmpl, sub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(tmpl, ".carry-7.tmp"), []byte("half"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
		if _, err := os.Stat(filepath.Join(tmpl, ".carry-7.tmp")); !os.IsNotExist(err) {
			t.Fatal("the leftover temp file stayed")
		}
	})
	t.Run("a deleted changed file is seeded", func(t *testing.T) {
		// the owner deleted v1's AGENTS.md: the rest carries, the walk fills
		// the file back (as the write-once seed always did)
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		if err := os.Remove(filepath.Join(tmpl, "AGENTS.md")); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		assertCarried(t, tmpl)
	})
	t.Run("carried twice writes nothing", func(t *testing.T) {
		// a carried tree is current: the next boot rewrites none of its files
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		before := map[string]time.Time{}
		for _, rel := range []string{"AGENTS.md", "ward-conf.yaml"} {
			info, err := os.Stat(filepath.Join(tmpl, rel))
			if err != nil {
				t.Fatal(err)
			}
			before[rel] = info.ModTime()
		}
		past := time.Now().Add(-2 * time.Hour)
		for rel := range before {
			if err := os.Chtimes(filepath.Join(tmpl, rel), past, past); err != nil {
				t.Fatal(err)
			}
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatal(err)
		}
		for rel := range before {
			info, err := os.Stat(filepath.Join(tmpl, rel))
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(past) {
				t.Fatalf("%s was rewritten on the second boot (mtime %v, want %v)", rel, info.ModTime(), past)
			}
		}
	})
	t.Run("a file where the directory belongs", func(t *testing.T) {
		// not ours to judge and not a panic: boot lives, nothing is seeded
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		if err := os.RemoveAll(tmpl); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tmpl, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatalf("boot must live: %v", err)
		}
		if raw, _ := os.ReadFile(tmpl); string(raw) != "mine\n" {
			t.Fatalf("the file was replaced: %q", raw)
		}
	})
	t.Run("a read-only directory is left as it is", func(t *testing.T) {
		// a v1 template the carry cannot rewrite: boot lives, the tree stays
		// v1, nothing is seeded — a ward still creates from it
		if os.Geteuid() == 0 {
			t.Skip("root writes through a read-only mode")
		}
		v := seedVault(t)
		tmpl := filepath.Join(v.Root(), templatesDir, "research")
		plantV1(t, tmpl)
		if err := os.Chmod(tmpl, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(tmpl, 0o755) })
		if err := Bootstrap(ctx, v.Root()); err != nil {
			t.Fatalf("boot must live: %v", err)
		}
		if _, err := os.Stat(filepath.Join(tmpl, "canonical.md")); err != nil {
			t.Fatalf("the v1 tree did not stay: %v", err)
		}
		if _, err := os.Stat(filepath.Join(tmpl, "src")); err == nil {
			t.Fatal("the un-carried tree was seeded into")
		}
	})
	for name, plant := range untouched {
		t.Run(name, func(t *testing.T) {
			v := seedVault(t)
			tmpl := filepath.Join(v.Root(), templatesDir, "research")
			plantV1(t, tmpl)
			plant(t, tmpl)
			if err := Bootstrap(ctx, v.Root()); err != nil {
				t.Fatal(err)
			}
			assertNotCarried(t, tmpl)
			if info, err := os.Lstat(filepath.Join(tmpl, "AGENTS.md")); name == "a symlinked file" && (err != nil || info.Mode()&os.ModeSymlink == 0) {
				t.Fatalf("the symlink was replaced: %v %v", info, err)
			}
		})
	}
}

// TestMigrateV2LeavesResearchWardsFourThings (28): a research ward is
// AGENTS.md, wiki/, src/, .attachments/ — the v2 homes (reports/, apps/)
// are not added to it at boot; other wards still get them.
func TestMigrateV2LeavesResearchWardsFourThings(t *testing.T) {
	root := t.TempDir()
	conf, _ := templateFS.ReadFile("templates/research/ward-conf.yaml")
	for name, archetype := range map[string][]byte{"notes": nil, "thesis": conf} {
		ward := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Join(ward, ".zbot"), 0o755); err != nil {
			t.Fatal(err)
		}
		if archetype != nil {
			if err := os.WriteFile(filepath.Join(ward, confFile), archetype, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := MigrateV2(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	for _, home := range []string{"reports", "apps"} {
		if _, err := os.Stat(filepath.Join(root, "notes", home)); err != nil {
			t.Fatalf("a plain ward still gets %s: %v", home, err)
		}
		if _, err := os.Stat(filepath.Join(root, "thesis", home)); !os.IsNotExist(err) {
			t.Fatalf("a research ward gained %s", home)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "thesis", "wiki")); err != nil {
		t.Fatalf("a research ward gets wiki/: %v", err)
	}
}

// TestVaultWardDir (34): the locator seam names a member ward's directory
// and refuses the rest — a link is not a member (Detail's rule), a file
// is not a ward, a path is not a name.
func TestVaultWardDir(t *testing.T) {
	root := t.TempDir()
	if err := Bootstrap(context.Background(), root); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "thesis"), 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := Open(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	dir, ok := v.WardDir("thesis")
	if !ok || dir != filepath.Join(root, "thesis") {
		t.Fatalf("thesis = %q %v", dir, ok)
	}
	if err := os.Symlink(filepath.Join(root, "thesis"), filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, name := range []string{"linked", "missing", "", ".", "..", "a/b", "thesis/..", ".templates"} {
		if d, ok := v.WardDir(name); ok {
			t.Fatalf("%q named %q", name, d)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if d, ok := v.WardDir("file"); ok {
		t.Fatalf("a file named %q", d)
	}
}
