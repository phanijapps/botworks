package boot

// The distillation admin (A4): what the health and re-queue routes may do,
// composed here over the three things that know — the worker (its last
// pass, its wake-up), alaya's markers (the tally, the reasons, the
// clear) and the conversation store (whether a transcript still exists).

import (
	"context"
	"sort"
	"strings"

	"zbot/daemon/server"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/shard/memory/alaya"
	"zbot/shard/memory/distiller"
	"zbot/zh/domain"
)

// alayaMarkers is the alaya surface the admin needs (a subset of *alaya.System).
type alayaMarkers interface {
	DistillationMarkers(ctx context.Context) (map[string]domain.DistillationMarker, error)
	RequeueDistillation(ctx context.Context, sessionID string) error
	EmitOperator(ctx context.Context, tool string, affected []string)
}

type distillAdmin struct {
	alaya  alayaMarkers
	worker *distiller.Distiller
	db     *zbotstore.Store
}

func (a distillAdmin) DistillationStatus(ctx context.Context) (server.DistillationHealth, error) {
	markers, err := a.alaya.DistillationMarkers(ctx)
	if err != nil {
		return server.DistillationHealth{}, err
	}
	h := server.DistillationHealth{}
	for id, m := range markers {
		if strings.HasPrefix(id, alaya.DreamMarkerPrefix) {
			continue // the dream's daily-cap bookkeeping, not a retrying session
		}
		switch {
		case m.DeadLetter:
			h.Dead++
			h.DeadSessions = append(h.DeadSessions, server.DeadDistillation{SessionID: id, Attempts: m.Attempts, At: m.At,
				Reason: m.Reason, ErrorCode: m.ErrorCode, SessionGone: a.sessionGone(ctx, id)})
		case m.Attempts == 0:
			h.OK++
		default:
			h.Retry++
		}
	}
	sort.Slice(h.DeadSessions, func(i, j int) bool { return h.DeadSessions[i].At.After(h.DeadSessions[j].At) }) // newest first
	if sum, ok := a.worker.LastPass(); ok {
		h.LastPass = &server.DistillationPassSummary{At: sum.At, Distilled: sum.Distilled, Failed: sum.Failed, Dead: sum.Dead}
	}
	return h, nil
}

func (a distillAdmin) RetryDistillation(ctx context.Context, sessions []string, all, dismissGone bool) (server.DistillationRetryResult, error) {
	markers, err := a.alaya.DistillationMarkers(ctx)
	if err != nil {
		return server.DistillationRetryResult{}, err
	}
	if dismissGone {
		return a.dismissGone(ctx, markers)
	}
	targets := sessions
	if all {
		targets = targets[:0]
		for id, m := range markers {
			if m.DeadLetter {
				targets = append(targets, id)
			}
		}
		sort.Strings(targets) // a stable order for the event and the response
	}
	res := server.DistillationRetryResult{}
	var requeued []string
	for _, id := range targets {
		m, known := markers[id]
		switch {
		case !known:
			res.Refused = append(res.Refused, server.RetryRefusal{SessionID: id, Code: "unknown_session"})
			continue
		case !m.DeadLetter && m.Attempts == 0: // a success is terminal
			res.Refused = append(res.Refused, server.RetryRefusal{SessionID: id, Code: "already_distilled"})
			continue
		case a.sessionGone(ctx, id): // nothing left to distil
			res.Refused = append(res.Refused, server.RetryRefusal{SessionID: id, Code: "session_gone"})
			continue
		}
		if err := a.alaya.RequeueDistillation(ctx, id); err != nil {
			return res, err
		}
		requeued = append(requeued, id)
	}
	res.Requeued = len(requeued)
	if res.Requeued > 0 {
		a.alaya.EmitOperator(ctx, "distillation_retry", requeued) // one event, ids only (rule 4)
		res.Kicked = a.worker.Kick()
	}
	return res, nil
}

// dismissGone clears the markers of every dead-lettered session whose session
// no longer exists: nothing to retry, and they would sit on the health surface
// forever. A cleared marker can never re-distil a session that does not exist —
// the source lists only sessions it holds — so the re-queue's clear IS the
// dismissal. One event names them (rule 4); the worker is not woken.
func (a distillAdmin) dismissGone(ctx context.Context, markers map[string]domain.DistillationMarker) (server.DistillationRetryResult, error) {
	res := server.DistillationRetryResult{}
	var gone []string
	for id, m := range markers {
		if m.DeadLetter && a.sessionGone(ctx, id) {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		if err := a.alaya.RequeueDistillation(ctx, id); err != nil {
			return res, err
		}
	}
	if len(gone) > 0 {
		a.alaya.EmitOperator(ctx, "distillation_dismiss_gone", gone)
	}
	res.Dismissed = len(gone)
	return res, nil
}

// sessionGone reports a session whose row no longer exists (a cleared
// conversation): its transcript cannot be re-queued. An unreadable store
// never claims "gone".
func (a distillAdmin) sessionGone(ctx context.Context, id string) bool {
	updated, err := a.db.SessionUpdated(id)
	return err == nil && updated == ""
}
