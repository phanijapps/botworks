package eino

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type parallelFixtureGenerator struct {
	routingGenerator
	started     chan string
	release     map[string]chan struct{}
	failures    map[string]bool
	mu          sync.Mutex
	rootResults []string
}

type concurrentShellFixture struct{ active, max, calls atomic.Int32 }

func (*concurrentShellFixture) Def() domain.Def {
	return domain.Def{Name: "shell", Description: "fake side effect", ParamsJSON: `{"type":"object","properties":{}}`}
}

func (f *concurrentShellFixture) Exec(ctx context.Context, _ string) domain.Result {
	active := f.active.Add(1)
	f.calls.Add(1)
	for old := f.max.Load(); active > old && !f.max.CompareAndSwap(old, active); old = f.max.Load() {
	}
	defer f.active.Add(-1)
	select {
	case <-time.After(30 * time.Millisecond):
	case <-ctx.Done():
		return domain.Result{Err: ctx.Err()}
	}
	return domain.Result{Output: "done"}
}

func TestParallelChildrenSerializeShellSideEffects(t *testing.T) {
	t.Parallel()
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"shell root": {{toolCall: "delegate_researcher", args: `{"task":"shell child one"}`, extra: []fakeGenStep{
			{toolCall: "delegate_researcher", args: `{"task":"shell child two"}`},
			{toolCall: "delegate_researcher", args: `{"task":"shell child three"}`},
		}}, {content: "done"}},
		"shell child": {{toolCall: "shell", args: `{}`}, {content: "done"}},
	}}
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Tools = []string{"shell"}
	snap.Agents["researcher"] = researcher
	a := newADKDelegating(t, g, func() registry.Snapshot { return snap })
	a.SetParallelLimit(3)
	tool := &concurrentShellFixture{}
	a.toolProv = &liveProvider{ts: []domain.Tool{tool}}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "shell-guard", Goal: "shell root", Model: "prov/m1"}))
	if tool.max.Load() != 1 || tool.active.Load() != 0 || tool.calls.Load() != 3 {
		t.Fatalf("unsafe shell execution: max=%d active=%d calls=%d", tool.max.Load(), tool.active.Load(), tool.calls.Load())
	}
}

