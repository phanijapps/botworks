package boot

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

// skillProvider is a ward provider over a directory of ward directories.
type skillProvider struct{ root string }

func (v *skillProvider) Root() string { return v.root }

// WardDir is the locator seam: a directory under the root, never entered.
func (v *skillProvider) WardDir(name string) (string, bool) {
	dir := filepath.Join(v.root, name)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", false
	}
	return dir, true
}
func (v *skillProvider) Vault() domain.WardVault            { return v }
func (v *skillProvider) NewHost() domain.WardHost           { return &skillHost{p: v} }
func (v *skillProvider) LocalOnlyWard(string) (bool, error) { return false, nil }
func (v *skillProvider) OrchestratorModel(string) string    { return "" }
func (v *skillProvider) Index(context.Context) ([]domain.WardInfo, error) {
	return []domain.WardInfo{{Name: "thesis"}, {Name: "notes"}}, nil
}
func (v *skillProvider) Detail(context.Context, string) (domain.WardDetail, error) {
	return domain.WardDetail{}, nil
}

// entered counts Reenter calls: the boot index must enter nothing.
var entered int

// skillHost enters wards by directory.
type skillHost struct {
	domain.WardHost // only Reenter and Leave are used; the rest must not be
	p               *skillProvider
}

func (h *skillHost) Reenter(_ context.Context, name string) (*domain.WardView, error) {
	entered++
	dir := filepath.Join(h.p.root, name)
	if _, err := os.Stat(dir); err != nil {
		return nil, err
	}
	return &domain.WardView{Name: name, Dir: dir}, nil
}
func (h *skillHost) Leave() {}

func writeSkillMD(t *testing.T, path, name, desc string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: "+name+"\ndescription: "+desc+"\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestSkillIndexWrittenAtBoot (34): the index lists the user's skills and
// every ward's; a ward skill named like a user skill is shadowed, marked
// in the file, and named for the log.
func TestSkillIndexWrittenAtBoot(t *testing.T) {
	home := t.TempDir()
	vault := &skillProvider{root: t.TempDir()}
	writeSkillMD(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "the user's alpha")
	writeSkillMD(t, filepath.Join(home, "skills", "hidden", "SKILL.md"), "hidden", "person-only")
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".agents", "skills", "alpha", "SKILL.md"), "alpha", "the ward's alpha")
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".agents", "skills", "beta", "SKILL.md"), "beta", "the ward's beta")
	writeSkillMD(t, filepath.Join(vault.root, "notes", ".agents", "skills", "gamma", "SKILL.md"), "gamma", "another ward's")
	// two wards keep one name and no user skill has it: both listed, neither shadowed
	writeSkillMD(t, filepath.Join(vault.root, "notes", ".agents", "skills", "twin", "SKILL.md"), "twin", "notes' twin")
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".agents", "skills", "twin", "SKILL.md"), "twin", "thesis' twin")
	if _, err := writeSkillIndex(context.Background(), home, vault); err != nil {
		t.Fatal(err)
	}
	if entered != 0 {
		t.Fatalf("the boot index entered %d ward(s) — it must only locate them", entered)
	}
	raw, err := os.ReadFile(SkillIndexPath(home))
	if err != nil {
		t.Fatal(err)
	}
	var entries []registry.SkillEntry
	if err := json.Unmarshal(raw, &entries); err != nil {
		t.Fatalf("index: %v", err)
	}
	byName := map[string]registry.SkillEntry{}
	for _, e := range entries {
		byName[e.Name+"/"+e.Source] = e
	}
	if len(entries) != 7 || byName["alpha/user"].Description != "the user's alpha" || byName["beta/ward:thesis"].Location == "" || byName["gamma/ward:notes"].Source != "ward:notes" {
		t.Fatalf("index = %s", raw)
	}
	for _, k := range []string{"twin/ward:thesis", "twin/ward:notes"} {
		if e, ok := byName[k]; !ok || e.ShadowedBy != "" {
			t.Fatalf("a ward-vs-ward collision must be listed twice, never shadowed: %s = %+v", k, e)
		}
	}
	if sh := byName["alpha/ward:thesis"]; sh.ShadowedBy != "user" {
		t.Fatalf("the ward's alpha is not marked shadowed: %+v", sh)
	}
	// the semantic fields carry over an unchanged skill (35), not an edited one
	prev, _ := readSkillIndex(SkillIndexPath(home))
	for i := range prev {
		if prev[i].Name == "alpha" && prev[i].Source == "user" {
			prev[i].SemanticMeaning, prev[i].UseCases = "does alpha", []string{"for a"}
		}
		if prev[i].Name == "beta" {
			prev[i].SemanticMeaning = "stale"
			prev[i].ContentHash = "old-hash"
		}
		if prev[i].Name == "alpha" && strings.HasPrefix(prev[i].Source, "ward:") {
			prev[i].SemanticMeaning = "the ward's alpha, shadowed"
		}
	}
	if err := registry.WriteSkillIndex(SkillIndexPath(home), prev); err != nil {
		t.Fatal(err)
	}
	if _, err := writeSkillIndex(context.Background(), home, vault); err != nil {
		t.Fatal(err)
	}
	after, _ := readSkillIndex(SkillIndexPath(home))
	for _, e := range after {
		if e.Name == "alpha" && e.Source == "user" && (e.SemanticMeaning != "does alpha" || len(e.UseCases) != 1) {
			t.Fatalf("an unchanged skill lost its semantic fields: %+v", e)
		}
		if e.Name == "beta" && e.SemanticMeaning != "" {
			t.Fatalf("an edited skill kept stale fields: %+v", e)
		}
		if e.Name == "alpha" && strings.HasPrefix(e.Source, "ward:") && e.SemanticMeaning != "the ward's alpha, shadowed" {
			t.Fatalf("a shadowed skill lost its semantic fields: %+v", e)
		}
	}
	// the log's names
	shadowed, err := writeSkillIndex(context.Background(), home, vault)
	if err != nil || len(shadowed) != 1 || !strings.HasPrefix(shadowed[0], "alpha (ward:") {
		t.Fatalf("shadowed = %v, %v", shadowed, err)
	}
}

