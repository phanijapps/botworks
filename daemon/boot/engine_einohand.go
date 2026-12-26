package boot

// The engine's wiring (23; the one engine since 30): einohand, mounted on
// the seam with the inputs it takes. Ward hosting is its own (session
// hosts, 20); the routes that depended on the retired engine (evidence
// review, synthesis retry) answer unavailable.

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"zbot/daemon/chat"
	"zbot/engine/einohand"
	"zbot/engine/einohand/lib/hooks"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/shellroute"
	"zbot/engine/einohand/lib/sysprompt"
	handskills "zbot/engine/einohand/skills"
	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// mountEngine constructs einohand, publishes it on the seam slot from the
// root scope (it has no piece of its own: nothing to withdraw at
// shutdown), and fills the kit with what this build has.
func (m *mounts) mountEngine(ctx context.Context, in engineMountInputs, kit *engineKit) error {
	shellroute.Detect() // Resolve local interpreters once per daemon start.
	kit.catalog = restoreCatalog(in.db, in.provStore)
	kit.budget = modelrouting.ModelInputBudget(in.provStore, kit.catalog)
	// Session hosts (20): the shell is the default path — a plain command
	// runs in the session's run directory, a ward is a place entered with
	// `karta ward use`; each run's capabilities are the research plane's
	// plus the session host's (the ward tools and the shell). The hosts
	// bind the session on every enter, so the shared binder has nothing to add.
	hosts := newWardHosts(in.wardProvider, in.db, in.bus, in.paths.Home)
	kit.ensureWard = hosts.ensure
	kit.activeWardName = hosts.active
	kit.activeWardView = hosts.view
	kit.runDir = hosts.runDir
	kit.dropWard, kit.evictWard = hosts.drop, hosts.evict
	// A budget the router cannot resolve must not become "no guard" (the
	// router's own rule: never a silent clamp): einohand gets a ceiling no
	// request fits, so the run fails before the model is called — said once.
	var budgetOnce sync.Map
	unresolvable := func(providerName, modelID string) {
		if _, seen := budgetOnce.LoadOrStore(providerName+"/"+modelID, true); !seen {
			log.Printf("einohand: no input budget for %s/%s: runs on it will be refused", providerName, modelID)
		}
	}
	var wardVault domain.WardVault
	if in.wardProvider != nil {
		wardVault = in.wardProvider.Vault()
	}
	wardFiles, _ := wardVault.(domain.WardRuntimeFiles)
	var rootPrep *einohand.RootPrep
	if in.renderKind != nil {
		rootPrep = &einohand.RootPrep{
			ExecutionBudget:       modelrouting.ExecutionDefaults(in.cfg.Execution),
			LocalOnly:             modelrouting.WardLocalOnly(wardVault, in.db, kit.activeWardName),
			WardLocalOnly:         wardLocalOnlyFor(wardVault),
			WardOrchestratorModel: wardOrchestratorFor(wardVault),
			OrchestratorModel:     modelrouting.WardOrchestratorModel(wardVault, in.db),
			ModelIsLocal:          modelrouting.ModelIsLocal(kit.catalog, in.provStore),
			BindModel:             modelrouting.BindRoutingModel(kit.catalog, in.provStore),
			EnsureWard:            ensureWardFor(wardVault, kit.ensureWard),
			WardFiles:             wardFiles,
			RenderKind:            in.renderKind,
			PinKind:               in.pinKind,
			Recall:                alayaRecallFn(in.alayaSys),
			MCPServers: func() []sysprompt.MCPServer {
				return mcpServerLines(in.reg.Snapshot(), in.caps)
			},
			TitleSession: func(sessionID, title string) {
				if _, err := in.db.SetSessionTitleIfUntitled(sessionID, title); err != nil {
					log.Printf("zbotd: session %s auto-title failed: %v", sessionID, err)
				}
			},
			PrepareResearchIntent: func(sessionID, goal string) (bool, bool, string, *domain.IntentAnalysisPayload, error) {
				out, err := in.db.PrepareResearchIntent(sessionID, goal)
				return out.Research, out.Owner, out.Goal, out.Analysis, err
			},
			AbortResearchStart: func(sessionID, goal string, owner bool) {
				if owner {
					if err := in.db.DiscardUnstartedResearchClaim(sessionID, goal); err != nil {
						log.Printf("zbotd: discard unstarted research intent: %v", err)
					}
				}
				if err := in.db.AbandonExecution("exec-root-"+sessionID, "interrupted: the run could not start"); err != nil {
					log.Printf("zbotd: abandon unstarted research: %v", err)
				}
			},
		}
	}
	var onCompletion func(string, string, time.Time) error
	if wardFiles != nil {
		onCompletion = func(sessionID, outcome string, completedAt time.Time) error {
			session, err := in.db.Session(sessionID)
			if err != nil || session == nil {
				return err
			}
			ward := kit.activeWardName(sessionID)
			if ward == "" {
				ward = session.Ward
			}
			if ward == "" {
				return nil
			}
			return wardFiles.RecordWardCompletion(ward, session.ID, session.Title, outcome, completedAt)
		}
	}
	attachmentHome, err := os.Stat(in.paths.Home)
	if err != nil {
		return fmt.Errorf("identify the chat attachment home: %w", err)
	}
	einohand.ReapChatAttachmentCopies(in.paths.Home, attachmentHome)
	kit.clearAttachmentCopies = func(sessionID string) {
		einohand.ClearChatAttachmentCopies(hosts.runDir(sessionID), attachmentHome)
	}
	eng := einohand.New(einohand.Deps{Artifacts: in.artifacts,
		ConnectorAction:  in.connectorAction,
		ConnectorCatalog: in.connectorCatalog,
		Components:       in.components,
		WardRunCompleted: onCompletion,
		Providers:        in.provStore,
		ModelCatalog:     kit.catalog,
		Store:            in.db,
		Bus:              in.bus,
		// the research plane, read per run: builtins never (einohand's
		// rule), memory and knowledge through it, the live MCP executor's
		// tools once the tool plane has mounted
		Tools:            in.caps.ProviderFor(domain.PlaneResearch),
		ToolsForSession:  hosts.toolsFor(in.caps),
		RunDir:           hosts.runDir,
		AttachmentHome:   attachmentHome,
		SkillsForSession: in.skillRows,
		SkillRootsFor:    skillRootsDep(in, kit), // goal runs load under the chat plane's roots (S6)
		WardHost:         hosts.host,
		Snapshot:         in.reg.Snapshot,
		Hooks:            &hooks.Runner{Snapshot: in.reg.Snapshot},
		ContextPolicyFor: in.contextPolicies,
		Delegation:       einohand.Delegation{MaxDepth: in.delegation.MaxDepth, MaxChildren: in.delegation.MaxParallelChildren},
		RunPrep:          rootPrep,
		InputBudget: func(providerName, modelID string) int {
			n, err := kit.budget(providerName, modelID)
			if err != nil {
				unresolvable(providerName, modelID)
				return 1 // fail closed: every request exceeds a one-byte ceiling
			}
			return n
		},
	})
	if err := m.publishEngine(eng); err != nil {
		return err
	}
	// ward hosting is the session hosts' (20, above); with no ward
	// provider (the bare daemon) a session's ward stays bound in the store
	// and its runs proceed unhosted — a valid state (05)
	// 24: Quick Chat gets the one tool too — the same parser, verb table and
	// hooks as research, over the chat plane's guarded capabilities.
	kit.defaultSteps = einohand.DefaultMaxSteps
	kit.chatCard = func(host domain.WardHost, sessionID string) (domain.Tool, chat.ExchangeCard) {
		var dir string
		if host != nil {
			dir = hosts.runDir(sessionID)
		}
		card := einohand.NewQuickChatSurface(in.db, host, dir, attachmentHome)
		return card.Tool(), card
	}
	kit.chatTools = func(typed []domain.Tool, sessionID string, host domain.WardHost) []domain.Tool {
		tools := append(append([]domain.Tool(nil), typed...), quickChatSkillTools(in.paths.Home, in.reg, host, sessionID)...)
		return einohand.NewCommandTools(einohand.CommandToolOptions{
			Artifacts: in.artifacts, WardHost: func(string) domain.WardHost { return host }, Tools: staticProvider{tools}, Hooks: &hooks.Runner{Snapshot: in.reg.Snapshot},
			Store: in.db, Bus: in.bus, SessionID: sessionID, RunDir: hosts.runDir, AttachmentHome: attachmentHome,
			Description: "Run a bash command (bash -lc) in this chat's working directory (its ward's, or the chat's run " +
				"directory when no ward is entered — `karta ward list` / `karta ward use NAME`); output is bounded and the " +
				"full text is kept: print what you need. Use one direct karta command per call. Quote literal punctuation. Use separate calls instead of redirection, pipes or chaining. " +
				"`karta help` lists what this chat may use and `karta help VERB` a verb's arguments — for example " +
				"`karta memory recall \"the auth decision\"` or `karta memory remember --json {\"observations\":[{\"kind\":\"fact\",\"content\":\"…\"}]}`. " +
				"Use `karta skill search QUERY` to find instructions for tasks, or `karta skill list` to list skills; load one with `karta skill load NAME`; read a file it points at with `karta skill read NAME PATH`. " +
				"(Inside a script, `karta` is not reachable from this chat yet.)",
		})
	}
	// A picked skill (S2a): admitted as the verb admits a load, over the same
	// rows and roots, and reviewed by the same hooks, before anything is
	// stored. A refusal is typed; a hook's decision is the Timeline's.
	kit.chatPick = func(ctx context.Context, sessionID, name, hash string) (*handskills.PreparedPick, error) {
		pick, err := handskills.PreparePick(in.skillRows(sessionID), skillRootsFor(in.paths.Home, in.reg, func() *domain.WardView { return kit.activeWardView(sessionID) }), name, hash)
		if err != nil {
			return nil, &chat.SkillRefusal{Reason: err.Error()}
		}
		if err := reviewPick(ctx, in.db, in.bus, sessionID, &hooks.Runner{Snapshot: in.reg.Snapshot}, pick); err != nil {
			return nil, err
		}
		return pick, nil
	}
	return nil
}

