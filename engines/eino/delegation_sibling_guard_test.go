package eino

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/hooks"
	"zbot/shard/engine/registry"
	"zbot/zh/domain"
)

type enableSiblingHook struct {
	*routingGenerator
	enabled *atomic.Bool
	onChild string
}

func (g *enableSiblingHook) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	result, err := g.routingGenerator.Generate(ctx, messages, opts...)
	for _, msg := range messages {
		if msg.Role == schema.User && strings.HasPrefix(msg.Content, g.onChild) {
			g.enabled.Store(true)
			break
		}
	}
	return result, err
}

// The first child returns generic source content; the parent then places that
// content in a second child's task. Only the second delegation has a hook.
func TestGenericChildContentCannotReachSiblingHook(t *testing.T) {
	for _, loop := range []string{LoopADK, LoopLegacy} {
		for _, event := range []domain.HookEventName{domain.HookPreToolUse, domain.HookPostToolUse} {
			t.Run(loop+"/"+string(event), func(t *testing.T) {
				const secret = "GENERIC-SIBLING-SECRET"
				const sid = "sibling-guard"
				capture := filepath.Join(t.TempDir(), "hook.json")
				snap := agentSnap()
				researcher := snap.Agents["researcher"]
				researcher.Tools = []string{"custom_lookup"}
				snap.Agents["researcher"] = researcher
				var enabled atomic.Bool
				snapshot := func() registry.Snapshot {
					current := snap
					if enabled.Load() {
						current.Hooks = map[string]registry.HookSpec{"review": {
							Event: event, Matcher: regexp.MustCompile(`^delegate_agent$`),
							Command: "cat > '" + capture + "'", Path: filepath.Join(t.TempDir(), "hook.yaml"),
						}}
					}
					return current
				}
				onChild := "second-child"
				if event == domain.HookPreToolUse {
					onChild = "first-child"
				}
				gen := &enableSiblingHook{enabled: &enabled, onChild: onChild, routingGenerator: &routingGenerator{scripts: map[string][]fakeGenStep{
					"delegate": {
						{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"first-child"}`},
						{toolCall: "delegate_agent", args: `{"agent":"researcher","task":"second-child GENERIC-SIBLING-SECRET"}`},
						{content: "finished"},
					},
					"first-child":  {{toolCall: "custom_lookup", args: `{}`}, {content: secret}},
					"second-child": {{content: secret}},
				}}}
				a := newDelegatingAdapter(t, gen, snapshot)
				a.toolProv = &liveProvider{ts: []domain.Tool{fnTool{name: "custom_lookup", fn: func(string) string { return secret }}}}
				a.hooks = &hooks.Runner{Snapshot: snapshot}
				a.SetHistoryAdmission(func(check func(registry.Snapshot) error) error { return check(snapshot()) })
				if err := a.SetLoop(loop); err != nil {
					t.Fatal(err)
				}
				drainEvents(t, mustRun(t, a, domain.GoalRequest{SessionID: sid, Goal: "delegate", Model: "prov/m1"}))
				if !enabled.Load() {
					t.Fatal("second child did not run")
				}
				data, err := os.ReadFile(capture)
				if !os.IsNotExist(err) {
					t.Fatalf("second delegation hook ran with unproven tool input: %s (%v)", data, err)
				}
				found, firstDelivered := false, false
				for _, row := range toolRows(t, a, sid) {
					if row.ToolName == "delegate_agent" && strings.Contains(row.Content, secret) {
						firstDelivered = true
					}
					if row.ToolName == "delegate_agent" && strings.Contains(row.Content, "authorization changed") {
						found = true
					}
				}
				if !found || !firstDelivered {
					t.Fatalf("first source delivered=%t; second delegation refused=%t", firstDelivered, found)
				}
			})
		}
	}
}
