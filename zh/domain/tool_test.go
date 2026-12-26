package domain

import (
	"context"
	"testing"
)

type echo struct{ name string }

func (e echo) Def() Def                                { return Def{Name: e.name} }
func (e echo) Exec(_ context.Context, _ string) Result { return Result{Output: e.name} }
func (e echo) Tools() []Tool                           { return []Tool{e} }

func TestExecuteFindsTheNamedTool(t *testing.T) {
	p := Multi(echo{"a"}, echo{"b"})
	if got := Execute(context.Background(), p, "b", "{}").Output; got != "b" {
		t.Fatalf("Execute(b) = %q", got)
	}
}

func TestExecuteUnknownToolIsATypedErrorResult(t *testing.T) {
	r := Execute(context.Background(), echo{"a"}, "nope", "{}")
	if r.Err == nil || r.Output != "" {
		t.Fatalf("unknown tool: %+v, want a typed error and no output", r)
	}
}

func TestMultiPanicsOnDuplicateNamesAtComposition(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("Multi with duplicate tool names did not panic at composition time")
		}
	}()
	_ = Multi(echo{"x"}, echo{"x"})
}

func TestChildrenSeesThroughMultiOnly(t *testing.T) {
	if n := len(Children(echo{"a"})); n != 0 {
		t.Fatalf("atomic provider reported %d children", n)
	}
	if n := len(Children(Multi(echo{"a"}, echo{"b"}))); n != 2 {
		t.Fatalf("Multi reported %d children, want 2", n)
	}
}

func TestLookupNilWhenAbsent(t *testing.T) {
	if Lookup(echo{"a"}, "zzz") != nil {
		t.Fatal("Lookup returned a def for an absent tool")
	}
	if Lookup(echo{"a"}, "a") == nil {
		t.Fatal("Lookup returned nil for a present tool")
	}
}