// skillRootsDep is the engine's per-session skill roots (S6): the chat
// plane's, with the session's ward asked at admission — a ward entered or
// left mid-run is honoured.
func skillRootsDep(in engineMountInputs, kit *engineKit) func(sessionID string) handskills.LoadRoots {
	return func(sessionID string) handskills.LoadRoots {
		return skillRootsFor(in.paths.Home, in.reg, func() *domain.WardView { return kit.activeWardView(sessionID) })
	}
}

// publishEngine puts the engine on the seam slot from the root scope — it
// has no piece (nothing to withdraw at shutdown), so it publishes itself
// here, once, for the daemon's lifetime.
func (m *mounts) publishEngine(eng domain.AgentEngine) error {
	if _, err := m.engine.Provide(m.plate.Root(), eng); err != nil {
		return fmt.Errorf("publish engine on the seam: %w", err)
	}
	return nil
}

// staticProvider fixes a tool set as a provider.
type staticProvider struct{ tools []domain.Tool }

func (p staticProvider) Tools() []domain.Tool { return p.tools }

func ensureWardFor(vault domain.WardVault, fn func(context.Context, string, string) error) func(context.Context, string, string) error {
	if vault == nil {
		return nil
	}
	return fn
}

func wardLocalOnlyFor(vault domain.WardVault) func(string) (bool, error) {
	if vault == nil {
		return nil
	}
	return vault.LocalOnlyWard
}

