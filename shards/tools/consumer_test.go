// Package tools_test holds the shard's external tests. This file in
// particular imports NOTHING from zbot/shard/tools: the consumer below is
// the proof of the thesis — a piece obtains the tools through the slot
// naming only zh types (ACCEPTANCE AC4: zero shard references here).
package tools_test

import (
	"context"
	"testing"
	"time"

	"zbot/zh/compose"
	"zbot/zh/domain"
)

// consumer reads the tools slot. It is a stand-in for the engine.
type consumer struct {
	slot   *compose.Slot[domain.Provider]
	got    []domain.Tool
	loaded chan struct{}
}

func (c *consumer) Name() string             { return "consumer" }
func (c *consumer) Needs() []compose.Binding { return []compose.Binding{c.slot} }
func (c *consumer) On(_ context.Context, v compose.View, _ *compose.Scope) (func(), error) {
	p, _, ok := compose.Value(v, c.slot)
	if !ok {
		return nil, compose.ErrNotSatisfied
	}
	c.got = p.Tools()
	close(c.loaded)
	return nil, nil
}

func waitActive(t *testing.T, ps *compose.PieceState) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for ps.State() != compose.Active {
		if time.Now().After(deadline) {
			t.Fatalf("state %s, want active (err %v)", ps.State(), ps.Err())
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func toolNames(ts []domain.Tool) map[string]bool {
	m := map[string]bool{}
	for _, tl := range ts {
		m[tl.Def().Name] = true
	}
	return m
}
