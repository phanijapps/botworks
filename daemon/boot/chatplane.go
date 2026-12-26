package boot

// The quick-chat tool plane (15): the lean exchange offers the registry's
// chat plane — the memory and knowledge tools (so a model told it can
// remember can), the live MCP tools, shared-memory writes guarded; the
// builtins stay OFF this surface (operator direction, now the builtin
// capability's own declaration); recall also rides the ## Context
// section. The donor also offered the
// WARD plane here (a sticky host, ward tools, ward events, the active-
// ward section); wards are a product concern and this daemon binds no
// vault, so there is no host to wire; a product that binds one (08)
// gets the full ward plane here.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"zbot/zh/eventbus"

	"zbot/daemon/chat"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	zbotstore "zbot/shard/engine/store"
	"zbot/zh/domain"
)

// emptyProvider offers nothing (the chat plane is the registry's chat
// set below — clock/echo stay off quick chat).
type emptyProvider struct{}

func (emptyProvider) Tools() []domain.Tool { return nil }

// wireChatToolPlane mounts the ward + MCP planes on the lean exchange.
// wireChatToolPlane is the quick chat's tool plane: the live MCP tools
// with shared-memory writes guarded, plus — when a product bound a ward
// provider (08) — the WARD plane for the default session: one sticky
// host, the ward tools with ward_use/ward_create guarded by the local-only
// policy, ward transitions on the Timeline, and the active-ward prompt
// section. With no provider there is no host to wire and the chat's ward
// seams stay unset, which it tolerates.
// wireChatToolPlane wires the chat plane's tools and ward seams. The
// roster comes from the capability registry (15): every capability offered
// on the chat plane, its tools bound where the plane owns the instance
// (the ward tools to the sticky host), the guards applied as today — the
// policies' declarations moving onto the capabilities is follow-up C.
func wireChatToolPlane(chatSvc *chat.Service, wards domain.WardProvider, caps *domain.CapabilityRegistry, db *zbotstore.Store, bus *eventbus.Bus, catalog *providers.Catalog) {
	var host domain.WardHost
	if wards != nil {
		host = wards.NewHost()
		chatSvc.SetWardEvictor(func(name string) {
			if view := host.Active(); view != nil && view.Name == name {
				host.Leave()
			}
		})
		// Hosting transitions are observable (constitution rule 4): the
		// default session's Timeline carries ward_entered / ward_created,
		// persisted durable-first, then published.
		host.SetOnTransition(func(tr domain.WardTransition) {
			kind, text := domain.EventWardEntered, "entered ward "+tr.Ward
			if tr.Previous != "" {
				text = "switched ward " + tr.Previous + " → " + tr.Ward
			}
			if tr.Created {
				kind, text = domain.EventWardCreated, "created ward "+tr.Ward
			}
			payload := &domain.WardEventPayload{Ward: tr.Ward, Archetype: tr.Archetype, Previous: tr.Previous, Digest: tr.Digest}
			id := fmt.Sprintf("evt-ward-%d", time.Now().UnixNano())
			raw, _ := json.Marshal(map[string]any{"text": text, "ward": payload})
			_ = db.AppendEvent(zbotstore.Event{ID: id, SessionID: chat.DefaultSessionID, Kind: string(kind), Payload: string(raw)}) //nolint:errcheck // attempted-durable-first
			_ = bus.Publish(context.Background(), domain.TimelineEvent{                                                             //nolint:errcheck // fire-and-forget // ctx-ok: F-15
				ID: id, SessionID: chat.DefaultSessionID, Kind: kind, Text: text, Ward: payload, Timestamp: time.Now().UTC(),
			})
		})
	}
	chatSvc.SetModelPolicy(modelrouting.ChatLocalModelPolicy(host, db, catalog))
	chatSvc.SetExtraToolsForModel(func(sessionID string, provider providers.Provider, model string) []domain.Tool {
		var set []domain.Tool
		seen := map[string]bool{}
		for _, c := range caps.For(domain.PlaneChat) {
			var tools []domain.Tool
			// A plane-owned capability is a declaration (names,
			// descriptions, prompt); its tools are bound to the instance
			// this plane owns — the sticky host — never the declaration's.
			// With no host, the capability offers nothing here.
			if c.PlaneOwned {
				if host != nil {
					tools = append(tools, host.Tools().Provider().Tools()...)
				}
			} else {
				tools = append(tools, c.Provider.Tools()...)
			}
			for _, tool := range domain.DedupeTools(tools) {
				if seen[tool.Def().Name] {
					continue // two capabilities may share one provider: a name appears once
				}
				seen[tool.Def().Name] = true
				switch name := tool.Def().Name; {
				case name == "ward_use":
					tool = modelrouting.NewWardGuard(tool, host, db, sessionID, modelrouting.ResolvedLocalModel(catalog)(provider, model), false)
				case name == "ward_create":
					tool = modelrouting.NewWardGuard(tool, host, db, sessionID, modelrouting.ResolvedLocalModel(catalog)(provider, model), true)
				case domain.SharedMemoryWriteTool(name):
					tool = modelrouting.NewMemoryGuard(tool, db, sessionID)
				}
				set = append(set, tool)
			}
		}
		return set
	})
	if host != nil {
		chatSvc.SetActiveWard(func() string {
			if host.Active() == nil {
				return ""
			}
			return strings.Replace(host.ActiveSection(), "ACTIVE WARD:", "## Active Ward\n", 1)
		})
	}
}