// TestSkillRowsFollowTheActiveWard (34): a session's rows are the user's
// skills plus its active ward's, read fresh; the user's wins a collision.
func TestSkillRowsFollowTheActiveWard(t *testing.T) {
	home := t.TempDir()
	vault := &skillProvider{root: t.TempDir()}
	writeSkillMD(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "the user's alpha")
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".agents", "skills", "beta", "SKILL.md"), "beta", "the ward's beta")
	// the kit's view is nil until the engine fills it (the P0 of round 2)
	kit := &engineKit{}
	rows := skillRowsFor(home, kit, nil)
	if got := rows("in-thesis"); len(got) != 1 {
		t.Fatalf("before the engine fills the kit a ward session gets the user's rows only: %+v", got)
	}
	kit.activeWardView = func(sessionID string) *domain.WardView {
		if sessionID == "in-thesis" {
			return &domain.WardView{Name: "thesis", Dir: filepath.Join(vault.root, "thesis")}
		}
		return nil
	}
	if got := rows("plain"); len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("plain session = %+v", got)
	}
	got := rows("in-thesis")
	if len(got) != 2 || got[0].Name != "alpha" || got[0].Source != "user" || got[1].Name != "beta" || got[1].Source != "ward:thesis" {
		t.Fatalf("ward session = %+v", got)
	}
	// fresh: a skill added after the first call is in the next
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".zbot", "skills", "late", "SKILL.md"), "late", "arrived later")
	writeSkillMD(t, filepath.Join(vault.root, "thesis", ".zbot", "skills", "beta", "SKILL.md"), "beta", "the current ward beta")
	if got := rows("in-thesis"); len(got) != 3 || got[1].Description != "the current ward beta" {
		t.Fatalf("current ward skills should refresh and shadow legacy names: %+v", got)
	}
	// the index's semantic fields ride along (35): the rows are what search
	// ranks, so they must carry them (reviewer round 1, P1-1)
	if _, err := writeSkillIndex(context.Background(), home, vault); err != nil {
		t.Fatal(err)
	}
	idx, err := readSkillIndex(SkillIndexPath(home))
	if err != nil {
		t.Fatal(err)
	}
	for i := range idx {
		if idx[i].Name == "alpha" && idx[i].Source == "user" {
			idx[i].SemanticMeaning, idx[i].UseCases = "what alpha is for", []string{"for a"}
		}
	}
	if err := registry.WriteSkillIndex(SkillIndexPath(home), idx); err != nil {
		t.Fatal(err)
	}
	for _, e := range rows("in-thesis") {
		if e.Name == "alpha" && e.Source == "user" && (e.SemanticMeaning != "what alpha is for" || len(e.UseCases) != 1) {
			t.Fatalf("a run's rows do not carry the index's semantic fields: %+v", e)
		}
	}
	// a plain session's rows carry them too (round 2: every path)
	for _, e := range rows("plain") {
		if e.Name == "alpha" && (e.SemanticMeaning != "what alpha is for" || len(e.UseCases) != 1) {
			t.Fatalf("a plain session's rows do not carry the index's semantic fields: %+v", e)
		}
	}
	// a skill edited since starts empty: the hash is the key
	writeSkillMD(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "the user's alpha, edited")
	for _, e := range rows("plain") {
		if e.Name == "alpha" && (e.SemanticMeaning != "" || len(e.UseCases) != 0) {
			t.Fatalf("an edited skill kept the old semantic fields: %+v", e)
		}
	}
}

