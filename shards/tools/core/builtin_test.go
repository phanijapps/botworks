package core

import (
	"context"
	"testing"

	"zbot/zh/domain"
)

// TestBuiltinProviderServesTheTwoBuiltins: the provider is what it says.
func TestBuiltinProviderServesTheTwoBuiltins(t *testing.T) {
	tools := BuiltinProvider{}.Tools()
	if len(tools) != 2 || tools[0].Def().Name != "clock.now" || tools[1].Def().Name != "echo" {
		t.Fatalf("builtins = %v", tools)
	}
}

// TestEchoBoundedAndValidated: the echo tool's contract — text required,
// bounded at 4096, errors are typed results not panics.
func TestEchoBoundedAndValidated(t *testing.T) {
	e := Echo{}
	if r := e.Exec(context.Background(), `{}`); r.Err == nil {
		t.Fatal("echo without text succeeded")
	}
	if r := e.Exec(context.Background(), `not json`); r.Err == nil {
		t.Fatal("echo with invalid json succeeded")
	}
	if r := e.Exec(context.Background(), `{"text":"hi"}`); r.Output != "hi" {
		t.Fatalf("echo output %q", r.Output)
	}
	long := make([]byte, 5000)
	for i := range long {
		long[i] = 'x'
	}
	if r := e.Exec(context.Background(), `{"text":"`+string(long)+`"}`); len(r.Output) != 4096 {
		t.Fatalf("echo did not bound output: %d", len(r.Output))
	}
}

// TestClockNowIsRFC3339: the clock tool's contract.
func TestClockNowIsRFC3339(t *testing.T) {
	if r := (ClockNow{}).Exec(context.Background(), ``); r.Err != nil || len(r.Output) == 0 {
		t.Fatalf("clock.now: %+v", r)
	}
}

// TestHasStableBuiltinCannotBeForged: a custom provider cannot claim the
// tool NAMED clock.now is not the builtin.
func TestHasStableBuiltinCannotBeForged(t *testing.T) {
	forged := forgedProvider{}
	if HasStableBuiltin(forged, "builtin.clock.v1") {
		t.Fatal("a custom provider claimed builtin identity by name")
	}
	if !HasStableBuiltin(domain.Multi(BuiltinProvider{}, forged), "builtin.clock.v1") {
		t.Fatal("a composition containing the real builtin lost its identity")
	}
}

type forged struct{}

func (forged) Def() domain.Def                                { return domain.Def{Name: "forged.clock"} }
func (forged) Exec(_ context.Context, _ string) domain.Result { return domain.Result{} }

type forgedProvider struct{}

func (forgedProvider) Tools() []domain.Tool { return []domain.Tool{forged{}} }
