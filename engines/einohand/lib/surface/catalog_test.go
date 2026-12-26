package surface

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogScopesPinsAndRetires(t *testing.T) {
	dir := t.TempDir()
	catalog := OpenCatalog(dir)
	oldID, newID := "first-registration", "replacement-registration"
	layout := Layout{Title: "Recap", Description: "A match recap.", AgentIDs: &[]string{oldID},
		Blocks: []LayoutBlock{{Component: "Summary", Title: "Score", Input: "score"}}}
	if _, err := catalog.Mutate("save", "league-recap", 0, &layout); err != nil {
		t.Fatal(err)
	}
	if len(catalog.ForAgent(oldID)) != 4 {
		t.Fatal("draft is visible to agent")
	}
	entry, err := catalog.Mutate("publish", "league-recap", 1, &layout)
	if err != nil {
		t.Fatal(err)
	}
	visible := catalog.ForAgent(oldID)
	if len(visible) != 5 || len(catalog.ForAgent(newID)) != 4 {
		t.Fatal("layout crossed registration boundary")
	}
	if _, err = catalog.Mutate("publish", "league-recap", 1, &layout); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	var pinned Revision
	for _, layout := range visible {
		if layout.ID == "league-recap" {
			pinned = layout
		}
	}
	reopened := OpenCatalog(dir)
	if len(reopened.ForAgent(oldID)) != 5 {
		t.Fatal("published layout did not survive reopen")
	}
	if _, err = reopened.Mutate("retire", "league-recap", entry.Generation, nil); err != nil {
		t.Fatal(err)
	}
	if len(reopened.ForAgent(oldID)) != 4 {
		t.Fatal("retired layout remains offered")
	}
	snapshot, err := pinned.Layout.Expand("pinned", map[string]json.RawMessage{"score": json.RawMessage(`"2–1"`)})
	if err != nil || snapshot.Message.Create.Components[1].Text != "2–1" {
		t.Fatalf("pinned expansion: %+v %v", snapshot, err)
	}
}

func TestDraftRejectsActiveContentAndBadBindings(t *testing.T) {
	for _, raw := range []string{
		`{"blocks":[{"component":"Summary","title":"Draft","text":"Hi","onclick":"execute"}]}`,
		`{"blocks":[{"component":"Summary","title":"Draft","text":"Hi"}]}{}`,
	} {
		var draft Draft
		if Decode(raw, &draft) == nil {
			t.Fatalf("accepted invalid draft %s", raw)
		}
	}
	layout := Layout{Title: "Bad", Description: "Bad", Blocks: []LayoutBlock{{Component: "Summary", Title: "Draft", Input: "text"}}}
	if _, err := layout.Expand("preview", map[string]json.RawMessage{"missing": json.RawMessage(`"hi"`)}); err == nil {
		t.Fatal("accepted missing binding")
	}
	if _, err := Compile("preview", []Block{{Component: "Table", Title: "Data", Columns: []string{"a", "b"}, Rows: [][]string{{"a"}}}}); err == nil {
		t.Fatal("accepted malformed table")
	}
}

func TestCatalogRetainsPublishedRevisionOnFailedWrite(t *testing.T) {
	dir := t.TempDir()
	catalog := OpenCatalog(dir)
	layout := Layout{Title: "Original", Description: "An example.", Blocks: []LayoutBlock{
		{Component: "Summary", Title: "Result", Input: "text"},
	}}
	entry, err := catalog.Mutate("publish", "fixture", 0, &layout)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "catalog.json")
	backup := path + ".backup"
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	layout.Title = "Changed"
	if _, err = catalog.Mutate("publish", "fixture", entry.Generation, &layout); err == nil {
		t.Fatal("publish succeeded over a directory")
	}
	revisions := catalog.ForAgent("")
	for _, revision := range revisions {
		if revision.ID == "fixture" && (revision.Number != 1 || revision.Layout.Title != "Original") {
			t.Fatalf("failed write replaced live revision: %+v", revision)
		}
	}
	if len(revisions) != 5 {
		t.Fatal("lost the published revision")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	if len(OpenCatalog(dir).ForAgent("")) != 5 {
		t.Fatal("lost the persisted revision")
	}
	if err := os.WriteFile(path, []byte("{invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	corrupt := OpenCatalog(dir)
	if _, err := corrupt.List(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invalid catalog error: %v", err)
	}
	if len(corrupt.ForAgent("")) != 4 {
		t.Fatal("built-in layouts disappeared")
	}
	if _, err := corrupt.Mutate("publish", "fixture", 0, &layout); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("invalid catalog was overwritten: %v", err)
	}
}

func TestVisualCatalogAndTypedInputs(t *testing.T) {
	layout := Layout{Title: "Visual fixtures", Description: "Compare verified numbers.", Blocks: []LayoutBlock{
		{Component: "Chart", Title: "Runs", Input: "runs"},
		{Component: "Image", Title: "Evidence", Input: "evidence"},
		{Component: "Sticker", Title: "Draft attachment", Input: "reaction"},
	}}
	if err := layout.Validate(); err != nil {
		t.Fatal(err)
	}
	values := map[string]json.RawMessage{
		"runs":     json.RawMessage(`{"kind":"line","unit":"runs","labels":["A","B"],"series":[{"name":"Rohit","values":[42,65]}]}`),
		"evidence": json.RawMessage(`{"file":"match.png","alt":"Match scorecard","pins":[{"x":0.3,"y":0.5,"label":"Totals"}]}`),
		"reaction": json.RawMessage(`"celebrate"`),
	}
	snapshot, err := layout.Expand("fixture", values)
	if err != nil || snapshot.Message.Create.Catalog != VisualCatalogID {
		t.Fatalf("valid visual layout failed: %v", err)
	}
	values["runs"] = json.RawMessage(`{"kind":"line","unit":"runs","labels":["A","B"],"series":[{"name":"Rohit","values":[42]}]}`)
	if _, err = layout.Expand("fixture", values); err == nil {
		t.Fatal("accepted a chart with missing values")
	}
	values["runs"] = json.RawMessage(`{"kind":"bar","unit":"runs","labels":["A"],"series":[{"name":"Rohit","values":[42]}]}`)
	values["evidence"] = json.RawMessage(`{"file":"../match.png","alt":"Match scorecard"}`)
	if _, err = layout.Expand("fixture", values); err == nil {
		t.Fatal("accepted a path that escapes the attachment directory")
	}
}