func TestSharedSkillRowsRespectWardAndToggle(t *testing.T) {
	home, shared, wardDir := t.TempDir(), t.TempDir(), t.TempDir()
	writeSkillMD(t, filepath.Join(home, "skills", "alpha", "SKILL.md"), "alpha", "managed")
	writeSkillMD(t, filepath.Join(shared, "alpha", "SKILL.md"), "alpha", "shared")
	writeSkillMD(t, filepath.Join(shared, "beta", "SKILL.md"), "beta", "shared")
	writeSkillMD(t, filepath.Join(shared, "gamma", "SKILL.md"), "gamma", "shared")
	writeSkillMD(t, filepath.Join(wardDir, ".agents", "skills", "beta", "SKILL.md"), "beta", "ward")
	kit := &engineKit{activeWardView: func(string) *domain.WardView { return &domain.WardView{Name: "test", Dir: wardDir} }}
	root := shared
	rows := skillRowsFor(home, kit, nil, func() string { return root })
	found := map[string]string{}
	for _, row := range rows("session") {
		found[row.Name] = row.Source
	}
	if len(found) != 3 || found["alpha"] != "user" || found["beta"] != "ward:test" || found["gamma"] != "shared" {
		t.Fatalf("rows: %+v", found)
	}
	root = ""
	if got := rows("session"); len(got) != 2 {
		t.Fatalf("disabled rows: %+v", got)
	}
}

func TestQuickChatSharedSkillTools(t *testing.T) {
	home, shared := t.TempDir(), t.TempDir()
	manifest := filepath.Join(shared, "external", "SKILL.md")
	writeSkillMD(t, manifest, "external", "external shared workflow")
	reg := registry.New()
	reg.LoadAll(registry.Dirs{Skills: filepath.Join(home, "skills"), SharedSkills: shared, SharedSkillsEnabled: true})
	tools := quickChatSkillTools(home, reg, nil, "default")
	if result := tools[0].Exec(t.Context(), "{}"); result.Err != nil || !strings.Contains(result.Output, manifest) {
		t.Fatalf("list: %+v", result)
	}
	if result := tools[1].Exec(t.Context(), `{"query":"external"}`); result.Err != nil || !strings.Contains(result.Output, manifest) {
		t.Fatalf("search: %+v", result)
	}
	reg.EnableSharedSkills(false)
	if result := tools[0].Exec(t.Context(), "{}"); strings.Contains(result.Output, manifest) {
		t.Fatalf("disabled: %+v", result)
	}
}
