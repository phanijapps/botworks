package alaya

import (
	"context"
	"sort"
	"strings"
	"time"

	"zbot/zh/domain"
)

// The dream worker (knowledge-graph F): the serial background loop that
// dreams each realm when it is due. Like the distiller it is a WORKER the
// composition root runs — no slot, no plate lifecycle; its Off is ctx
// cancellation. It owns nothing the service does not: planning, the
// trigger and the commit live in the service; this only keeps time.
//
// The cadence: every Interval (default 5 min) every known realm is asked
// whether it is due. A due realm is dreamed, serially, one at a time.

// DreamWorker keeps time for the realms' dreams.
type DreamWorker struct {
	// reader is the model the reconcile phase reads windows with (nil: skipped).
	reader   DreamReader
	sys      *System
	policy   DreamPolicy
	interval time.Duration
	log      func(format string, args ...any)

	// WHEN a dream may start (the operator's schedule, read each pass) and
	// what the daemon is doing right now. Nil: the default schedule, no
	// activity — dreams whenever a realm is due, as before the schedule.
	schedule func(context.Context) (DreamSchedule, error)
	activity func(context.Context) (Activity, error)
	lastWhy  string // the last reason a pass was held: logged only when it changes
}

// SetSchedule binds the operator's schedule and the daemon's activity probe
// (daemon/boot: FileDreamSettings over the config dir; the store's running
// executions and last message). Read on every pass, applied without a restart.
func (w *DreamWorker) SetSchedule(schedule func(context.Context) (DreamSchedule, error), activity func(context.Context) (Activity, error)) {
	w.schedule, w.activity = schedule, activity
}

// NewDreamWorker builds the worker; Run starts it.
func NewDreamWorker(sys *System, policy DreamPolicy, log func(string, ...any)) *DreamWorker {
	if log == nil {
		log = func(string, ...any) {}
	}
	if policy.DailyCap <= 0 {
		policy.DailyCap = DefaultDreamPolicy.DailyCap
	}
	if policy.Trigger.MinSessions <= 0 && policy.Trigger.MinRecords <= 0 {
		policy.Trigger = DefaultDreamTrigger
	}
	return &DreamWorker{sys: sys, policy: policy, interval: 5 * time.Minute, log: log}
}

// Realms lists every realm the worker asks: every realm with an active
// RECORD — what a dream reads — plus every realm in the graph's entity stats.
// It used to derive the list from entity stats alone, and before the realm
// migration every entity was `legacy`: two live realms with records and no
// entity of their own (ward:deep-researcher, ward:project-notes) were due for
// a first dream forever and never asked.
func (w *DreamWorker) Realms(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	add := func(realm string) {
		if realm != "" && realm != "(none)" && !seen[realm] {
			seen[realm] = true
			out = append(out, realm)
		}
	}
	recordRealms, err := w.sys.storeSnapshot().RecordRealms(ctx)
	if err != nil {
		return nil, err
	}
	for _, realm := range recordRealms {
		add(string(realm))
	}
	g, err := w.sys.GraphView(ctx, 0, false, []string{domain.ScopeOperator})
	if err != nil {
		return nil, err
	}
	for realm := range g.Stats.ByRealm {
		add(realm)
	}
	sort.Strings(out)
	return out, nil
}

// Pass asks every realm whether it is due and dreams the ones that are.
func (w *DreamWorker) Pass(ctx context.Context) {
	realms, err := w.Realms(ctx)
	if err != nil {
		w.log("dream: realms: %v", err)
		return
	}
	if why := w.admit(ctx); why != "" {
		return
	}
	now := time.Now().UTC()
	dreamed := 0
	for _, r := range realms {
		pol := w.policy
		pol.Options.Reader = w.reader
		_, why, err := w.sys.DreamRealm(ctx, domain.MemoryRealm(r), pol, now)
		if err != nil {
			w.log("dream: %s: %v", r, err)
			continue
		}
		if strings.HasPrefix(why, "dreamed") { // DreamRealm reports what it did; any other reason is why it did not
			w.log("dream: %s: %s", r, why)
			dreamed++
		}
	}
	if dreamed > 0 {
		w.log("dream: pass complete: %d realm(s) dreamed", dreamed)
	}
}

// Run loops until ctx is cancelled, a pass every interval.
func (w *DreamWorker) Run(ctx context.Context) {
	t := time.NewTicker(w.interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Pass(ctx)
		}
	}
}

// admit is the schedule's gate for this pass: the reason it is held, or "".
// A settings or activity probe that fails is logged and the default applies —
// a dream that starts a little early is the lesser evil to one that never does.
func (w *DreamWorker) admit(ctx context.Context) string {
	sched, act := DefaultDreamSchedule(), Activity{NoMessages: true} // no probe bound: nothing is in flight, as before the schedule
	if w.schedule != nil {
		s, err := w.schedule(ctx)
		if err != nil {
			w.log("dream: settings: %v (the default schedule applies)", err)
		}
		if s.Enabled || err == nil {
			sched = s
		}
	}
	if w.activity != nil {
		a, err := w.activity(ctx)
		if err != nil {
			w.log("dream: activity: %v (read as idle)", err)
		} else {
			act = a
		}
		if act.Running < 0 {
			act.Running = 0
		}
	}
	_, why := sched.Admit(time.Now(), act)
	if why != w.lastWhy && why != "" {
		w.log("dream: held: %s", why)
	}
	w.lastWhy = why
	return why
}

// SetReader binds the model the reconcile phase reads a window with — the
// distiller's model, chosen by the composition root. Nil, the contradiction
// pass is skipped; the stale and duplicate passes need no model.
func (w *DreamWorker) SetReader(r DreamReader) {
	w.reader = r
}
