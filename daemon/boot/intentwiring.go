package boot

// The intent middleware's composition (intent-analyst-agent S1): the
// wrapped engine every root goal run goes through — router → the
// intent-analyst agent's decision (execution row, events, token
// accounting, model-derived limits) → composed prompt + step budget.
// Children/chat/Resume pass through; disabled by config → the plain
// engine. Extracted from main.go (LOC budget).

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"zbot/shard/engine/compaction"
	"zbot/shard/engine/config"
	"zbot/shard/engine/intent"
	"zbot/shard/engine/intentpiece"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/resourceindex"
	zbotstore "zbot/shard/engine/store"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// wireIntentMiddleware returns the engine goal runs use.
// intentDeps is what the intent recipe needs from the composition root
// that is not itself a piece. The registry, memory and engine arrive as
// live values read through the plate (intentpiece.Live), not from here.
type intentDeps struct {
	kit            *engineKit
	cfg            config.Config
	db             *zbotstore.Store
	bus            *eventbus.Bus
	provStore      *providers.Store
	catalog        *providers.Catalog
	wardVault      domain.WardVault // nil without a provider: no ward index, no ward step in the prompt
	resIndex       *resourceindex.Indexer
	composePersona func() (string, error)
	configDir      string
	ctx            context.Context
}