func wardOrchestratorFor(vault domain.WardVault) func(string) string {
	if vault == nil {
		return nil
	}
	return vault.OrchestratorModel
}

// Bound the agent's escaped evidence independently of Quick Chat's budget.
const agentRecallBytes = 6000

// alayaRecallFn is the root run's recall: the run's ward decides the
// realms it may read (domain.ScopesForWard — the user's model, the shared
// knowledge and its own ward's; never another ward's, never legacy — R1).
func alayaRecallFn(alayaSys *alaya.System) func(ctx context.Context, ward, goal string, limit int) (sysprompt.PreparedRecall, error) {
	if alayaSys == nil {
		return nil
	}
	return func(ctx context.Context, ward, goal string, limit int) (sysprompt.PreparedRecall, error) {
		if limit <= 0 {
			limit = 8
		}
		scopes := domain.ScopesForWard(ward)
		page, err := alayaSys.Recall(ctx, domain.RecallRequest{Query: goal, Limit: limit, Scopes: scopes}, domain.AlayaHostContext{Source: domain.SourceAgent, AgentID: "root"})
		if err != nil {
			return sysprompt.PreparedRecall{}, err
		}
		return sysprompt.PrepareRecall(page.Items, domain.ResolveScopes(scopes), agentRecallBytes), nil
	}
}
