package uiprefs

import (
	"os"
	"strings"
	"testing"
)

func TestSectionMigrationResumesWithoutOverwriting(t *testing.T) {
	home := t.TempDir()
	legacy := Preferences{WriteEpoch: 14, WriteSeq: 3, Layout: &Layout{LeftMode: str("rail")}, Appearance: &Appearance{Theme: str("teal")}}
	if err := Save(home, legacy); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(EpochPath(home), []byte("20\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppearance(home, Preferences{WriteEpoch: 21, WriteSeq: 1, Appearance: &Appearance{FontFamily: str("geist")}}); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSections(home)
	if err != nil || s.Layout.Layout == nil || *s.Layout.Layout.LeftMode != "rail" || *s.Appearance.Appearance.FontFamily != "geist" {
		t.Fatalf("migration lost a section: %+v (%v)", s, err)
	}
	epoch, err := ReserveSectionEpoch(home, s)
	if err != nil || epoch != 22 {
		t.Fatalf("reservation after migration: %d %v", epoch, err)
	}
	body, err := os.ReadFile(Path(home))
	if err != nil || !strings.Contains(string(body), "theme: teal") {
		t.Fatalf("migration touched the legacy file: %s %v", body, err)
	}
}

func TestSectionRecoveryReplaysInterruptedAggregate(t *testing.T) {
	home := t.TempDir()
	next := Preferences{WriteEpoch: 4, WriteSeq: 2, Layout: &Layout{LeftMode: str("hidden")}, Appearance: &Appearance{FontSize: str("large")}}
	journal := sectionPath(home, ".pending.yaml")
	if err := savePreferenceFile(journal, next); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppearance(home, next); err != nil {
		t.Fatal(err)
	}
	if err := SaveAppearance(home, Preferences{WriteEpoch: 5, WriteSeq: 1, Appearance: &Appearance{FontSize: str("small")}}); err != nil {
		t.Fatal(err)
	}
	sections, err := LoadSections(home)
	if err != nil || sections.Layout.WriteEpoch != 4 || *sections.Layout.Layout.LeftMode != "hidden" || *sections.Appearance.Appearance.FontSize != "small" {
		t.Fatalf("incomplete recover: %+v (%v)", sections, err)
	}
	if _, err := os.Stat(journal); !os.IsNotExist(err) {
		t.Fatalf("journal was not cleared: %v", err)
	}
}
