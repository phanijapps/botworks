package alaya

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestDreamWindowParsingAndContainment(t *testing.T) {
	if _, err := ParseDreamWindow("22:00", "06:00"); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][2]string{{"7:00", "09:00"}, {"24:00", "06:00"}, {"22:00", "06:60"}, {"ab:cd", "06:00"}, {"09:00", "09:00"}, {"22:00", ""}} {
		if _, err := ParseDreamWindow(bad[0], bad[1]); err == nil {
			t.Fatalf("%v must be refused", bad)
		}
	}
	overnight, _ := ParseDreamWindow("22:00", "06:00")
	day, _ := ParseDreamWindow("09:00", "17:00")
	at := func(h, m int) time.Time { return time.Date(2026, 1, 1, h, m, 0, 0, time.Local) }
	for _, c := range []struct {
		w    DreamWindow
		t    time.Time
		want bool
	}{
		{overnight, at(23, 30), true}, {overnight, at(2, 0), true}, {overnight, at(22, 0), true}, {overnight, at(6, 0), false}, {overnight, at(12, 0), false},
		{day, at(9, 0), true}, {day, at(12, 0), true}, {day, at(17, 0), false}, {day, at(8, 59), false},
	} {
		if got := c.w.Contains(c.t); got != c.want {
			t.Fatalf("%s contains %s: got %v, want %v", c.w, c.t.Format("15:04"), got, c.want)
		}
	}
}

// The schedule's gate, in its order: off, outside the window, a run in
// progress, not idle yet — then admitted. A store with no message is idle.
func TestDreamScheduleAdmitsOnlyWhenOffWindowAndIdleAgree(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	night, _ := ParseDreamWindow("22:00", "06:00")
	idle := Activity{IdleFor: 20 * time.Minute}
	busy := Activity{Running: 1, IdleFor: time.Hour}
	fresh := Activity{NoMessages: true}
	cases := []struct {
		name   string
		sched  DreamSchedule
		act    Activity
		want   bool
		reason string
	}{
		{"off", DreamSchedule{Enabled: false}, idle, false, "dreams are off"},
		{"default, idle, nothing running", DefaultDreamSchedule(), idle, true, ""},
		{"default, a message 4 minutes ago", DefaultDreamSchedule(), Activity{IdleFor: 4 * time.Minute}, false, "not idle yet: 4m since the last message, 15m wanted"},
		{"default, a run in progress", DefaultDreamSchedule(), busy, false, "a run is in progress (1)"},
		{"default, a fresh store", DefaultDreamSchedule(), fresh, true, ""},
		{"idle 0, a message a second ago", DreamSchedule{Enabled: true}, Activity{IdleFor: time.Second}, true, ""},
		{"a window that is closed now", DreamSchedule{Enabled: true, Window: &night}, idle, false, "outside the window 22:00–06:00"},
	}
	for _, c := range cases {
		ok, why := c.sched.Admit(now, c.act)
		if ok != c.want || (why != c.reason) {
			t.Fatalf("%s: ok=%v why=%q, want ok=%v why=%q", c.name, ok, why, c.want, c.reason)
		}
	}
	open, _ := ParseDreamWindow("06:00", "23:00")
	if ok, why := (DreamSchedule{Enabled: true, Window: &open}).Admit(now, idle); !ok || why != "" {
		t.Fatalf("a window that is open now admits: %v %q", ok, why)
	}
}

