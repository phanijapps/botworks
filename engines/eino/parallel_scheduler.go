package eino

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/schema"
	"golang.org/x/sync/semaphore"

	"zbot/zh/domain"
)

// parallelScope shares the side-effect gate across one goal's descendants.
type parallelScope struct {
	limit    int
	effects  *semaphore.Weighted
	writesMu sync.Mutex
	writes   map[string]string
}

func newParallelScope(limit int) *parallelScope {
	if limit < 1 {
		limit = 1
	}
	return &parallelScope{limit: limit, effects: semaphore.NewWeighted(16), writes: make(map[string]string)}
}

// toolRound divides one model response into ordered groups. Only adjacent
// delegations share a group; all other tools retain their original order.
type toolRound struct {
	tickets map[string]*roundGroup
	invalid bool
}

type roundGroup struct {
	wait       <-chan struct{}
	done       chan struct{}
	slots      chan struct{}
	mu         sync.Mutex
	remaining  int
	delegation bool
}

func newToolRound(calls []schema.ToolCall, limit int) *toolRound {
	round := &toolRound{tickets: make(map[string]*roundGroup, len(calls))}
	ready := make(chan struct{})
	close(ready)
	var previous <-chan struct{} = ready
	var group *roundGroup
	for _, call := range calls {
		isDelegation := strings.HasPrefix(call.Function.Name, "delegate_")
		if group == nil || !isDelegation || !group.delegation {
			capacity := 1
			if isDelegation {
				capacity = max(1, limit)
			}
			group = &roundGroup{wait: previous, done: make(chan struct{}), slots: make(chan struct{}, capacity), delegation: isDelegation}
			previous = group.done
		}
		group.remaining++
		if call.ID == "" || round.tickets[call.ID] != nil {
			round.invalid = true
		}
		round.tickets[call.ID] = group
	}
	return round
}

func (g *roundGroup) finish(acquired bool) {
	if acquired {
		<-g.slots
	}
	g.mu.Lock()
	g.remaining--
	if g.remaining == 0 {
		close(g.done)
	}
	g.mu.Unlock()
}

// enter returns a release function. waitChanged is called only for a call
// that actually waited, with true when queued and false when dequeued.
func (r *toolRound) enter(ctx context.Context, id string, waitChanged func(bool, bool)) (func(), error) {
	if r.invalid {
		return nil, fmt.Errorf("tool round contains missing or duplicate call IDs")
	}
	g := r.tickets[id]
	if g == nil {
		return nil, fmt.Errorf("tool occurrence %q is not in the current round", id)
	}
	if err := ctx.Err(); err != nil {
		g.finish(false)
		return nil, err
	}
	queued := false
	markQueued := func() {
		if !queued {
			queued = true
			waitChanged(true, false)
		}
	}
	select {
	case <-g.wait:
	default:
		markQueued()
		select {
		case <-g.wait:
		case <-ctx.Done():
			g.finish(false)
			waitChanged(false, true)
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		g.finish(false)
		if queued {
			waitChanged(false, true)
		}
		return nil, err
	}
	select {
	case g.slots <- struct{}{}:
	default:
		markQueued()
		select {
		case g.slots <- struct{}{}:
		case <-ctx.Done():
			g.finish(false)
			waitChanged(false, true)
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		g.finish(true)
		if queued {
			waitChanged(false, true)
		}
		return nil, err
	}
	if queued {
		waitChanged(false, false)
	}
	return func() { g.finish(true) }, nil
}

type toolCallContextKey struct{}

func withToolCallID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, toolCallContextKey{}, id)
}
func toolCallID(ctx context.Context) string {
	id, _ := ctx.Value(toolCallContextKey{}).(string)
	return id
}

func delegationQueuePayload(name, args, callID string) *domain.DelegationPayload {
	if !strings.HasPrefix(name, "delegate_") {
		return nil
	}
	var input struct {
		Agent string `json:"agent"`
		Task  string `json:"task"`
	}
	if json.Unmarshal([]byte(args), &input) != nil || input.Task == "" {
		return nil
	}
	if name != dispatchDelegateTool {
		input.Agent = strings.TrimPrefix(name, "delegate_")
	}
	if input.Agent == "" {
		return nil
	}
	return &domain.DelegationPayload{ChildAgent: input.Agent, Task: input.Task, CallID: callID}
}

func (m *persistenceMW) queueEvent(ctx context.Context, name, args, callID string, queued, cancelled bool) {
	p := delegationQueuePayload(name, args, callID)
	if p == nil {
		return
	}
	kind, text := domain.EventDelegationDequeued, "Delegation ready"
	if queued {
		kind, text, p.Status = domain.EventDelegationQueued, "Delegation queued", "queued"
	}
	if cancelled {
		text, p.Status = "Queued delegation cancelled", "cancelled"
	}
	event, row := m.a.delegationEvent(m.in, kind, p, text)
	event.ExecutionID, event.Agent = m.in.execID, m.in.agent()
	event.Timestamp = time.Now().UTC()
	row.ExecutionID = m.in.execID
	row.CreatedAt = event.Timestamp.Format(time.RFC3339Nano)
	payload, _ := json.Marshal(map[string]any{"text": text, "agent": event.Agent, "delegation": p})
	row.Payload = string(payload)
	_ = m.a.st.AppendEvent(row) //nolint:errcheck // same attempted-durable-first posture as other delegation events
	m.a.streamDelegation(ctx, m.events, event)
}

func (s *parallelScope) acquireEffect(ctx context.Context, name string) (func(), error) {
	if strings.HasPrefix(name, "delegate_") {
		return func() {}, nil
	}
	weight := int64(16)
	if name == "karta_fetch_url" {
		weight = 1
	}
	if err := s.effects.Acquire(ctx, weight); err != nil {
		return nil, err
	}
	return func() { s.effects.Release(weight) }, nil
}

// guardWrite rejects a second child's write to a path already written by a
// sibling in this goal. The effect gate is held while this function runs.
func (s *parallelScope) guardWrite(in runInput, name, args string, call func() domain.Result) domain.Result {
	if name != "write" || in.wardHost == nil {
		return call()
	}
	view := in.wardHost.Active()
	if view == nil {
		return call()
	}
	var input struct {
		Path string `json:"path"`
	}
	if json.Unmarshal([]byte(args), &input) != nil || strings.TrimSpace(input.Path) == "" {
		return call()
	}
	path := view.Name + "/" + canonicalWardPath(input.Path)
	s.writesMu.Lock()
	owner := s.writes[path]
	s.writesMu.Unlock()
	if owner != "" && owner != in.execID {
		return domain.Result{Err: fmt.Errorf("ward write conflict: another child already wrote %q", input.Path)}
	}
	result := call()
	if result.Err == nil && !result.Failed && result.WardWrite != "" {
		s.writesMu.Lock()
		s.writes[path] = in.execID
		s.writesMu.Unlock()
	}
	return result
}
