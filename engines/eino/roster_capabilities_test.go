package eino

import (
	"context"
	"reflect"
	"sort"
	"testing"

	"zbot/shard/engine/wardtest"
	"zbot/zh/domain"
)

// The research plane derives its roster from the capability registry (15)
// and its prompt's roster section from exactly that roster. With a
// registry, the INVENTORY does not consult the adapter's construction-time
// provider (the "legacy" tool below is in it and must not be offered —
// history_policy still reads that provider for builtin-class checks), and a
// capability for another plane is not offered either.
func TestResearchRosterComesFromTheRegistryAndAdvertisesWhatItOffers(t *testing.T) {
	legacy := rosterTool{"legacy"}
	chatOnly := rosterTool{"chat_only"}
	memory := rosterTool{"memory_remember"}
	builtin := rosterTool{"clock.now"}
	reg := domain.NewCapabilityRegistry()
	reg.Publish(domain.Capability{Name: "builtin", Title: "builtin", Provider: rosterProvider{[]domain.Tool{builtin}}})
	reg.Publish(domain.Capability{Name: "memory", Title: "memory (alaya)", Provider: rosterProvider{[]domain.Tool{memory}}, Descriptions: map[string]string{"memory_remember": "store a durable fact"}})
	reg.Publish(domain.Capability{Name: "chat-only", Title: "chat only", Planes: []string{domain.PlaneChat}, Provider: rosterProvider{[]domain.Tool{chatOnly}}})

	a := New(nil, nil, nil, rosterProvider{[]domain.Tool{legacy, builtin}}, nil) // the pre-registry base: includes `legacy`
	a.SetCapabilities(reg)
	kept, dropped, collided := a.inventory(context.Background(), make(chan domain.TimelineEvent, 4), runInput{})
	names := rosterNamesOf(kept)
	if !reflect.DeepEqual(names, []string{"clock.now", "memory_remember"}) {
		t.Fatalf("the research roster %v (dropped %v, collided %v) — want the registry's research plane only", names, rosterNamesOf(dropped), collided)
	}
	prompt := domain.WithRoster("persona\n"+domain.ToolRosterMarker+"\nrest", kept, reg.For(domain.PlaneResearch))
	if got := domain.RosterNames(prompt); !reflect.DeepEqual(got, []string{"clock.now", "memory_remember"}) {
		t.Fatalf("the prompt's roster %v != the offered %v", got, names)
	}
	if !rosterContains(prompt, "store a durable fact") || rosterContains(prompt, domain.ToolRosterMarker) {
		t.Fatalf("the memory capability's text or the marker is wrong:\n%s", prompt)
	}
}

type rosterTool struct{ name string }

func (n rosterTool) Def() domain.Def {
	return domain.Def{Name: n.name, Description: "the " + n.name + " tool"}
}
func (n rosterTool) Exec(context.Context, string) domain.Result {
	return domain.Result{}
}

type rosterProvider struct{ tools []domain.Tool }

func (l rosterProvider) Tools() []domain.Tool { return l.tools }

func rosterNamesOf(tools []domain.Tool) []string {
	out := make([]string, 0, len(tools))
	for _, x := range tools {
		out = append(out, x.Def().Name)
	}
	sort.Strings(out)
	return out
}

func rosterContains(s, sub string) bool {
	return len(s) >= len(sub) && (func() bool {
		for i := 0; i+len(sub) <= len(s); i++ {
			if s[i:i+len(sub)] == sub {
				return true
			}
		}
		return false
	})()
}

// The regression 15's review found (a P0): a plane-owned capability's
// declaration must never enter a plane's executable roster. The ward
// capability is published with planes research+chat and a throwaway host's
// tools; before PlaneOwned, those tools came out of the registry AHEAD of
// the engine's sticky, guarded ward plane — the unguarded copy executed.
// Now the registry's plane excludes it, the run's own host supplies the
// ward tools (guarded, event-bearing), every name appears once, and the
// index tool the goal-run plane does not offer stays out.
func TestPlaneOwnedCapabilityNeverEntersTheRoster(t *testing.T) {
	root := t.TempDir()
	wp, err := wardtest.New(root)
	if err != nil {
		t.Fatal(err)
	}
	throwaway := wp.NewHost()
	reg := domain.NewCapabilityRegistry()
	reg.Publish(domain.Capability{Name: "builtin", Title: "builtin", Provider: rosterProvider{[]domain.Tool{rosterTool{"clock.now"}}}})
	reg.Publish(domain.Capability{Name: "ward", Title: "ward", PlaneOwned: true, Planes: []string{domain.PlaneResearch, domain.PlaneChat},
		Provider: throwaway.Tools().Provider()})
	a := New(nil, nil, nil, rosterProvider{[]domain.Tool{rosterTool{"clock.now"}}}, nil)
	a.SetCapabilities(reg)
	a.SetWardProvider(wp)
	host := wp.NewHost()
	kept, _, _ := a.inventory(context.Background(), make(chan domain.TimelineEvent, 4), runInput{wardHost: host})
	names := rosterNamesOf(kept)
	for _, n := range names {
		if count(names, n) != 1 {
			t.Fatalf("%s offered %d times: %v", n, count(names, n), names)
		}
	}
	if count(names, "wards") > 0 {
		t.Fatalf("the index tool is offered on the goal-run plane: %v", names)
	}
	for _, x := range kept {
		if x.Def().Name == "ward_use" {
			if _, guarded := x.(guardWardPolicy); !guarded {
				t.Fatalf("ward_use is %T, not the engine's guarded plane tool", x)
			}
		}
	}
	// The registry's research plane itself excludes the declaration.
	for _, x := range reg.ProviderFor(domain.PlaneResearch).Tools() {
		if n := x.Def().Name; n == "ward_use" || n == "ward_create" || n == "wards" {
			t.Fatalf("ProviderFor(research) hands out the ward declaration's %s", n)
		}
	}
}

func count(xs []string, x string) int {
	n := 0
	for _, v := range xs {
		if v == x {
			n++
		}
	}
	return n
}
