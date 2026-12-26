package boot

// The Dream now route's seam (knowledge-graph F): the worker dreams one
// realm on request, whatever the trigger says (the daily cap is the
// AUTOMATIC cadence's bound; an explicit request is the operator's).

import (
	"context"
	"errors"
	"log"
	"time"

	"zbot/daemon/server"
	"zbot/engine/einohand/lib/store"
	"zbot/shard/memory/alaya"
	"zbot/shard/memory/distiller"
	"zbot/zh/domain"
)

type dreamSeam struct {
	sys *alaya.System
}

// startDreamWorker runs the background dream worker for every realm (knowledge-
// graph F) — WHEN it may start a dream is the operator's schedule
// (dream.json, read each pass) and the daemon's activity: a run in progress or
// a message a minute ago holds the dream. "Dream now" ignores both: an explicit
// request is the operator's, like the daily cap.
func startDreamWorker(ctx context.Context, sys *alaya.System, db *store.Store, configDir, name string, reader alaya.DreamReader) {
	worker := alaya.NewDreamWorker(sys, alaya.DefaultDreamPolicy, func(format string, args ...any) { log.Printf("%s: "+format, append([]any{name}, args...)...) })
	worker.SetReader(reader)
	worker.SetSchedule(
		func(ctx context.Context) (alaya.DreamSchedule, error) {
			return (&alaya.FileDreamSettings{Dir: configDir}).Read(ctx)
		},
		func(ctx context.Context) (alaya.Activity, error) {
			a, err := db.Activity(ctx)
			out := alaya.Activity{Running: a.Running, NoMessages: a.NoMessages}
			if !a.NoMessages {
				out.IdleFor = time.Since(a.LastMessageAt)
			}
			return out, err
		})
	go worker.Run(ctx)
}

func (d dreamSeam) EmitOperator(ctx context.Context, tool string) {
	d.sys.EmitOperator(ctx, tool, []string{"schedule"})
}

func (d dreamSeam) DreamNow(ctx context.Context, realm string) (server.DreamResult, error) {
	out, err := d.sys.Dream(ctx, domain.MemoryRealm(realm), alaya.DefaultDreamPolicy.Options)
	return server.DreamResult{Realm: realm, FocalPoints: out.FocalPoints, Briefings: out.Briefings, Records: out.Records, Truncated: out.Truncated, Consolidated: out.Consolidated, Stale: out.Stale, ConsolidatedRecords: out.ConsolidatedRecords, ProposalsWithdrawn: out.ProposalsWithdrawn, Contradictions: out.Contradictions, MergeCandidates: out.MergeCandidates, ReconcileFailed: out.ReconcileFailed}, err
}

// dreamReader is the model the reconcile phase reads a window with: the
// distillation model, read on every call (the operator may change it without a
// restart), asked for JSON. No model configured: an error, which the worker
// logs and the pass skips — never a guess at which model to spend on.
type dreamReader struct {
	settings distiller.SettingsReader
	caller   llmCaller
}

func (d dreamReader) Complete(ctx context.Context, system, user string) (string, error) {
	s, err := d.settings.Read(ctx)
	if err != nil {
		return "", err
	}
	if s.Model == "" {
		return "", errors.New("no distillation model configured")
	}
	return d.caller.CompleteJSON(ctx, s.Provider, s.Model, system, user)
}
