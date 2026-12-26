// Package core is the built-in tool provider: the daemon's primitive
// tools (clock.now, echo) and the identity check that tells a builtin
// from a tool merely named like one. It is a PROVIDER of the tool
// contract in zh/domain — never the contract's home.
//
// Copied by reference from the donor's tools/core (923 LOC): the four
// declarations a provider needs. Retrieval and SourceIndex — the
// engine's fetch machinery that lived in the same package — are NOT
// copied here; their only callers are in the engine shard (05), which
// copies them itself.
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"zbot/zh/domain"
)

// BuiltinProvider serves the compiled-in tools.
type BuiltinProvider struct{}

// Tools — Tools lists the builtin tools (clock_now, echo).
func (BuiltinProvider) Tools() []domain.Tool { return []domain.Tool{ClockNow{}, Echo{}} }

// ClockNow reports the current UTC time.
type ClockNow struct{}

// Def — Def describes the clock_now tool.
func (ClockNow) Def() domain.Def {
	return domain.Def{Name: "clock.now", Description: "Returns the current UTC time as RFC3339.",
		ParamsJSON: `{"type":"object","properties":{}}`}
}

// Exec — Exec returns the current wall-clock time.
func (ClockNow) Exec(_ context.Context, _ string) domain.Result {
	return domain.Result{Output: time.Now().UTC().Format(time.RFC3339)}
}

// Echo returns its input (bounded).
type Echo struct{}

// Def — Def describes the echo tool.
func (Echo) Def() domain.Def {
	return domain.Def{Name: "echo", Description: "Returns the provided text (bounded length).",
		ParamsJSON: `{"type":"object","properties":{"text":{"type":"string","maxLength":4096}},"required":["text"]}`}
}

// Exec — Exec returns the input arguments unchanged.
func (Echo) Exec(_ context.Context, argsJSON string) domain.Result {
	var args struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return domain.Result{Err: fmt.Errorf("echo: invalid args: %w", err)}
	}
	if args.Text == "" {
		return domain.Result{Err: fmt.Errorf("echo: args require text")}
	}
	if len(args.Text) > 4096 {
		args.Text = args.Text[:4096]
	}
	return domain.Result{Output: args.Text}
}

// HasStableBuiltin reports only capabilities supplied by the immutable
// builtins provider or an immutable composition containing it. A custom
// provider cannot claim this identity by returning a similarly named tool.
func HasStableBuiltin(p domain.Provider, class string) bool {
	switch class {
	case "builtin.echo.v1", "builtin.clock.v1":
	default:
		return false
	}
	switch provider := p.(type) {
	case BuiltinProvider:
		return true
	case *BuiltinProvider:
		return provider != nil
	}
	for _, child := range domain.Children(p) {
		if HasStableBuiltin(child, class) {
			return true
		}
	}
	return false
}

// Capabilities is the builtins' own account for the planes (15): two
// tools, offered everywhere, described here.
func Capabilities() domain.Capability {
	return domain.Capability{
		Name: "builtin", Title: "builtin", Provider: BuiltinProvider{},
		// Not on the chat plane: the lean surface offers no clock or echo
		// (operator direction, daemon/boot/AGENTS.md) — the capability
		// says so itself now, where before only the root's wiring did.
		Planes: []string{domain.PlaneResearch, domain.PlaneDelegation},
		Prompt: "The harness's own tools — small and always present.",
		Descriptions: map[string]string{
			"clock.now": "current UTC time.",
			"echo":      "returns text (a test seam).",
		},
	}
}
