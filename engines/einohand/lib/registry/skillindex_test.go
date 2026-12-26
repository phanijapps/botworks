package registry

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func writeSkill(t *testing.T, dir, name, front string) string {
	t.Helper()
	p := filepath.Join(dir, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("---\n"+front+"---\n\n# "+name+"\n\nBody.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestScanSkillDir (34): a directory of skill directories — every SKILL.md
// with Agent Skills frontmatter is an entry with its location, source and
// content hash; a skill marked disable-model-invocation is person-only;
// a directory without a SKILL.md is not a skill; a malformed one is
// reported, not loaded.
func TestScanSkillDir(t *testing.T) {
	dir := t.TempDir()
	a := writeSkill(t, dir, "alpha", "name: alpha\ndescription: Does alpha things.\n")
	writeSkill(t, dir, "hidden", "name: hidden\ndescription: Person-only.\ndisable-model-invocation: true\n")
	writeSkill(t, dir, "broken", "title: no name or description\n")
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "assets", "x.md"), []byte("not a skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, errs := ScanSkillDir(dir, "user")
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "broken") {
		t.Fatalf("errs = %v, want the malformed one named", errs)
	}
	if len(entries) != 2 || entries[0].Name != "alpha" || entries[1].Name != "hidden" {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Location != a || entries[0].Source != "user" || len(entries[0].ContentHash) != 64 || entries[0].Disabled {
		t.Fatalf("alpha = %+v", entries[0])
	}
	if !entries[1].Disabled {
		t.Fatalf("disable-model-invocation must mark the skill person-only: %+v", entries[1])
	}
	if got := entries[0].Row(); got != "- alpha: Does alpha things. ("+a+")" {
		t.Fatalf("row = %q", got)
	}
}

// TestSkillRows (34, S6): the FreeHand block — one line per skill the model
// may load, none for a person-only one, nothing at all for none. A prompt
// row is the name and the description alone: no path, since the verb takes a
// name; a long description is capped in runes at a boundary.
func TestSkillRows(t *testing.T) {
	if Rows(nil) != "" {
		t.Fatalf("no skills, no block: %q", Rows(nil))
	}
	entries := []SkillEntry{{Name: "alpha", Description: "Does alpha.", Location: "/s/alpha/SKILL.md"}, {Name: "hidden", Description: "Person-only.", Location: "/s/hidden/SKILL.md", Disabled: true}}
	got := Rows(entries)
	if !strings.HasPrefix(got, RowsIntro+"\n") || strings.Contains(got, "hidden") || !strings.HasSuffix(got, "\n- alpha: Does alpha.\n") {
		t.Fatalf("rows = %q", got)
	}
	if strings.Contains(got, "/s/alpha/SKILL.md") {
		t.Fatalf("a prompt row carries no path — the verb takes a name:\n%s", got)
	}
	// the cap: 200 runes, the ellipsis counted, cut at a word boundary
	long := strings.Repeat("word ", 100) // 500 runes
	row := SkillEntry{Name: "long", Description: long}.PromptRow()
	desc := strings.TrimSuffix(strings.TrimPrefix(row, "- long: "), "…")
	if n := utf8.RuneCountInString(strings.TrimPrefix(row, "- long: ")); n > RowsMaxDescription || n < RowsMaxDescription-8 {
		t.Fatalf("the capped description is %d runes: at most %d, and within one word of it", n, RowsMaxDescription)
	}
	if !strings.HasSuffix(row, "…") || !strings.HasPrefix(long, desc) || !strings.HasSuffix(desc, " ") {
		t.Fatalf("cut at a word boundary inside the original, with an ellipsis:\n%q", row)
	}
	// unspaced text keeps its beginning: a rune cut, never an empty description
	cjk := strings.Repeat("技能", 200)
	row = SkillEntry{Name: "cjk", Description: cjk}.PromptRow()
	if kept := strings.TrimSuffix(strings.TrimPrefix(row, "- cjk: "), "…"); utf8.RuneCountInString(kept) != RowsMaxDescription-1 || !strings.HasPrefix(cjk, kept) {
		t.Fatalf("an unspaced description is cut at a rune boundary:\n%q", row)
	}
	// an exact fit is untouched
	exact := strings.Repeat("a", RowsMaxDescription)
	if row := (SkillEntry{Name: "exact", Description: exact}).PromptRow(); row != "- exact: "+exact {
		t.Fatalf("an exact fit is untouched:\n%q", row)
	}
	if (SkillEntry{Name: "l", Location: "/x/SKILL.md"}).Row() != "- l:  (/x/SKILL.md)" {
		t.Fatalf("list and search rows keep the path: only the prompt's rows lean")
	}
}

// TestSkillIndexPrecedence (34): a ward skill named like a user skill is
// shadowed — the user's wins, the other is marked and not listed.
func TestSkillIndexPrecedence(t *testing.T) {
	user := []SkillEntry{{Name: "alpha", Description: "user", Location: "/u/alpha/SKILL.md", Source: "user"}}
	ward := []SkillEntry{{Name: "alpha", Description: "ward", Location: "/w/alpha/SKILL.md", Source: "ward:thesis"}, {Name: "beta", Description: "ward", Location: "/w/beta/SKILL.md", Source: "ward:thesis"}}
	merged, shadowed := WithUserPrecedence(user, ward)
	if len(merged) != 2 || merged[0].Source != "user" || merged[1].Name != "beta" || len(shadowed) != 1 || shadowed[0].Name != "alpha" {
		t.Fatalf("merged = %+v, shadowed = %+v", merged, shadowed)
	}
	// the index file carries every field, shadowed ones marked
	path := filepath.Join(t.TempDir(), "idx", "skills.json")
	all := append(merged, SkillEntry{Name: "alpha", Description: "ward", Location: "/w/alpha/SKILL.md", Source: "ward:thesis", ShadowedBy: "user"})
	if err := WriteSkillIndex(path, all); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	var back []SkillEntry
	if err := json.Unmarshal(raw, &back); err != nil || len(back) != 3 || back[2].ShadowedBy != "user" || back[0].ContentHash != "" {
		t.Fatalf("index = %s (%v)", raw, err)
	}
	for _, k := range []string{"name", "description", "location", "source", "content_hash", "semantic_meaning", "usecases"} {
		if !strings.Contains(string(raw), `"`+k+`"`) {
			t.Fatalf("the index lacks the %q key: %s", k, raw)
		}
	}
	info, _ := os.Stat(path)
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("index mode = %v", info.Mode())
	}
}

// TestSkillIsPersonOnly (34): the loader keeps a skill that carries the
// Agent Skills flag, and the spec records it.
func TestSkillIsPersonOnly(t *testing.T) {
	raw := "---\nname: s\ndescription: d\ndisable-model-invocation: yes\n---\nbody\n"
	name, desc, body, err := ParseSkillMD(raw)
	if err != nil || name != "s" || desc != "d" || body != "body\n" {
		t.Fatalf("parse = %q %q %q %v", name, desc, body, err)
	}
	if !SkillIsPersonOnly(raw) || SkillIsPersonOnly("---\nname: s\ndescription: d\n---\nb") {
		t.Fatal("the flag is read as the Agent Skills format defines it")
	}
}

// TestScanSkillDirEdges (34, round 1): a symlinked skill directory is a
// skill; a second directory with the same frontmatter name is reported
// and the first kept; a multi-line description is one row.
func TestScanSkillDirEdges(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "alpha", "name: alpha\ndescription: >\n  Does alpha\n  across lines.\n")
	writeSkill(t, dir, "alpha-copy", "name: alpha\ndescription: A copy.\n")
	if err := os.Symlink(filepath.Join(dir, "alpha"), filepath.Join(dir, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	entries, errs := ScanSkillDir(dir, "user")
	// the copy and the link both carry the name "alpha": two reports, one kept
	if len(errs) != 2 || !strings.Contains(errs[0].Error(), "duplicate skill name") || !strings.Contains(errs[1].Error(), "duplicate skill name") {
		t.Fatalf("errs = %v", errs)
	}
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name] = true
	}
	if !names["alpha"] || len(entries) != 1 || entries[0].Row() != "- alpha: Does alpha across lines. ("+filepath.Join(dir, "alpha", "SKILL.md")+")" {
		t.Fatalf("entries = %+v", entries)
	}
}

// TestSkillFrontmatterSinks (34, round 2): the Agent Skills packaging keys
// decode in any shape — compatibility as a mapping, a scalar, a sequence —
// and the skill loads.
func TestSkillFrontmatterSinks(t *testing.T) {
	for name, compat := range map[string]string{"mapping": "compatibility:\n  requires: x\n", "scalar": "compatibility: none\n", "sequence": "compatibility:\n  - a\n  - b\n"} {
		raw := "---\nname: s\ndescription: d\n" + compat + "license: MIT\nmetadata:\n  version: \"1\"\n---\nbody\n"
		if n, _, _, err := ParseSkillMD(raw); err != nil || n != "s" {
			t.Fatalf("%s: %q %v", name, n, err)
		}
	}
}

// TestScanSkillDirWardSourceRefusesLinks (34, round 2): a ward's skills are
// read with containment — a symlinked skill directory is skipped for a
// ward source, followed for the user's.
func TestScanSkillDirWardSourceRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	writeSkill(t, dir, "alpha", "name: alpha\ndescription: a\n")
	if err := os.Symlink(filepath.Join(dir, "alpha"), filepath.Join(dir, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	user, uerrs := ScanSkillDir(dir, "user")
	ward, werrs := ScanSkillDir(dir, "ward:thesis")
	// the user's scan follows the link: the duplicate is reported; the ward's never sees it
	if len(user) != 1 || len(uerrs) != 1 || len(ward) != 1 || len(werrs) != 0 || ward[0].Location != filepath.Join(dir, "alpha", "SKILL.md") {
		t.Fatalf("user = %+v %v, ward = %+v %v", user, uerrs, ward, werrs)
	}
}

// TestLoaderFollowsASymlinkedSkillDir (34, round 2): the loader and the
// index agree — a symlinked skill directory is a skill.
func TestLoaderFollowsASymlinkedSkillDir(t *testing.T) {
	root := t.TempDir()
	skills := filepath.Join(root, "skills")
	writeSkill(t, skills, "beta", "name: beta\ndescription: b\n")
	if err := os.Symlink(filepath.Join(skills, "beta"), filepath.Join(skills, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	snap, errs := New().LoadAll(Dirs{Skills: skills})
	if len(errs) == 0 {
		t.Fatalf("the second directory with one name must be reported: %v", errs)
	}
	if len(snap.Skills) != 1 || snap.Skills["beta"].Path != filepath.Join(skills, "beta") {
		t.Fatalf("skills = %+v", snap.Skills)
	}
}

func entry(name, desc string, rest ...string) SkillEntry {
	e := SkillEntry{Name: name, Description: desc, Location: "/s/" + name + "/SKILL.md", Source: "user"}
	if len(rest) > 0 {
		e.SemanticMeaning = rest[0]
	}
	if len(rest) > 1 {
		e.UseCases = rest[1:]
	}
	return e
}

// TestSkillSearchRanking (35): a term's presence per field × a smoothed IDF — the name weighs most,
// the semantic fields least but enough to find a skill its name and
// description never mention; a person-only or shadowed skill never
// matches; no match is an empty result.
func TestSkillSearchRanking(t *testing.T) {
	entries := []SkillEntry{
		entry("pdf", "Read, create, or review PDF files.", "document extraction"),
		entry("book-reader", "Chunk and analyse long documents.", "reading books, studying"),
		entry("clean-code", "Pragmatic coding standards.", "code quality"),
		entry("hidden", "PDF secrets.", "", "pdf"),
	}
	entries[3].Disabled = true
	got := Search(entries, "pdf")
	if len(got) != 1 || got[0].Name != "pdf" {
		t.Fatalf("pdf = %+v", got)
	}
	// the semantic field answers a query the name and description never mention
	got = Search(entries, "code quality")
	if len(got) != 1 || got[0].Name != "clean-code" {
		t.Fatalf("code quality = %+v", got)
	}
	got = Search(entries, "studying books")
	if len(got) != 1 || got[0].Name != "book-reader" {
		t.Fatalf("studying books = %+v", got)
	}
	if got = Search(entries, "quantum chess"); len(got) != 0 {
		t.Fatalf("no match = %+v", got)
	}
	if got = Search(entries, "   "); len(got) != 0 {
		t.Fatalf("an empty query = %+v", got)
	}
	// a person-only skill never matches, by usecase either
	if got = Search(entries, "secrets"); len(got) != 0 {
		t.Fatalf("a person-only skill never matches: %+v", got)
	}
	// the name weighs most: a name match outranks a description match
	// listed before it — and a usecase list that repeats the word
	competing := []SkillEntry{entry("y", "a review of things"), entry("z", "nothing", "", "review", "review", "review"), entry("review", "nothing")}
	if got = Search(competing, "review"); len(got) != 3 || got[0].Name != "review" {
		t.Fatalf("a name match must outrank a description match and a repeated usecase: %+v", got)
	}
	// a term in two of a document's fields still counts that document once
	two := []SkillEntry{entry("x", "about x"), entry("y", "nothing x")}
	if got = Search(two, "x"); len(got) != 2 {
		t.Fatalf("df must count documents, not fields: %+v", got)
	}
	// punctuation is not a word character: a smart apostrophe or an em
	// dash never makes a term
	if got := terms("reader’s market—data — x"); len(got) != 5 || got[0] != "reader" || got[2] != "market" || got[3] != "data" {
		t.Fatalf("terms = %q", got)
	}
}

// TestListRowsIsNeverCapped (35, round 1): a list is a list — every offered
// skill, with the introduction; the prompt's Rows caps, the lists do not.
func TestListRowsIsNeverCapped(t *testing.T) {
	var entries []SkillEntry
	for i := 0; i < RowsMax+5; i++ {
		entries = append(entries, entry("u"+strings.Repeat("x", i+1), "d"))
	}
	if got := ListRows(entries); strings.Count(got, "\n- ") != RowsMax+5 || strings.Contains(got, "more") || !strings.HasSuffix(got, "\n") {
		t.Fatalf("a list was capped or trimmed: %d rows\n%s", strings.Count(got, "\n- "), got)
	}
	if ListRows(nil) != "" {
		t.Fatal("no skills, no list")
	}
}

// TestCarrySemantic (35): the semantic fields survive a rescan while the
// skill's content hash is unchanged; a changed skill starts empty; a new
// skill has none.
func TestCarrySemantic(t *testing.T) {
	prev := []SkillEntry{
		{Name: "a", Source: "user", Location: "/s/a/SKILL.md", ContentHash: "h1", SemanticMeaning: "does a", UseCases: []string{"for x"}},
		{Name: "b", Source: "user", Location: "/s/b/SKILL.md", ContentHash: "h2", SemanticMeaning: "does b"},
	}
	next := []SkillEntry{
		{Name: "a", Source: "user", Location: "/s/a/SKILL.md", ContentHash: "h1"},
		{Name: "b", Source: "user", Location: "/s/b/SKILL.md", ContentHash: "h3"}, // edited
		{Name: "c", Source: "user", Location: "/s/c/SKILL.md", ContentHash: "h4"},
	}
	got := CarrySemantic(prev, next)
	if got[0].SemanticMeaning != "does a" || len(got[0].UseCases) != 1 {
		t.Fatalf("an unchanged skill lost its fields: %+v", got[0])
	}
	if got[1].SemanticMeaning != "" {
		t.Fatalf("an edited skill kept stale fields: %+v", got[1])
	}
	if got[2].SemanticMeaning != "" || got[2].ContentHash != "h4" {
		t.Fatalf("a new skill = %+v", got[2])
	}
	if next[0].SemanticMeaning != "" {
		t.Fatal("the input slice was mutated")
	}
}

// TestRowsTrim (35): with more skills than the prompt lists, the ward's
// come first, the user's fill the rest, and a last line names the way to
// the rest; at or under the cap nothing changes.
func TestRowsTrim(t *testing.T) {
	var entries []SkillEntry
	for i := 0; i < RowsMax; i++ {
		entries = append(entries, entry("u"+strings.Repeat("x", i+1), "user skill"))
	}
	full := Rows(entries)
	if strings.Count(full, "\n- ") != RowsMax || strings.Contains(full, "more") {
		t.Fatalf("at the cap nothing is trimmed:\n%s", full)
	}
	entries = append(entries, entry("ward-skill", "the ward's"), entry("last", "over the cap"))
	for i := range entries {
		if entries[i].Name == "ward-skill" {
			entries[i].Source = "ward:thesis"
		}
	}
	tr := Rows(entries)
	if strings.Count(tr, "\n- ") != RowsMax {
		t.Fatalf("rows over the cap:\n%s", tr)
	}
	if w, u := strings.Index(tr, "- ward-skill:"), strings.Index(tr, "- ux:"); w < 0 || u < 0 || w > u {
		t.Fatalf("the ward's skills do not lead (or the user's are out of order):\n%s", tr)
	}
	if strings.Contains(tr, "- last:") {
		t.Fatalf("an over-cap skill was listed:\n%s", tr)
	}
	if !strings.HasSuffix(tr, "… and 2 more: `karta skill list` enumerates them; `karta skill search \"…\"` finds a match.\n") {
		t.Fatalf("the footer does not name the way to the rest:\n%s", tr)
	}
}

// TestRowsNameTheSearch (35c): the first prompt's rows say how to find a
// skill by what it is for — with few rows too, not only when rows are
// left out (the NFL run: thirteen rows, none a match, and no word about
// the search). A list — `karta skill list`, the ward packet — is already
// a list: it keeps the plain sentence.
func TestRowsNameTheSearch(t *testing.T) {
	entries := []SkillEntry{entry("alpha", "Does alpha."), entry("beta", "Does beta.")}
	rows := Rows(entries)
	intro, _, _ := strings.Cut(rows, "\n")
	// the condition too: the search is for when no row matches, not before
	// every task (design D2)
	lower := strings.ToLower(intro)
	if !strings.Contains(intro, `karta skill search "`) || !strings.Contains(intro, "what it is for") || !strings.Contains(lower, "no row does") {
		t.Fatalf("the prompt's rows do not name the search:\n%s", rows)
	}
	// S6: the verb, and what a loaded skill is
	if !strings.Contains(intro, "`karta skill load NAME`") || !strings.Contains(intro, "grants no access, tool or consent") || !strings.Contains(intro, "the person's request") {
		t.Fatalf("the prompt's rows name the verb and say what a loaded skill is:\n%s", rows)
	}
	if list := ListRows(entries); strings.Contains(list, "skill search") {
		t.Fatalf("a list needs no pointer:\n%s", list)
	}
}