// intentRecipe is the intent piece's Configure: it builds the engine goal
// runs use — ALWAYS the wrapper (a disabled kill-switch still emits
// analysis_bypassed and keeps the ward orchestrator model; analysis is the
// only thing it turns off). The registry, memory and engine are the live
// providers the piece read through its committed view. This is wiring, so
// it lives here in the composition root; intentpiece owns the lifecycle.
func intentRecipe(live intentpiece.Live, d intentDeps) (*intent.Wrapper, func(), error) {
	cfg, reg, db, bus, eng, alayaSys, provStore, catalog, wardVault, composePersona, configDir, ctx :=
		d.cfg, live.Registry, d.db, d.bus, live.Engine, live.Memory, d.provStore, d.catalog, d.wardVault, d.composePersona, d.configDir, d.ctx
	// The slot carries the seam; the concrete engine is the composition
	// root's business, asserted here once (18). The wrapper takes the seam.
	validateModel := modelrouting.PreferredModelValidator(catalog, provStore, cfg.Providers)
	if d.kit.setModelValidator != nil {
		d.kit.setModelValidator(validateModel)
	}
	wrapper := &intent.Wrapper{
		Engine: eng,
		Analyzer: &intent.Analyzer{
			Completer: llmCaller{provStore, providers.NewChatClient()},
			Snapshot:  reg.Snapshot,
		},
		Snapshot: reg.Snapshot,
		// Skills on demand (engine-adk-spine D3): names in the prompt and
		// bodies through the engine's skill tool — only on the ADK spine;
		// the legacy loop (and skills.injection: bodies) keeps full bodies.
		ProgressiveSkills: d.kit.progressiveSkills,
		Wards:             wardIndex(ctx, wardVault, d.kit),
		RecallFn: func(ctx context.Context, goal string) ([]string, []string) {
			// Memory: fused recall minus resource-index records.
			page, err := alayaSys.Recall(ctx, domain.RecallRequest{Query: goal, Limit: 8}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
			if err != nil {
				return nil, nil
			}
			var memory []string
			for _, h := range page.Items {
				if h.Record.Kind.IsResourceKind() {
					continue
				}
				memory = append(memory, h.Record.Content)
			}
			// Knowledge: the same fused recall's GRAPH-lane hits —
			// both alaya domains in one query, attributed by lane
			// (graph hits are knowledge-graph contributions).
			var knowledge []string
			for _, h := range page.Items {
				if h.Record.Kind.IsResourceKind() {
					continue
				}
				for _, lane := range h.Lanes {
					if lane == domain.LaneGraph {
						knowledge = append(knowledge, h.Record.Content)
						break
					}
				}
			}
			// Graph-lane hits double as memory: drop them there.
			kset := map[string]bool{}
			for _, k := range knowledge {
				kset[k] = true
			}
			memOnly := memory[:0]
			for _, m := range memory {
				if !kset[m] {
					memOnly = append(memOnly, m)
				}
			}
			return memOnly, knowledge
		},
		Cfg: intent.Config{
			Enabled: cfg.Intent.On(),
			ModelCatalog: func() []intent.CatalogEntry {
				return modelrouting.IntentModelCatalog(catalog, provStore, cfg.Providers)
			},
			ValidateModelProposal: validateModel,
			LocalOnly:             modelrouting.WardLocalOnly(wardVault, db, d.kit.activeWardName),
			ModelIsLocal:          modelrouting.ModelIsLocal(catalog, provStore),
			BindModel:             modelrouting.BindRoutingModel(catalog, provStore),
			ExecutionBudget:       modelrouting.ExecutionDefaults(cfg.Execution),
			// Per-ward orchestrator: a bound ward's model override
			// runs the hosted session — and, when a ward orchestrates,
			// wins the analysis model (operator decision).
			OrchestratorModel: modelrouting.WardOrchestratorModel(wardVault, db),
			// Auto-title untitled research sessions from the first
			// analysis (never overwrites a user title).
			TitleSession: func(sessionID, title string) {
				if _, err := db.SetSessionTitleIfUntitled(sessionID, title); err != nil {
					log.Printf("zbotd: session %s auto-title failed: %v", sessionID, err)
				}
			},
			// Model precedence (after the ward): the Settings card's
			// intent-analysis.json, the agent spec, config.yaml, the run.
			Settings:       func() config.IntentSettings { return config.ReadIntentSettings(configDir) },
			AnalysisModel:  cfg.Intent.Model,
			ComposePersona: composePersona,
			// The model's own limits, through the one resolution chain (file →
			// Ollama's report → the bound catalog → the residual table → the
			// cross-vendor minimum → the 128K default).
			Window:       analysisWindow(provStore, catalog),
			EffortLevels: analysisEffortLevels(catalog),
			OutputLimit:  analysisOutputLimit(catalog),
			// The intent-analyst's dedicated execution row: opened before
			// the decision, closed with its status + token usage.
			BeginAnalysis: func(sessionID, goal, model string) string {
				id, err := db.CreateAnalysisExecution(sessionID, registry.SystemAgentIntentAnalyst, goal)
				if err != nil {
					log.Printf("zbotd: analysis execution row for %s failed: %v", sessionID, err)
					return ""
				}
				return id
			},
			FinishAnalysis: func(execID, status, errMsg string, tokensIn, tokensOut int64) {
				if err := db.FinishExecution(execID, status, errMsg, tokensIn, tokensOut); err != nil {
					log.Printf("zbotd: analysis execution %s finish failed: %v", execID, err)
				}
			},
			// Attempted-durable-first, the engine's own posture: the
			// stored payload carries text AND the typed analysis (the
			// SSE replay reads both).
			Emit: func(ev domain.TimelineEvent) {
				// The durable row carries the attribution too (agent in the
				// payload, execution on the row) — a replayed analysis is
				// as attributed as the live one.
				payload, _ := json.Marshal(map[string]any{
					"text":            ev.Text,
					"agent":           ev.Agent,
					"intent_analysis": ev.IntentAnalysis,
				})
				_ = db.AppendEvent(zbotstore.Event{ //nolint:errcheck // attempted-durable-first (F-15 posture)
					ID: ev.ID, SessionID: ev.SessionID, ExecutionID: ev.ExecutionID, Kind: string(ev.Kind), Payload: string(payload),
				})
				_ = bus.Publish(context.WithoutCancel(ctx), ev) //nolint:errcheck // fire-and-forget emit (F-15)
			},
			PrepareResearchIntent: func(sessionID, goal string) (bool, bool, string, *domain.IntentAnalysisPayload, error) {
				out, err := db.PrepareResearchIntent(sessionID, goal)
				return out.Research, out.Owner, out.Goal, out.Analysis, err
			},
			AbortResearchStart: func(sessionID, goal string, owner bool) {
				if owner {
					if err := db.DiscardUnstartedResearchClaim(sessionID, goal); err != nil {
						log.Printf("zbotd: discard unstarted research intent: %v", err)
					}
				}
				if err := db.AbandonExecution("exec-root-"+sessionID, "interrupted: the run could not start"); err != nil {
					log.Printf("zbotd: abandon unstarted research: %v", err)
				}
			},
			CommitOriginalAnalysis: func(goal string, ev domain.TimelineEvent) error {
				if err := db.AppendResearchAnalysis(goal, ev); err != nil {
					return err
				}
				_ = bus.Publish(context.WithoutCancel(ctx), ev) //nolint:errcheck // fire-and-forget emit after durable commit
				return nil
			},
			RecallResources: func(ctx context.Context, goal string) intent.Resources {
				hits, err := d.resIndex.Relevant(ctx, goal, 12)
				if err != nil {
					return intent.Resources{} // listing fallback inside the wrapper
				}
				res := intent.Resources{}
				for _, h := range hits {
					switch h.Kind {
					case resourceindex.KindSkill:
						res.Skills = append(res.Skills, h.Line())
					case resourceindex.KindAgent:
						res.Agents = append(res.Agents, h.Line())
					case resourceindex.KindMCP:
						res.MCPs = append(res.MCPs, h.Line())
					}
				}
				return res
			},
			KnownMCPs: func(name string) bool {
				known, err := d.resIndex.KnownMCP(ctx, name)
				return err == nil && known
			},
		},
	}
	// Nothing this recipe starts outlives the wrapper: the resource
	// indexer's worker is the root's and is stopped at shutdown, so the
	// recipe has no undo of its own.
	return wrapper, nil, nil
}

// CompleteCapped implements compaction.CappedCompleter: a completion with a
// hard generation cap whose stop reason is reported, so the compaction
// policy can refuse a summary that was cut off at the cap.
func (l llmCaller) CompleteCapped(ctx context.Context, provider, model, system, user string, maxTokens int) (string, compaction.StopReason, error) {
	s, _, reason, err := l.completeReportingStop(ctx, provider, model, system, user, map[string]any{"max_tokens": maxTokens})
	return s, reason, err
}

func (l llmCaller) completeReportingStop(ctx context.Context, provider, model, system, user string, extra map[string]any) (string, intent.Usage, compaction.StopReason, error) {
	p, token, err := l.store.ResolvedLookup(ctx, provider)
	if err != nil {
		return "", intent.Usage{}, "", fmt.Errorf("resolve provider %s: %w", provider, err)
	}
	messages := []providers.ChatMessage{{Role: "system", Content: system}, {Role: "user", Content: user}}
	resp, err := l.client.ChatCompletionWithBody(ctx, p, model, token, messages, nil, extra)
	if err != nil {
		return "", intent.Usage{}, "", err
	}
	return resp.Message.Content, intent.Usage{PromptTokens: resp.Usage.PromptTokens, CompletionTokens: resp.Usage.CompletionTokens}, compaction.ClassifyStop(resp.FinishReason), nil
}

// wardIndex is the intent wrapper's ward roster source, or nil when no
// vault is bound — nil, not an empty func: the wrapper keys its ward
// step on a nil index (05, reviewer P2-11).
// wardIndex is the ward listing for the intent prompt — nil for an engine
// that hosts no wards (the hand build until 20): a prompt step commanding
// tools the run does not offer is the "unknown tool" failure (14).
func wardIndex(ctx context.Context, vault domain.WardVault, kit *engineKit) intent.WardIndex {
	if kit == nil || kit.ensureWard == nil {
		return nil
	}
	return wardIndexFor(ctx, vault)
}

func wardIndexFor(ctx context.Context, vault domain.WardVault) intent.WardIndex {
	if vault == nil {
		return nil
	}
	return func() []intent.WardInfo {
		infos, err := vault.Index(ctx)
		if err != nil {
			return nil
		}
		out := make([]intent.WardInfo, len(infos))
		for i, wi := range infos {
			out[i] = intent.WardInfo{Name: wi.Name, Scope: wi.CanonicalTitle}
		}
		return out
	}
}
