package boot

// The distiller's session-source adapter (extracted from main.go — LOC
// budget). Reads newest sessions first from the kernel store.

import (
	"context"
	"time"

	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/shard/memory/distiller"
	"zbot/zh/domain"
)

// storeSource adapts the conversation store to the distiller's
// SessionSource (kernel seam read; newest sessions first). The skip is
// the distiller's terminal-marker rule (A5): sessions it rules out are
// examined but never counted toward the limit, so an unprocessed session
// is reached however many distilled or dead-lettered ones sit above it —
// up to scanBound sessions examined per pass.
type storeSource struct {
	db            *zbotstore.Store
	localPolicy   func(string) (bool, error)
	alayaDisabled func(string) bool
}

// scanBound is how many sessions one pass examines, marked or not.
const scanBound = 500

func (s storeSource) FinishedSessions(ctx context.Context, limit int, skip func(sessionID string) bool) ([]distiller.Session, error) {
	sessions, err := s.db.ListSessions(scanBound)
	if err != nil {
		return nil, err
	}
	var out []distiller.Session
	for _, sess := range sessions {
		if skip(sess.ID) { // a success or a dead-letter: terminal, and not counted
			continue
		}
		if len(out) >= limit {
			break
		}
		if s.alayaDisabled != nil && s.alayaDisabled(sess.Agent) {
			continue
		}
		if s.localPolicy != nil {
			local, err := s.localPolicy(sess.ID)
			if err != nil || local {
				continue
			}
		}
		msgs, err := s.db.DistillationMessages(ctx, sess.ID, 500)
		if err != nil || len(msgs) == 0 {
			continue
		}
		last := msgs[len(msgs)-1]
		finished := time.Since(last.CreatedAt) >= distiller.IdleThreshold()
		ds := distiller.Session{ID: sess.ID, ExecutionID: last.ExecutionID, Finished: finished,
			Realm: domain.RealmForWard(sess.Ward)} // a ward's work lands in the ward's realm, chat in the user's (R1)
		for _, m := range msgs {
			ds.Messages = append(ds.Messages, distiller.SessionMessage{Role: string(m.Role), Content: m.Content, Seq: m.Seq})
		}
		out = append(out, ds)
	}
	return out, nil
}
