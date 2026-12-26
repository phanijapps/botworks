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
	if stamped, ok := ctx.Value(HostContextKey{}).(domain.AlayaHostContext); ok {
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
// planes to derive rosters and prompts from (15): memory and knowledge,
// each with the guidance the model reads. The text moved here from the
// prompt seed file, which had listed these tools by hand while the chat
// plane withheld them — "unknown tool memory_remember".
func (s *System) Capabilities(fallback domain.AlayaHostContext) []domain.Capability {
	prov := s.ToolProvider(fallback)
	planes := []string{domain.PlaneResearch, domain.PlaneChat}
	return []domain.Capability{
		{
			Name: "memory", Title: "memory (alaya)", Provider: prov, Planes: planes,
			Prompt: "What you store here outlives the session. Recall before you research a topic you may have seen; store only what matters later.",
			Descriptions: map[string]string{
				ToolRemember: "store a durable fact. Use only for knowledge that matters across sessions; do not store ephemeral values.",
				ToolRecall:   "find prior knowledge by query — a ranked hybrid search over memory records.",
				ToolRevise:   "correct a memory: replace one active record (the only retirement path).",
				ToolHistory:  "inspect a memory's change history.",
			},
			Policies: []string{"local-only-write"},
		},
		{
			Name: "knowledge", Title: "knowledge graph", Provider: prov, Planes: planes,
			Prompt: "The knowledge graph — people, projects, tools and the typed links between them.",
			Descriptions: map[string]string{
				ToolConnect:      "record one typed, directed relationship between two entities; idempotent.",
				ToolFindEntities: "find entities by name, alias or type.",
				ToolSchema:       "explain the ontology — the registry's types, read-only.",
				ToolAbout:        "read one entity's dossier: aliases, referencing records, its neighborhood.",
			},
			Policies: []string{"local-only-write"},
		},
	}
}
