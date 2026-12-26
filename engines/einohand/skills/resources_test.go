package skills

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// S8 — a skill's other files: what the load lists, and how one is read.
// Each test fails on its plant (docs/architecture/design/skills-decision-model-s8.md).

// folderSkill seeds a skill folder holding more than its SKILL.md and scans it.
func folderSkill(t *testing.T, root, name string, files map[string]string) []registry.SkillEntry {
	t.Helper()
	skillsRootInto(t, root, name, fm(name, "Has files beside it.\n"))
	for rel, content := range files {
		p := filepath.Join(root, name, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return scan(t, root, "user")
}

func TestFilesListsWhatSitsBesideTheSkill(t *testing.T) {
	root := t.TempDir()
	rows := folderSkill(t, root, "packed", map[string]string{
		"references/notes.md": "notes", "templates/letter.md": "a letter", "assets/logo.png": "\x89PNG\x00\x01", "scripts/run.py": "print(1)",
		".git/config": "hidden", ".hidden.md": "hidden", "node_modules/lib.js": "skipped",
	})
	entry := rows[0]
	if err := os.Symlink(filepath.Join(t.TempDir(), "elsewhere"), filepath.Join(root, "packed", "linked")); err == nil {
		defer os.RemoveAll(filepath.Join(root, "packed", "linked"))
	}
	got := Files(entry)
	var paths []string
	for _, f := range got {
		paths = append(paths, f.Path)
	}
	want := []string{"references/notes.md", "scripts/run.py", "templates/letter.md", "assets/logo.png"}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("regular files beside SKILL.md, text before binary, alphabetical, links and hidden entries never: %v", paths)
	}
	if !got[3].Binary || got[0].Binary || got[0].Bytes != 5 {
		t.Fatalf("sizes and kinds: %+v", got)
	}
	line := FileLine(got)
	if !strings.HasPrefix(line, "Files beside it: references/notes.md (5 B) · scripts/run.py (8 B, run: python3) · templates/letter.md (8 B) · assets/logo.png (6 B, binary)") {
		t.Fatalf("the listing: %q", line)
	}
	if FileLine(nil) != "" {
		t.Fatal("no files, no line")
	}
	// how a script is run: the shebang first, then the extension, then its mode; no rule, no tag
	if err := os.WriteFile(filepath.Join(root, "packed", "scripts", "tool"), []byte("#!/usr/bin/env node\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packed", "go"), []byte("package main\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "packed", "data.ini"), []byte("[a]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tags := map[string]File{}
	for _, f := range Files(entry) {
		tags[f.Path] = f
	}
	if tags["scripts/tool"].Interp != "node" || tags["go"].Interp != "./" || tags["data.ini"].Interp != "" || tags["assets/logo.png"].Interp != "" {
		t.Fatalf("shebang, then mode, then nothing; a binary is never a script: %+v", tags)
	}
	if !strings.Contains(FileLine(Files(entry)), "go (13 B, executable)") {
		t.Fatalf("an executable by mode is tagged so: %q", FileLine(Files(entry)))
	}

	many := map[string]string{}
	for i := range 90 {
		many[filepath.Join("tests", strings.Repeat("d", 1+i%3), "file"+string(rune('a'+i%26))+strings.Repeat("x", i/26)+".txt")] = "x"
	}
	rows = folderSkill(t, root, "many", many)
	got = Files(rows[0])
	line = FileLine(got)
	if !strings.Contains(line, "and ") || len(line) > MaxListedText+80 {
		t.Fatalf("capped entries, bounded text, the rest counted: %d bytes, %q", len(line), line)
	}
}

func TestReadResourceAdmitsLikeTheLoad(t *testing.T) {
	root := t.TempDir()
	rows := folderSkill(t, root, "packed", map[string]string{"references/notes.md": "THE NOTES\n", "references/big.md": strings.Repeat("k", LoadMaxBytes+10), "assets/logo.png": "\x89PNG\x00"})
	// a person-only skill beside the first, under the same source root
	soloRoot := skillsRoot(t, map[string]string{"solo": fm("solo", "PERSON ONLY\n")})
	solo := scan(t, soloRoot, "user")[0]
	solo.Disabled = true
	entries := append(append([]registry.SkillEntry{}, rows...), solo)
	roots := under(root)
	read := func(name, path string) domain.Result {
		return ReadResource(context.Background(), entries, roots, name, path)
	}
	if r := read("packed", "references/notes.md"); r.Err != nil || !strings.HasPrefix(r.Output, "File packed/references/notes.md (10 B, from the skill's folder):\nTHE NOTES\n") {
		t.Fatalf("a file comes back whole under its header:\n%s", r.Output)
	}
	// the load's admission first: a person-only skill is refused as a load refuses it
	if r := read("solo", "references/notes.md"); !strings.HasPrefix(r.Output, "[not_available] skill_read: ") || !strings.Contains(r.Output, "person-only") {
		t.Fatalf("admission is the load's:\n%s", r.Output)
	}
	// missing: refused by name, with what the folder holds, and the sentence
	r := read("packed", "references/missing.md")
	if !strings.HasPrefix(r.Output, "[not_available] skill_read: \"references/missing.md\" in \"packed\" was not read") || !strings.Contains(r.Output, "The folder holds: ") || !strings.Contains(r.Output, "You have not read it; do not proceed as if you had.") {
		t.Fatalf("a missing file is refused by name, never a silent nothing:\n%s", r.Output)
	}
	// a tighter root than the load's: a sibling in the same source root is out of reach
	if err := os.MkdirAll(filepath.Join(soloRoot, "solo", "references"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(soloRoot, "solo", "references", "secret.md"), []byte("SECRET\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := read("packed", "../solo/references/secret.md"); !strings.HasPrefix(r.Output, "[denied]") || strings.Contains(r.Output, "SECRET") {
		t.Fatalf("a path cannot leave the skill's own folder:\n%s", r.Output)
	}
	if r := read("packed", filepath.Join(root, "packed", "references", "notes.md")); !strings.HasPrefix(r.Output, "[denied]") {
		t.Fatalf("an absolute path is refused:\n%s", r.Output)
	}
	// binary and oversized: refused whole, with the size
	if r := read("packed", "assets/logo.png"); !strings.Contains(r.Output, "is a binary file") || strings.Contains(r.Output, "PNG") {
		t.Fatalf("binary refused, its bytes never returned:\n%s", r.Output)
	}
	if r := read("packed", "references/big.md"); !strings.Contains(r.Output, "over the") || strings.Contains(r.Output, "kkkk") {
		t.Fatalf("over the ceiling, refused whole:\n%s", r.Output[:min(len(r.Output), 200)])
	}
	// the read's own cap, in bytes against the same budget
	ctx := WithAllowance(context.Background(), NewAllowance())
	for range MaxReadsPerExchange {
		if r := ReadResource(ctx, entries, roots, "packed", "references/notes.md"); r.Err != nil || strings.HasPrefix(r.Output, "[") {
			t.Fatalf("read %d: %s", MaxReadsPerExchange, r.Output)
		}
	}
	if r := ReadResource(ctx, entries, roots, "packed", "references/notes.md"); !strings.Contains(r.Output, "has read 6 of its 6 files") {
		t.Fatalf("the seventh read is refused:\n%s", r.Output)
	}
	// the bytes count against the exchange's, not the loads
	a := NewAllowanceWith(8, 20)
	ctx = WithAllowance(context.Background(), a)
	if err := a.ChargeRead(15); err != nil {
		t.Fatal(err)
	}
	if r := ReadResource(ctx, entries, roots, "packed", "references/notes.md"); !strings.Contains(r.Output, "of 20 bytes") {
		t.Fatalf("bytes are the same budget:\n%s", r.Output)
	}
	// headroom: refused with the numbers
	tight := WithHeadroom(context.Background(), Headroom{Limit: 1000, Used: 990})
	if r := ReadResource(tight, entries, roots, "packed", "references/notes.md"); !strings.Contains(r.Output, "free of the model's 1000") {
		t.Fatalf("headroom applies to a read:\n%s", r.Output)
	}
}
