package uiprefs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Sections contains the two stored preference documents and their independent write stamps.
type Sections struct {
	Appearance Preferences
	Layout     Preferences
}

func sectionPath(home, file string) string { return filepath.Join(home, "ui", file) }

func readPreferenceFile(path string) (Preferences, bool, error) {
	var p Preferences
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, false, nil
	}
	if err == nil {
		err = yaml.Unmarshal(data, &p)
	}
	if err != nil {
		return Preferences{}, true, &ErrUnparseable{Path: path, Err: err}
	}
	return p, true, nil
}

func savePreferenceFile(path string, p Preferences) error {
	body, err := yaml.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode UI preferences: %w", err)
	}
	return writeFileAtomic(path, body, 0o600)
}

func appearanceOnly(p Preferences) Preferences { p.Layout = nil; return p }
func layoutOnly(p Preferences) Preferences     { p.Appearance = nil; return p }

// LoadSections completes an interrupted aggregate update and imports any missing legacy sections.
// Callers serialize this with epoch reservations and writes.
func LoadSections(home string) (Sections, error) {
	if err := recoverSections(home); err != nil {
		return Sections{}, err
	}
	a, hasA, errA := readPreferenceFile(sectionPath(home, "appearance.yaml"))
	l, hasL, errL := readPreferenceFile(sectionPath(home, "layout.yaml"))
	if !hasA || !hasL {
		legacy, err := Load(home)
		if err != nil {
			return Sections{Appearance: a, Layout: l}, errors.Join(err, errA, errL)
		}
		if !hasA && (legacy.Appearance != nil || legacy.WriteEpoch != 0) {
			a = appearanceOnly(legacy)
			if err := SaveAppearance(home, a); err != nil {
				return Sections{}, err
			}
		}
		if !hasL && (legacy.Layout != nil || legacy.WriteEpoch != 0) {
			l = layoutOnly(legacy)
			if err := SaveLayout(home, l); err != nil {
				return Sections{}, err
			}
		}
	}
	return Sections{Appearance: a, Layout: l}, errors.Join(errA, errL)
}

// ReserveSectionEpoch issues a shared reservation strictly above legacy and current writes.
func ReserveSectionEpoch(home string, s Sections) (int64, error) {
	path := sectionPath(home, "ui.epoch")
	reserved, err := readCounterAt(path)
	if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) && err == nil {
		reserved, err = readCounter(home)
	}
	if err != nil {
		return 0, err
	}
	next := max(reserved, s.Appearance.WriteEpoch, s.Layout.WriteEpoch) + 1
	return next, writeFileAtomic(path, []byte(strconv.FormatInt(next, 10)+"\n"), 0o600)
}

// SaveAppearance replaces only the appearance document.
func SaveAppearance(home string, p Preferences) error {
	return savePreferenceFile(sectionPath(home, "appearance.yaml"), appearanceOnly(p))
}

// SaveLayout replaces only the layout document.
func SaveLayout(home string, p Preferences) error {
	return savePreferenceFile(sectionPath(home, "layout.yaml"), layoutOnly(p))
}

// SaveAggregate records a complete legacy update before replacing either section.
// A restart replays the same values before serving another read or write.
func SaveAggregate(home string, p Preferences) error {
	if err := savePreferenceFile(sectionPath(home, ".pending.yaml"), p); err != nil {
		return err
	}
	return recoverSections(home)
}

func recoverSections(home string) error {
	path := sectionPath(home, ".pending.yaml")
	body, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read pending UI preferences: %w", err)
	}
	var p Preferences
	if err := yaml.Unmarshal(body, &p); err != nil {
		return fmt.Errorf("decode pending UI preferences: %w", err)
	}
	if err := replaySection(home, "appearance.yaml", p, SaveAppearance); err != nil {
		return err
	}
	if err := replaySection(home, "layout.yaml", p, SaveLayout); err != nil {
		return err
	}
	return os.Remove(path)
}

func replaySection(home, file string, p Preferences, save func(string, Preferences) error) error {
	current, exists, err := readPreferenceFile(sectionPath(home, file))
	if err == nil && exists && current.IsStale(Write{Epoch: p.WriteEpoch, Seq: p.WriteSeq}) {
		return nil
	}
	return save(home, p)
}
