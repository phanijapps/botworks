package boot

// A restart's leftovers on the record (40b). The orphan sweep closes every
// execution a previous daemon lifetime left running — a delegated child
// among them — as `interrupted`; no run then writes the child's
// `delegation_completed`. This closes that record at boot: one completion
// frame per such child, durable first then published, nested under its
// `delegation_started`, written once (a completion naming the child takes
// it off the list). The child is never rerun.

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"

	"zbot/engine/einohand/lib/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func closeDelegationRecords(ctx context.Context, db *store.Store, bus *eventbus.Bus) error {
	left, err := db.InterruptedDelegations()
	if err != nil {
		return err
	}
	for _, d := range left {
		payload := &domain.DelegationPayload{ChildAgent: d.Agent, Task: d.Task, ExecutionID: d.ChildID, Status: "interrupted"}
		text := fmt.Sprintf("delegation completed: %s — interrupted (the daemon restarted while the child ran)", d.Agent)
		raw, _ := json.Marshal(map[string]any{"text": text, "agent": d.ParentAgent, "delegation": payload})
		evt := store.Event{ID: "evt-recover-" + uuid.NewString(), SessionID: d.SessionID, ExecutionID: d.ParentID, ParentID: d.StartedEventID,
			Kind: string(domain.EventDelegationCompleted), Payload: string(raw)}
		if err := db.AppendEvent(evt); err != nil {
			return fmt.Errorf("store: %w", err)
		}
		// ctx-ok: boot-recover — a durable frame's publish outlives the request; a lost publish loses the live frame only (the replay has the row)
		if err := bus.Publish(context.WithoutCancel(ctx), domain.TimelineEvent{
			ID: evt.ID, SessionID: d.SessionID, ParentID: d.StartedEventID, ExecutionID: d.ParentID, Timestamp: time.Now().UTC(),
			Kind: domain.EventDelegationCompleted, Agent: d.ParentAgent, Text: text, Delegation: payload}); err != nil {
			log.Printf("delegation: the completion of %s was recorded but not published: %v", d.ChildID, err)
		}
	}
	if len(left) > 0 {
		log.Printf("delegation: closed %d interrupted child record(s) a previous daemon lifetime left", len(left))
	}
	return nil
}
