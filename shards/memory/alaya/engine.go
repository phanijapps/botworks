package alaya

import (
	"context"
	"encoding/json"

	"zbot/zh/domain"
)

// HostContextKey is the context key the calling layer uses to stamp
// execution identity (session, execution, agent) onto a tool call. The
// binding fills missing fields from its configured fallback; tool
// arguments never carry provenance (Dispatch rejects reserved fields).
type HostContextKey struct{}

// ToolProvider exposes the seven alaya tools on the kernel tool plane
// (domain.Provider). The alaya package implements the kernel interface
// — the plugin zone imports downward; nothing in the kernel imports
// alaya. Provenance comes from context values under HostContextKey
// plus the fallback supplied here (typically source: agent, root).
func (s *System) ToolProvider(fallback domain.AlayaHostContext) domain.Provider {
	return &alayaProvider{sys: s, fallback: fallback}
}

type alayaProvider struct {
	sys      *System
	fallback domain.AlayaHostContext
}

func (p *alayaProvider) Tools() []domain.Tool {
	out := make([]domain.Tool, 0, len(Tools()))
	for _, def := range Tools() {
		out = append(out, &alayaTool{sys: p.sys, def: def, fallback: p.fallback})
	}
	return out
}

type alayaTool struct {
	sys      *System
	def      ToolDef
	fallback domain.AlayaHostContext
}

func (t *alayaTool) Def() domain.Def {
	schema, _ := json.Marshal(t.def.Schema)
	return domain.Def{
		Name:        t.def.Name,
		Description: descriptionOf(t.def.Schema),
		ParamsJSON:  string(schema),
	}
}

func (t *alayaTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	host := t.fallback
	// A run stamps its identity as domain.RunScope (the engine may not
	// import alaya): session, execution, agent and — R1 — the memory realm
	// its writes land in. The alaya key, when a caller sets it, overlays.
	if run, ok := domain.RunScopeFrom(ctx); ok {
		overlayHost(&host, domain.AlayaHostContext{SessionID: run.SessionID, ExecutionID: run.ExecutionID, AgentID: run.Agent, Realm: run.Realm})
	}
	if stamped, ok := ctx.Value(HostContextKey{}).(domain.AlayaHostContext); ok {
		overlayHost(&host, stamped)
	}
	out, err := t.sys.Dispatch(ctx, t.def.Name, json.RawMessage(argsJSON), host)
	if err != nil {
		return domain.Result{Err: err}
	}
	return domain.Result{Output: string(out)}
}

// descriptionOf pulls the schema's description for the tool Def.
func descriptionOf(schema map[string]any) string {
	if d, ok := schema["description"].(string); ok {
		return d
	}
	return ""
}

// Capabilities is the memory system's own account of its tools, for the
// planes to derive their rosters from (15): memory and knowledge, each
// tool describing itself (the model-facing text fields left in 38d).
func (s *System) Capabilities(fallback domain.AlayaHostContext) []domain.Capability {
	prov := s.ToolProvider(fallback)
	planes := []string{domain.PlaneResearch, domain.PlaneChat}
	return []domain.Capability{
		{
			Name: "memory", Provider: prov, Planes: planes,
			Policies: []string{"local-only-write"},
		},
		{
			Name: "knowledge", Provider: prov, Planes: planes,
			Policies: []string{"local-only-write"},
		},
	}
}

// overlayHost copies the non-empty fields of a stamped context onto the host.
func overlayHost(host *domain.AlayaHostContext, stamped domain.AlayaHostContext) {
	if stamped.Source != "" {
		host.Source = stamped.Source
	}
	if stamped.SessionID != "" {
		host.SessionID = stamped.SessionID
	}
	if stamped.ExecutionID != "" {
		host.ExecutionID = stamped.ExecutionID
	}
	if stamped.AgentID != "" {
		host.AgentID = stamped.AgentID
	}
	if stamped.Realm != "" {
		host.Realm = stamped.Realm
	}
	if stamped.MessageSeq != nil {
		host.MessageSeq = stamped.MessageSeq
	}
}