func TestParallelChildrenRefuseConflictingWardWrites(t *testing.T) {
	g := &routingGenerator{scripts: map[string][]fakeGenStep{
		"conflict root": {{toolCall: "delegate_researcher", args: `{"task":"conflict child one"}`, extra: []fakeGenStep{
			{toolCall: "delegate_researcher", args: `{"task":"conflict child two"}`},
		}}, {content: "done"}},
		"conflict child": {{toolCall: "write", args: `{"path":"outputs/shared.md","content":"first write"}`}, {content: "done"}},
	}}
	snap := agentSnap()
	researcher := snap.Agents["researcher"]
	researcher.Tools = []string{"write"}
	snap.Agents["researcher"] = researcher
	a := newADKDelegating(t, g, func() registry.Snapshot { return snap })
	a.SetParallelLimit(2)
	vault := newWardVault(t)
	a.SetWardProvider(vault)
	if err := a.EnsureWard(t.Context(), "conflict-test", "stock-analysis"); err != nil {
		t.Fatal(err)
	}
	drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: "conflict-test", Goal: "conflict root", Model: "prov/m1"}))
	rows, err := a.st.Replay("conflict-test", 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	success, conflicts := 0, 0
	for _, row := range rows {
		if row.ToolName != "write" {
			continue
		}
		if strings.Contains(row.Content, "ward write conflict") {
			conflicts++
		} else if !strings.HasPrefix(row.Content, "error:") {
			success++
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("expected one write and one explicit conflict, got %d / %d; rows=%+v", success, conflicts, rows)
	}
}

func (g *parallelFixtureGenerator) Generate(ctx context.Context, msgs []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	for _, msg := range msgs {
		if msg.Role == schema.User && strings.HasPrefix(msg.Content, "parallel child ") {
			g.started <- msg.Content
			select {
			case <-g.release[msg.Content]:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			if g.failures[msg.Content] {
				return nil, fmt.Errorf("fixture failure for %s", msg.Content)
			}
			return &schema.Message{Role: schema.Assistant, Content: msg.Content, ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{PromptTokens: 10, CompletionTokens: 2}}}, nil
		}
	}
	var result []string
	for _, msg := range msgs {
		if msg.Role == schema.Tool {
			result = append(result, msg.Content)
		}
	}
	if len(result) > 0 {
		g.mu.Lock()
		g.rootResults = result
		g.mu.Unlock()
	}
	return g.routingGenerator.Generate(ctx, msgs, opts...)
}

func TestParallelDelegationsOverlapAndFoldInInputOrder(t *testing.T) {
	g := &parallelFixtureGenerator{
		routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"parallel root": {
			{toolCall: "delegate_researcher", args: `{"task":"parallel child one"}`, extra: []fakeGenStep{
				{toolCall: "delegate_researcher", args: `{"task":"parallel child two"}`},
				{toolCall: "delegate_researcher", args: `{"task":"parallel child three"}`},
			}}, {content: "done"},
		}}},
		started: make(chan string, 3), release: map[string]chan struct{}{},
	}
	for _, name := range []string{"one", "two", "three"} {
		g.release["parallel child "+name] = make(chan struct{})
	}
	a := newADKDelegating(t, g, agentSnap)
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
	a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
	a.SetParallelLimit(3)
	stream := mustRun(t, a, domain.GoalRequest{SessionID: "parallel-test", Goal: "parallel root", Model: "prov/m1"})
	done := make(chan []domain.TimelineEvent, 1)
	go func() {
		var events []domain.TimelineEvent
		for event := range stream {
			events = append(events, event)
		}
		done <- events
	}()
	seen := map[string]bool{}
	for range 3 {
		select {
		case name := <-g.started:
			seen[name] = true
		case <-time.After(3 * time.Second):
			t.Fatal("three children did not overlap")
		}
	}
	if _, err := a.Steer(t.Context(), "parallel-test", "keep the evidence exact"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"three", "two", "one"} {
		close(g.release["parallel child "+name])
		time.Sleep(10 * time.Millisecond)
	}
	var events []domain.TimelineEvent
	select {
	case events = <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish")
	}
	if len(seen) != 3 {
		t.Fatalf("unexpected starts: %v", seen)
	}
	g.mu.Lock()
	results := append([]string(nil), g.rootResults...)
	g.mu.Unlock()
	if len(results) != 3 {
		t.Fatalf("parent received %d results: %v", len(results), results)
	}
	for i, name := range []string{"one", "two", "three"} {
		if results[i] != "parallel child "+name {
			t.Errorf("result %d out of order: %q", i, results[i])
		}
	}
	ids := map[string]bool{}
	for _, event := range events {
		if event.Kind == domain.EventDelegationStarted && event.Delegation != nil {
			ids[event.Delegation.CallID] = true
		}
	}
	if len(ids) != 3 || ids[""] {
		t.Fatalf("child call IDs missing or colliding: %v", ids)
	}
	assertParallelRoundFinalized(t, a, "parallel-test")
	t.Log("three children started before any finished; results retained input order")
}