// The worker's pass: held while a run is in progress or the person is at work,
// and the reason is logged once, not every tick; released when they are idle;
// off means never. "Dream now" is the route's and ignores all of it.
func TestDreamWorkerWaitsForIdleAndTheWindow(t *testing.T) {
	s := newTestSystem(t)
	ctx := context.Background()
	if _, err := s.ApplyDistillation(ctx, "w1", DistillationExtraction{Entities: []DistillationEntity{{Name: "Codename", Type: "project"}},
		Observations: []domain.Observation{{Kind: domain.MemoryKindFact, Content: "The codename project ships in March", Entities: []string{"Codename"}}}}, wardHost("w1", "market-watcher")); err != nil {
		t.Fatal(err)
	}
	var lines []string
	logf := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	var sched = DefaultDreamSchedule()
	var act = Activity{IdleFor: time.Hour}
	w := NewDreamWorker(s, DreamPolicy{Trigger: DefaultDreamTrigger, DailyCap: 3}, logf)
	w.SetSchedule(func(context.Context) (DreamSchedule, error) { return sched, nil }, func(context.Context) (Activity, error) { return act, nil })

	markers, _ := s.DistillationMarkers(ctx)
	if _, dreamed := markers["dream:ward:market-watcher"]; dreamed {
		t.Fatal("fixture: not dreamed yet")
	}
	// A run in progress holds the dream; two held passes, ONE line.
	act = Activity{Running: 1}
	w.Pass(ctx)
	w.Pass(ctx)
	if n := strings.Count(strings.Join(lines, "\n"), "held: a run is in progress (1)"); n != 1 {
		t.Fatalf("the hold is logged once, not per tick: %d in %q", n, lines)
	}
	// No run, but the person wrote a message a minute ago: held, with the reason changed.
	act = Activity{IdleFor: time.Minute}
	w.Pass(ctx)
	if !strings.Contains(strings.Join(lines, "\n"), "held: not idle yet: 1m since the last message, 15m wanted") {
		t.Fatalf("not idle: %q", lines)
	}
	markers, _ = s.DistillationMarkers(ctx)
	if _, dreamed := markers["dream:ward:market-watcher"]; dreamed {
		t.Fatal("a held pass dreams nothing")
	}
	// Idle for an hour: the realm is due, and it dreams.
	act = Activity{IdleFor: time.Hour}
	w.Pass(ctx)
	if !strings.Contains(strings.Join(lines, "\n"), "dream: ward:market-watcher: dreamed") {
		t.Fatalf("released when idle: %q", lines)
	}
	// Off: the other due realm (a record in a quiet ward) is never dreamed.
	quiet := domain.RealmForWard("quiet")
	if _, err := s.Remember(ctx, []domain.Observation{{Kind: domain.MemoryKindFact, Content: "quiet notes"}}, domain.AlayaHostContext{Source: domain.SourceDistiller, SessionID: "q", AgentID: "d", Realm: quiet}); err != nil {
		t.Fatal(err)
	}
	sched = DreamSchedule{Enabled: false, IdleFor: 15 * time.Minute}
	lines = nil
	w.Pass(ctx)
	markers, _ = s.DistillationMarkers(ctx)
	if _, dreamed := markers["dream:ward:quiet"]; dreamed || !strings.Contains(strings.Join(lines, "\n"), "held: dreams are off") {
		t.Fatalf("off means never: %q %v", lines, dreamed)
	}
	// A settings read that fails logs it and keeps the default schedule (the dream goes on).
	lines = nil
	w.SetSchedule(func(context.Context) (DreamSchedule, error) { return DreamSchedule{}, errors.New("unreadable") }, func(context.Context) (Activity, error) { return Activity{IdleFor: time.Hour}, nil })
	w.Pass(ctx)
	if !strings.Contains(strings.Join(lines, "\n"), "settings: unreadable") {
		t.Fatalf("a failed read is said: %q", lines)
	}
}

// The file the worker reads: absent is the default; present is parsed — with
// an overnight window; a malformed file is an error that leaves the default.
func TestFileDreamSettings(t *testing.T) {
	dir := t.TempDir()
	r := &FileDreamSettings{Dir: dir}
	sched, err := r.Read(context.Background())
	if err != nil || sched != DefaultDreamSchedule() || sched.Window != nil {
		t.Fatalf("absent: the default: %+v %v", sched, err)
	}
	if err := os.WriteFile(filepath.Join(dir, DreamSettingsFile), []byte(`{"enabled": false, "idle_minutes": 30, "window": {"start": "22:00", "end": "06:00"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sched, err = r.Read(context.Background())
	if err != nil || sched.Enabled || sched.IdleFor != 30*time.Minute || sched.Window == nil || sched.Window.String() != "22:00–06:00" {
		t.Fatalf("parsed: %+v %v", sched, err)
	}
	if err := os.WriteFile(filepath.Join(dir, DreamSettingsFile), []byte(`{"window": {"start": "9", "end": "6"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Read(context.Background()); err == nil || !strings.Contains(err.Error(), "HH:MM") {
		t.Fatalf("a malformed window is an error: %v", err)
	}
	// The wire shape the route writes decodes as the same schedule.
	var doc DreamSettingsDoc
	if err := json.Unmarshal([]byte(`{"enabled": true, "idle_minutes": 0, "window": null}`), &doc); err != nil || doc.Window != nil || doc.Enabled == nil || *doc.IdleMinutes != 0 {
		t.Fatalf("the route's shape: %+v %v", doc, err)
	}
}
