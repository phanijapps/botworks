package apiconformance

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// noAnalysisRow (38b; it was analysisBypassedRow, 28) opens a fresh
// events stream for a finished session and reads its replay: the Timeline
// must carry no `analysis_*` row at all — the pre-run analyst left, and a
// run's own rows are the whole trail (the durable record, not the
// scenario's own log line).
func noAnalysisRow(ctx context.Context, d *Driver, sessionID string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	frames, errs, stop, err := d.Stream(ctx, sessionID)
	if err != nil {
		return err
	}
	defer stop()
	replayed := false
	analysis := ""
	for f := range frames {
		if strings.HasPrefix(f.Event, "analysis_") {
			analysis = f.Event
		}
		if f.Event == "replay_done" {
			replayed = true
			break
		}
	}
	if !replayed {
		select {
		case err := <-errs:
			if err != nil {
				return fmt.Errorf("the events stream ended before replay_done: %w", err)
			}
		default:
		}
		return fmt.Errorf("the events stream closed before replay_done")
	}
	if analysis != "" {
		return fmt.Errorf("the session's replay carries a %s row — no analysis precedes a run since the analyst left", analysis)
	}
	return nil
}
