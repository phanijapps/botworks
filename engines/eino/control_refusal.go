package eino

import (
	"context"
	"fmt"

	"zbot/shard/engine/store"
)

func rootControlRefusal(in runInput, name string) bool {
	if name != "echo" && name != "clock.now" {
		return false
	}
	if in.isChild {
		return in.sourceRootID != "" && in.sourceAttemptID != nil && *in.sourceAttemptID != ""
	}
	return in.attemptID != nil && *in.attemptID != ""
}

func (a *Adapter) saveControlRefusal(ctx context.Context, in runInput, id, name, args string) error {
	if !rootControlRefusal(in, name) || id == "" {
		return fmt.Errorf("control refusal identity unavailable")
	}
	if in.isChild {
		ref := store.ControlHistoryReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), AttemptID: *in.sourceAttemptID, SourceNamed: true, Class: name}
		return in.historyPolicy.recordChildControlRefusal(func() (store.ControlHistoryReference, error) {
			return a.st.SaveChildControlRefusalReference(ctx, in.sourceRootID, ref, args)
		}, in.sourceRootID, in.historyActors)
	}
	ref := store.ControlRefusalReference{MessageID: id, SessionID: in.sessionID, ExecutionID: in.execID, Agent: in.agent(), AttemptID: *in.attemptID, Tool: name}
	saved, err := a.st.SaveRootControlRefusalReference(ctx, ref, args)
	if err != nil {
		return err
	}
	in.historyPolicy.addCurrentControlRefusal(saved)
	return nil
}
