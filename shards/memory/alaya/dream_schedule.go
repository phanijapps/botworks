package alaya

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// DreamSchedule is WHEN the worker may start a dream — the operator's
// settings, read on every pass. Before this (2026-12-22) the worker dreamed
// a realm the moment it was due, in the middle of a session: the proposal's
// "idle ≥ 15 min" was never built, and "the operator can switch dreams off"
// had no switch. Three settings:
//
//   - Enabled: false, and the worker never starts a dream. "Dream now" still
//     does — an explicit request is the operator's, like the daily cap.
//   - IdleFor: a realm is due only after this long with no run in progress
//     and no new message. Dreams stay out of the way of work in flight.
//   - Window: the local-clock hours the worker may start one (an overnight
//     window is allowed). nil, any time.
type DreamSchedule struct {
	Enabled bool
	IdleFor time.Duration
	Window  *DreamWindow
}

// DefaultDreamSchedule is what a missing or unreadable settings file means.
func DefaultDreamSchedule() DreamSchedule {
	return DreamSchedule{Enabled: true, IdleFor: 15 * time.Minute}
}

// ClockTime is a local-clock HH:MM, minutes since midnight.
type ClockTime int

// DreamWindow is the local-clock hours a dream may start in. Start after End
// is an overnight window (22:00–06:00).
type DreamWindow struct {
	Start, End ClockTime
}

// ParseClockTime reads HH:MM.
func ParseClockTime(s string) (ClockTime, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, fmt.Errorf("time %q is not HH:MM", s)
	}
	hh, err := strconv.Atoi(h)
	if err != nil || len(h) != 2 || hh < 0 || hh > 23 {
		return 0, fmt.Errorf("time %q is not HH:MM", s)
	}
	mm, err := strconv.Atoi(m)
	if err != nil || len(m) != 2 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("time %q is not HH:MM", s)
	}
	return ClockTime(hh*60 + mm), nil
}

func (c ClockTime) String() string {
	return fmt.Sprintf("%02d:%02d", c/60, c%60)
}

// ParseDreamWindow reads the wire shape; start == end is a window of zero
// minutes, which would never let a dream start — refused.
func ParseDreamWindow(start, end string) (DreamWindow, error) {
	s, err := ParseClockTime(start)
	if err != nil {
		return DreamWindow{}, err
	}
	e, err := ParseClockTime(end)
	if err != nil {
		return DreamWindow{}, err
	}
	if s == e {
		return DreamWindow{}, errors.New("the window's start and end are the same: it would never open")
	}
	return DreamWindow{Start: s, End: e}, nil
}

// Contains reports whether a local time is inside the window.
func (w DreamWindow) Contains(t time.Time) bool {
	m := ClockTime(t.Hour()*60 + t.Minute())
	if w.Start < w.End {
		return m >= w.Start && m < w.End
	}
	return m >= w.Start || m < w.End // overnight
}

func (w DreamWindow) String() string { return w.Start.String() + "–" + w.End.String() }

// Activity is the daemon's use right now: the runs in progress, and how long
// since the last message was written (IdleFor is the zero duration when a
// message exists and none is older; a store with no message counts as idle —
// nothing is in flight).
type Activity struct {
	Running int
	IdleFor time.Duration
	// NoMessages: the store holds no message at all (a fresh home): idle.
	NoMessages bool
}

// Admit is the schedule's verdict for starting a dream now: the reason when
// not. The worker logs a reason only when it changes, so a quiet "not idle
// yet" every five minutes is one line, not one per tick.
func (sched DreamSchedule) Admit(now time.Time, act Activity) (ok bool, why string) {
	switch {
	case !sched.Enabled:
		return false, "dreams are off"
	case sched.Window != nil && !sched.Window.Contains(now):
		return false, "outside the window " + sched.Window.String()
	case act.Running > 0:
		return false, fmt.Sprintf("a run is in progress (%d)", act.Running)
	case !act.NoMessages && act.IdleFor < sched.IdleFor:
		return false, fmt.Sprintf("not idle yet: %s since the last message, %s wanted", roundMinutes(act.IdleFor), roundMinutes(sched.IdleFor))
	}
	return true, ""
}

func roundMinutes(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	return fmt.Sprintf("%dm", int(d.Minutes()))
}

// DreamSettingsFile is the daemon-owned file the worker reads and the
// settings route writes: ~/.zbot/config/dream.json.
const DreamSettingsFile = "dream.json"

// DreamWindowDoc is a window on the wire and in the file: two HH:MM strings.
type DreamWindowDoc struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// DreamSettingsDoc is the file's (and the route's) JSON shape.
type DreamSettingsDoc struct {
	Enabled     *bool           `json:"enabled,omitempty"`
	IdleMinutes *int            `json:"idle_minutes,omitempty"`
	Window      *DreamWindowDoc `json:"window"`
}

// FileDreamSettings reads the daemon-managed dream.json each pass. A missing
// file is the default schedule; an unreadable one too, with the error so the
// worker can say so. The daemon never writes it except through the route.
type FileDreamSettings struct {
	Dir string // the config dir
}

func (f *FileDreamSettings) Read(ctx context.Context) (DreamSchedule, error) {
	sched := DefaultDreamSchedule()
	raw, err := os.ReadFile(filepath.Join(f.Dir, DreamSettingsFile))
	if errors.Is(err, os.ErrNotExist) {
		return sched, nil
	}
	if err != nil {
		return sched, err
	}
	var doc DreamSettingsDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return sched, fmt.Errorf("%s: %w", DreamSettingsFile, err)
	}
	if doc.Enabled != nil {
		sched.Enabled = *doc.Enabled
	}
	if doc.IdleMinutes != nil {
		sched.IdleFor = time.Duration(*doc.IdleMinutes) * time.Minute
	}
	if doc.Window != nil {
		w, err := ParseDreamWindow(doc.Window.Start, doc.Window.End)
		if err != nil {
			return sched, fmt.Errorf("%s: window: %w", DreamSettingsFile, err)
		}
		sched.Window = &w
	}
	return sched, nil
}