func TestParallelLimitQueuesAndCancelsWithoutStartingQueuedChild(t *testing.T) {
	g := &parallelFixtureGenerator{
		routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"parallel root": {
			{toolCall: "delegate_researcher", args: `{"task":"parallel child one"}`, extra: []fakeGenStep{
				{toolCall: "delegate_researcher", args: `{"task":"parallel child two"}`},
				{toolCall: "delegate_researcher", args: `{"task":"parallel child three"}`},
			}}, {content: "done"},
		}}}, started: make(chan string, 3), release: map[string]chan struct{}{},
	}
	for _, name := range []string{"one", "two", "three"} {
		g.release["parallel child "+name] = make(chan struct{})
	}
	a := newADKDelegating(t, g, agentSnap)
	a.SetParallelLimit(2)
	stream := mustRun(t, a, domain.GoalRequest{SessionID: "parallel-cancel", Goal: "parallel root", Model: "prov/m1"})
	queued := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for event := range stream {
			if event.Kind == domain.EventDelegationQueued {
				select {
				case queued <- struct{}{}:
				default:
				}
			}
		}
	}()
	for range 2 {
		select {
		case <-g.started:
		case <-time.After(3 * time.Second):
			t.Fatal("two children did not start")
		}
	}
	select {
	case <-queued:
	case <-time.After(3 * time.Second):
		t.Fatal("waiting child was not reported")
	}
	select {
	case child := <-g.started:
		t.Fatalf("limit allowed a third child: %s", child)
	case <-time.After(50 * time.Millisecond):
	}
	if err := a.Cancel(t.Context(), "parallel-cancel"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled parent did not finish")
	}
	execs, err := a.st.SessionExecutions("parallel-cancel")
	if err != nil || len(execs) != 3 {
		t.Fatalf("queued child must not start: %+v, %v", execs, err)
	}
	for _, execution := range execs {
		if execution.Role() == "delegated" && execution.Status != "cancelled" {
			t.Errorf("running child not cancelled: %+v", execution)
		}
	}
	rows, err := a.st.Events("parallel-cancel", "", 200)
	if err != nil {
		t.Fatal(err)
	}
	var cancelled bool
	for _, row := range rows {
		if row.Kind == string(domain.EventDelegationDequeued) && strings.Contains(row.Payload, `"status":"cancelled"`) {
			cancelled = true
		}
	}
	if !cancelled {
		t.Fatal("queued cancellation did not survive replay")
	}
}

