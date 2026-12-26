package skills

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// S1 — the load. Each test fails on its plant
// (docs/architecture/design/skills-decision-model-s1.md).

// skillsRoot makes a skills directory holding the given skills by name; each
// body is a SKILL.md's, frontmatter included — the registry indexes none
// without it.
func skillsRoot(t *testing.T, bodies map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range bodies {
		skillsRootInto(t, root, name, body)
	}
	return root
}

// fm is a SKILL.md with frontmatter around a body.
func fm(name, body string) string {
	return "---\nname: " + name + "\ndescription: The " + name + " procedure\n---\n\n" + body
}

func scan(t *testing.T, root, source string) []registry.SkillEntry {
	t.Helper()
	rows, errs := registry.ScanSkillDir(root, source)
	if len(errs) > 0 {
		t.Fatalf("scan: %v", errs)
	}
	return rows
}

func under(root string) LoadRoots {
	return func(registry.SkillEntry) (string, bool) { return root, true }
}

const alphaBody = "---\nname: alpha\ndescription: The alpha procedure\n---\n\n# Alpha\n\nDo the thing in order.\n"

func TestLoadToolReturnsTheBody(t *testing.T) {
	root := skillsRoot(t, map[string]string{"alpha": alphaBody, "beta": fm("beta", "# Beta\n\nAnother.\n")})
	rows := scan(t, root, "user")
	tool := NewLoadTool(func() []registry.SkillEntry { return rows }, under(root))
	res := tool.Exec(context.Background(), `{"name":"alpha"}`)
	if res.Err != nil {
		t.Fatalf("load: %+v", res)
	}
	head := "Skill: alpha\nSource: user\nPath: " + filepath.Join(root, "alpha", "SKILL.md") + "\nAbout "
	// S8: the header then names the folder, what relative paths resolve against
	if !strings.HasPrefix(res.Output, head) || !strings.HasSuffix(res.Output, " tokens.\nFolder: "+filepath.Join(root, "alpha")+"/\n\n"+alphaBody) {
		t.Fatalf("the body under its header:\n%s", res.Output)
	}
	i := strings.Index(res.Output, "\nAbout ") + len("\nAbout ")
	if got := res.Output[i : i+len("0123")]; got == "" || !strings.HasPrefix(res.Output[i:], itoa(EstimateTokens([]byte(alphaBody)))+" tokens.\nFolder: ") {
		t.Fatalf("an estimate precedes the body:\n%s", res.Output)
	}
	if want := EstimateTokens([]byte(alphaBody)); !strings.Contains(res.Output, "About "+itoa(want)+" tokens.") {
		t.Fatalf("the estimate is ceil(bytes/3) = %d:\n%s", want, res.Output)
	}
	if !strings.Contains(res.Output, "name: alpha") {
		t.Fatalf("the whole file is the body, frontmatter included:\n%s", res.Output)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// sized makes a skill whose loaded result — header and body — is exactly total bytes.
func sized(t *testing.T, root, name string, total int) []registry.SkillEntry {
	t.Helper()
	pad := max(total-200, 10)
	for range 8 {
		os.RemoveAll(filepath.Join(root, name))
		skillsRootInto(t, root, name, fm(name, strings.Repeat("x", pad)))
		rows := scan(t, root, "user")
		body, _ := os.ReadFile(filepath.Join(root, name, "SKILL.md"))
		var mine []registry.SkillEntry
		for _, r := range rows {
			if r.Name == name {
				// the body the file holds, byte for byte
				mine = []registry.SkillEntry{r}
			}
		}
		got := len(header(mine[0], EstimateTokens(body))) + len(FolderLine(mine[0])) + len(filesLine(Files(mine[0]))) + 1 + len(body)
		if got == total {
			return mine
		}
		pad += total - got
	}
	t.Fatalf("could not size %s to %d", name, total)
	return nil
}

func skillsRootInto(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadToolIsWholeOrRefused(t *testing.T) {
	root := t.TempDir()
	exact := sized(t, root, "exact", LoadMaxBytes)
	tool := NewLoadTool(func() []registry.SkillEntry { return exact }, under(root))
	res := tool.Exec(context.Background(), `{"name":"exact"}`)
	if res.Err != nil || len(res.Output) != LoadMaxBytes || !strings.HasSuffix(res.Output, strings.Repeat("x", 50)) {
		t.Fatalf("a result of exactly the limit is returned whole:\nerr=%v len=%d", res.Err, len(res.Output))
	}
	over := sized(t, root, "over", LoadMaxBytes+1)
	tool = NewLoadTool(func() []registry.SkillEntry { return over }, under(root))
	res = tool.Exec(context.Background(), `{"name":"over"}`)
	if !strings.HasPrefix(res.Output, "[not_available] skill_load: \"over\" is "+itoa(LoadMaxBytes+1)+" bytes with its header, over the "+itoa(LoadMaxBytes)) || strings.Contains(res.Output, "xxxxx") {
		t.Fatalf("one byte over is refused with its size, no part returned:\n%s", res.Output)
	}
	small := skillsRoot(t, map[string]string{"small": fm("small", "first\nMIDDLE\nlast\n")})
	rows := scan(t, small, "user")
	res = NewLoadTool(func() []registry.SkillEntry { return rows }, under(small)).Exec(context.Background(), `{"name":"small"}`)
	if !strings.HasSuffix(res.Output, "first\nMIDDLE\nlast\n") {
		t.Fatalf("a small body is whole, middle intact:\n%s", res.Output)
	}
}

func TestLoadToolAdmitsOnlyWhatTheListingsOffer(t *testing.T) {
	root := skillsRoot(t, map[string]string{"solo": fm("solo", "Do the thing in order.\n"), "clash": fm("clash", "the winner's body\n")})
	rows := scan(t, root, "user")
	// What the registry hands a loader: rows sorted by name — clash, solo —
	// a person-only winner kept, the loser of a clash dropped. Mark solo
	// person-only and add a shadowed row the listings would never show.
	byName := map[string]registry.SkillEntry{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	solo := byName["solo"]
	solo.Disabled = true
	shadowed := byName["clash"]
	shadowed.ShadowedBy = "shadowed-by"
	rows = []registry.SkillEntry{byName["clash"], solo, shadowed}
	tool := NewLoadTool(func() []registry.SkillEntry { return rows }, under(root))
	if res := tool.Exec(context.Background(), `{"name":"solo"}`); !strings.HasPrefix(res.Output, "[denied] skill_load: \"solo\" is a person-only skill") || strings.Contains(res.Output, "Do the thing") {
		t.Fatalf("a person-only skill is refused, its body never returned:\n%s", res.Output)
	}
	if res := tool.Exec(context.Background(), `{"name":"clash"}`); res.Err != nil || !strings.HasSuffix(res.Output, "the winner's body\n") {
		t.Fatalf("the unshadowed row is the winner and loads:\n%s", res.Output)
	}
	res := tool.Exec(context.Background(), `{"name":"nonesuch"}`)
	if !strings.HasPrefix(res.Output, `[not_available] skill_load: no skill named "nonesuch"`) || strings.Contains(res.Output, "solo") || !strings.Contains(res.Output, "karta skill search") {
		t.Fatalf("an unknown name is refused; a person-only skill is not suggested:\n%s", res.Output)
	}
}

func TestLoadToolConfinement(t *testing.T) {
	root := t.TempDir()
	outside := skillsRoot(t, map[string]string{"outside": fm("outside", "SECRET OUTSIDE\n")})
	// a link under the root leading out of it
	if err := os.Symlink(filepath.Join(outside, "outside"), filepath.Join(root, "escape")); err != nil {
		t.Skip("symlinks unavailable")
	}
	hashOf := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}
	entries := []registry.SkillEntry{{Name: "escape", Source: "user", Location: filepath.Join(root, "escape", "SKILL.md"), ContentHash: hashOf(filepath.Join(outside, "outside", "SKILL.md"))}}
	tool := NewLoadTool(func() []registry.SkillEntry { return entries }, under(root))
	if res := tool.Exec(context.Background(), `{"name":"escape"}`); !strings.HasPrefix(res.Output, "[denied]") || strings.Contains(res.Output, "SECRET") {
		t.Fatalf("a link out of the root is refused, no bytes leaked:\n%s", res.Output)
	}
	// a non-regular file: a directory where the skill's file should be
	if err := os.MkdirAll(filepath.Join(root, "pipe"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries = []registry.SkillEntry{{Name: "pipe", Source: "user", Location: filepath.Join(root, "pipe"), ContentHash: "irrelevant: refused before the hash"}}
	if res := NewLoadTool(func() []registry.SkillEntry { return entries }, under(root)).Exec(context.Background(), `{"name":"pipe"}`); !strings.HasPrefix(res.Output, "[denied]") || !strings.Contains(res.Output, "not a regular file") {
		t.Fatalf("a directory is not a skill's file:\n%s", res.Output)
	}
	// a file replaced after indexing
	root2 := skillsRoot(t, map[string]string{"stable": fm("stable", "the stable procedure\n")})
	rows := scan(t, root2, "user")
	skillsRootInto(t, root2, "stable", fm("stable", "REPLACED\n"))
	res := NewLoadTool(func() []registry.SkillEntry { return rows }, under(root2)).Exec(context.Background(), `{"name":"stable"}`)
	if !strings.Contains(res.Output, "changed on disk since it was indexed") || strings.Contains(res.Output, "REPLACED") {
		t.Fatalf("a changed file is refused by its hash, the new bytes never returned:\n%s", res.Output)
	}
	// a source not open now: no root
	res = NewLoadTool(func() []registry.SkillEntry { return rows }, func(registry.SkillEntry) (string, bool) { return "", false }).Exec(context.Background(), `{"name":"stable"}`)
	if !strings.HasPrefix(res.Output, "[denied] skill_load: \"stable\" cannot be read now") {
		t.Fatalf("a closed source is refused:\n%s", res.Output)
	}
}

func TestLoadToolUnknownNameSuggests(t *testing.T) {
	root := skillsRoot(t, map[string]string{"alpine": strings.ReplaceAll(alphaBody, "alpha", "alpine"), "tidy": fm("tidy", "# Tidy\n")})
	rows := scan(t, root, "user")
	tool := NewLoadTool(func() []registry.SkillEntry { return rows }, under(root))
	if res := tool.Exec(context.Background(), `{"name":"alp"}`); !strings.Contains(res.Output, "Closest: alpine") || !strings.Contains(res.Output, "karta skill search") {
		t.Fatalf("the closest eligible name, and how to search:\n%s", res.Output)
	}
	if res := tool.Exec(context.Background(), `{"name":"  "}`); !strings.HasPrefix(res.Output, "[invalid_input] skill_load: a skill's name is required") {
		t.Fatalf("an empty name is refused:\n%s", res.Output)
	}
	if res := tool.Exec(context.Background(), `{"name":"zzz"}`); !strings.Contains(res.Output, "Run `karta skill search`") {
		t.Fatalf("nothing close: say how to search:\n%s", res.Output)
	}
}

func TestLoadToolAllowance(t *testing.T) {
	root := skillsRoot(t, map[string]string{"alpha": alphaBody})
	rows := scan(t, root, "user")
	tool := NewLoadTool(func() []registry.SkillEntry { return rows }, under(root))
	inExchange := func(id string) context.Context {
		return domain.WithRunScope(context.Background(), domain.RunScope{SessionID: "default", ExecutionID: id})
	}
	for i := range MaxLoadsPerExchange {
		if res := tool.Exec(inExchange("e1"), `{"name":"alpha"}`); res.Err != nil || strings.HasPrefix(res.Output, "[") {
			t.Fatalf("load %d of the exchange:\n%s", i+1, res.Output)
		}
	}
	if res := tool.Exec(inExchange("e1"), `{"name":"alpha"}`); !strings.Contains(res.Output, "this exchange has loaded 3 of its 3 skills") {
		t.Fatalf("the fourth load of an exchange is refused:\n%s", res.Output)
	}
	if res := tool.Exec(inExchange("e2"), `{"name":"alpha"}`); strings.HasPrefix(res.Output, "[") {
		t.Fatalf("another exchange has its own allowance:\n%s", res.Output)
	}
	// by headroom: a load that would not fit is refused with the numbers
	tight := WithHeadroom(context.Background(), Headroom{Limit: 1000, Used: 900})
	if res := tool.Exec(tight, `{"name":"alpha"}`); !strings.Contains(res.Output, "about 0 free of the model's 1000") {
		t.Fatalf("no room is refused with the numbers:\n%s", res.Output)
	}
	room := WithHeadroom(context.Background(), Headroom{Limit: 100000, Used: 100})
	if res := tool.Exec(room, `{"name":"alpha"}`); strings.HasPrefix(res.Output, "[") {
		t.Fatalf("room enough loads:\n%s", res.Output)
	}
}