func TestLegacyParallelDelegationsOverlap(t *testing.T) {
	g := &parallelFixtureGenerator{
		routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"parallel root": {
			{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"parallel child one"}`, extra: []fakeGenStep{
				{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"parallel child two"}`},
				{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"parallel child three"}`},
			}}, {content: "done"},
		}}}, started: make(chan string, 3), release: map[string]chan struct{}{},
	}
	for _, name := range []string{"one", "two", "three"} {
		g.release["parallel child "+name] = make(chan struct{})
	}
	a := newADKDelegating(t, g, agentSnap)
	a.SetMCPAdmission(func(_ registry.Snapshot, _ []domain.MCPOrigin, bind func() error) error { return bind() })
	a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(agentSnap()) })
	a.SetParallelLimit(3)
	if err := a.SetLoop(LoopLegacy); err != nil {
		t.Fatal(err)
	}
	stream := mustRun(t, a, domain.GoalRequest{SessionID: "parallel-legacy", Goal: "parallel root", Model: "prov/m1"})
	done := make(chan struct{})
	go func() {
		for range stream {
		}
		close(done)
	}()
	for range 3 {
		select {
		case <-g.started:
		case <-time.After(3 * time.Second):
			t.Fatal("legacy children did not overlap")
		}
	}
	if _, err := a.Steer(t.Context(), "parallel-legacy", "keep the evidence exact"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"three", "two", "one"} {
		close(g.release["parallel child "+name])
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("legacy run did not finish")
	}
	g.mu.Lock()
	results := append([]string(nil), g.rootResults...)
	g.mu.Unlock()
	if len(results) != 3 {
		t.Fatalf("legacy parent received %d results", len(results))
	}
	for i, name := range []string{"one", "two", "three"} {
		if results[i] != "parallel child "+name {
			t.Errorf("legacy result %d out of order: %q", i, results[i])
		}
	}
	assertParallelRoundFinalized(t, a, "parallel-legacy")
}

func assertParallelRoundFinalized(t *testing.T, a *Adapter, sid string) {
	t.Helper()
	count := 0
	for _, row := range toolRows(t, a, sid) {
		if row.ExecutionID != "exec-root-"+sid || !delegationToolName(row.ToolName) {
			continue
		}
		_, manifest, err := a.st.SnapshotHandoffManifest(t.Context(), sid, row.ExecutionID, row.ID)
		if err != nil || !manifest.RoundFinalized {
			t.Fatalf("handoff round was not finalized: %v", err)
		}
		count++
	}
	if count != 3 {
		t.Fatalf("expected three finalized handoffs, got %d", count)
	}
}

func TestToolRoundPreservesMixedCallOrder(t *testing.T) {
	calls := []schema.ToolCall{
		{ID: "a", Function: schema.FunctionCall{Name: "delegate_a"}},
		{ID: "b", Function: schema.FunctionCall{Name: "delegate_b"}},
		{ID: "c", Function: schema.FunctionCall{Name: "write"}},
		{ID: "d", Function: schema.FunctionCall{Name: "delegate_d"}},
	}
	round := newToolRound(calls, 2)
	noop := func(bool, bool) {}
	first, err := round.enter(t.Context(), "a", noop)
	if err != nil {
		t.Fatal(err)
	}
	second, err := round.enter(t.Context(), "b", noop)
	if err != nil {
		t.Fatal(err)
	}
	entered := make(chan string, 2)
	release := make(chan struct{})
	go func() {
		done, err := round.enter(t.Context(), "c", noop)
		if err == nil {
			entered <- "c"
			<-release
			done()
		}
	}()
	go func() {
		done, err := round.enter(t.Context(), "d", noop)
		if err == nil {
			entered <- "d"
			done()
		}
	}()
	first()
	select {
	case id := <-entered:
		t.Fatalf("%s passed an unfinished preceding group", id)
	case <-time.After(20 * time.Millisecond):
	}
	second()
	select {
	case id := <-entered:
		if id != "c" {
			t.Fatalf("%s ran before the write", id)
		}
	case <-time.After(time.Second):
		t.Fatal("write did not start")
	}
	select {
	case id := <-entered:
		t.Fatalf("%s ran before the write completed", id)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	select {
	case id := <-entered:
		if id != "d" {
			t.Fatalf("unexpected call %s", id)
		}
	case <-time.After(time.Second):
		t.Fatal("final delegation did not start")
	}
}

func TestToolRoundRejectsDuplicateCallIDs(t *testing.T) {
	round := newToolRound([]schema.ToolCall{{ID: "same"}, {ID: "same"}}, 3)
	if _, err := round.enter(t.Context(), "same", func(bool, bool) {}); err == nil {
		t.Fatal("duplicate call IDs must fail closed")
	}
}

func TestParallelChildFailureKeepsSiblingResultsInOrder(t *testing.T) {
	g := &parallelFixtureGenerator{
		routingGenerator: routingGenerator{scripts: map[string][]fakeGenStep{"parallel root": {
			{toolCall: "delegate_researcher", args: `{"task":"parallel child one"}`, extra: []fakeGenStep{
				{toolCall: "delegate_researcher", args: `{"task":"parallel child two"}`},
				{toolCall: "delegate_researcher", args: `{"task":"parallel child three"}`},
			}}, {content: "done"},
		}}}, started: make(chan string, 3), release: map[string]chan struct{}{}, failures: map[string]bool{"parallel child two": true},
	}
	for _, name := range []string{"one", "two", "three"} {
		g.release["parallel child "+name] = make(chan struct{})
	}
	a := newADKDelegating(t, g, agentSnap)
	a.SetParallelLimit(3)
	stream := mustRun(t, a, domain.GoalRequest{SessionID: "parallel-failure", Goal: "parallel root", Model: "prov/m1"})
	done := make(chan struct{})
	go func() {
		for range stream {
		}
		close(done)
	}()
	for range 3 {
		select {
		case <-g.started:
		case <-time.After(3 * time.Second):
			t.Fatal("children did not start")
		}
	}
	for _, gate := range g.release {
		close(gate)
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("run did not finish")
	}
	g.mu.Lock()
	results := append([]string(nil), g.rootResults...)
	g.mu.Unlock()
	if len(results) != 3 || !strings.Contains(results[0], "parallel child one") || !strings.Contains(results[1], "fixture failure for parallel child two") || !strings.Contains(results[2], "parallel child three") {
		t.Fatalf("failure lost or reordered sibling results: %v", results)
	}
}
