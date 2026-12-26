// Package boot is Karta's composition recipe: resolve the home, strictly
// load config.yaml, compose every shard and the daemon over the plate,
// and serve the contract on the configured loopback address — with or
// without the product's ward vault. Wiring only; behavior lives in the
// shards + daemon. Two mains call it (zbotd, agent-jk).
package boot

import (
	"io/fs"
	"path/filepath"
	"strings"
	"zbot/engine/einohand/lib/surface"

	"github.com/google/uuid"

	"zbot/daemon/artifacts"
	"zbot/daemon/speech"
	"zbot/daemon/warddelete"

	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"zbot/shard/memory/distiller"
	"zbot/zh/domain"

	"zbot/daemon/chat"
	"zbot/daemon/connectorworker"
	"zbot/daemon/mcpprobe"
	"zbot/daemon/scheduler"
	"zbot/daemon/server"
	"zbot/daemon/skillhub"
	"zbot/engine/einohand/lib/compaction"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/modelaccounts"
	"zbot/engine/einohand/lib/modelrouting"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/zh/eventbus"

	"zbot/engine/einohand/lib/resourceindex"
	"zbot/engine/einohand/lib/sysprompt"
)

// version is stamped via -ldflags "-X zbot/daemon/boot.version=..." in
// releases (no Taskfile task does yet).
var version = "dev"

// Config is what a product gives the recipe: where its home is, whether
// it has wards (nil provider = the ward seams stay unbound — 07's
// daemon), an optional embedded UI, and the binary's name for logs.
type Config struct {
	desktopConnectorTicket string
	connectorRecovery      bool
	Name                   string
	Home                   string
	// Wards, when set, builds the product's ward provider once the home is
	// resolved and the config loaded (the vault root is a config key) —
	// nil = no ward seams bound (07's daemon).
	Wards func(ctx context.Context, home string, cfg config.Config) (domain.WardProvider, error)
	UI    fs.FS
}

// Run is the recipe: bootstrap the home, compose every shard and the
// daemon over the plate, serve until the context ends. cfg.Wards decides
// whether the ward seams are bound (08): nil = exactly 07's daemon.
func Run(ctx context.Context, prod Config, homeFlag, seedPath string) error {
	// A cancellable child: SIGTERM cancels the parent, the admin shutdown
	// cancels this one — the scheduler, the distiller and the watcher see
	// the same cancellation either way.
	ctx, runCancel := context.WithCancel(ctx)
	defer runCancel()
	home, err := config.ResolveHome(homeFlag)
	if err != nil {
		return fmt.Errorf("resolve home: %w", err)
	}
	ownership, err := lockDaemonHome(home)
	if err != nil {
		return err
	}
	defer func() { _ = ownership.Close() }()
	paths := config.NewPaths(home)
	if err := config.Bootstrap(ctx, paths); err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	cfg, err := config.Load(paths)
	if err != nil {
		return err // Load errors already name config.yaml and the detail.
	}
	// A home that still names a retired key hears it once; the keys are
	// parsed, never read: `engine`/`engine_loop` (30), `intent_analysis`
	// and `skills.injection` (38d — no pre-run analyst; skill rows, never
	// bodies).
	retiredKeysNotice(cfg.RetiredConfigKeys(), func(format string, args ...any) { log.Printf("%s: "+format, append([]any{prod.Name}, args...)...) })
	retiredAnalystSeedNotice(paths.AgentsDir, func(format string, args ...any) { log.Printf("%s: "+format, append([]any{prod.Name}, args...)...) })
	// The prompt kinds are validated before anything else is wired: a
	// broken kind must keep a broken install from starting (27).
	if err := sysprompt.Validate(sysprompt.KindsDir(paths.ConfigDir("prompts")), sysprompt.KindQuickChat, sysprompt.KindResearch); err != nil {
		return err
	}

	// The provider store merges config.yaml entries with the managed
	// config/providers/ directory and watches it for external changes.
	// Close is deferred IMMEDIATELY: every later early-return (vault
	// bootstrap, engine wiring, listen) must still stop the watcher.
	// Read the registration manifest under the home lock before loading
	// generic providers, so even disabled accounts reserve their names.
	accountSecrets, err := providers.NewModelAccountKeyringStore(home)
	if err != nil {
		return err
	}
	accounts, err := modelaccounts.Open(paths, accountSecrets)
	if err != nil {
		return fmt.Errorf("model accounts: %w", err)
	}
	recoveryCtx, recoveryCancel := context.WithTimeout(ctx, 5*time.Second)
	if err := accounts.Recover(recoveryCtx); err != nil {
		log.Printf("%s: model account credential cleanup remains pending", prod.Name)
	}
	if err := accounts.RecoverDisconnects(recoveryCtx); err != nil {
		log.Printf("%s: interrupted account disconnect remains disabled", prod.Name)
	}
	recoveryCancel()
	provStore, err := providers.NewStore(paths, cfg, providers.NewKeyringStore(home), accounts.ReservedProviderNames()...)
	if err != nil {
		return fmt.Errorf("providers: %w", err)
	}
	noteLegacyLimitsHeader(paths, log.Printf)
	defer provStore.Close() // stops the providers watcher on any exit path

	// Skill marketplace plane: pinned skills.sh index, GitHub fetcher,
	// staged-import capabilities (startup reclaims orphaned stages).
	skillStore, err := skillhub.NewStore(paths.DataDir + "/../tmp/skill-import")
	if err != nil {
		return fmt.Errorf("skill staging: %w", err)
	}

	// Control-plane registry, mounted as a compose piece (the mount list is
	// the one front door — see mount.go). Load errors are logged by the
	// piece; the registry isolates bad files and loads what it can.
	sharedRoot, sharedEnabled, err := config.SharedSkillSource(home)
	if err != nil {
		log.Printf("%s: shared skills disabled: %v", prod.Name, err)
	}
	dirs := registry.Dirs{
		Prompts:      paths.ConfigDir("prompts"),
		Agents:       paths.AgentsDir,
		Skills:       paths.SkillsDir,
		SharedSkills: sharedRoot, SharedSkillsEnabled: sharedEnabled,
		Hooks:      paths.HooksDir,
		MCPs:       paths.ConfigDir("mcps"),
		Schedules:  paths.ConfigDir("schedules"),
		ConfigFile: paths.ConfigFile,
	}
	mounted, err := mountAll(ctx, dirs, log.Default())
	if err != nil {
		return err
	}
	defer func() {
		shutCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := mounted.Shutdown(shutCtx); err != nil {
			log.Printf("%s: shutdown: %v", prod.Name, err)
		}
	}()
	reg := mounted.getRegistry()

	db, err := zbotstore.Open(paths.DataDir + "/zbot.db")
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}
	defer func() { _ = db.Close() }()
	// Stamp this daemon lifetime, then close any run still marked running
	// from a PREVIOUS lifetime: its process is gone and will never write a
	// terminal status (a restart mid-call orphans it). Own-lifetime runs
	// are untouched — the stamp is what tells them apart.
	zbotstore.SetDaemonID(zbotstore.DaemonID(uuid.NewString()))
	if _, err := db.SweepOrphans("interrupted: the daemon restarted while this run was in flight"); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := db.RepairCompletedChatExchanges(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	bus := eventbus.New()
	// the children the sweep just closed get their completion on the record, once (40b)
	if err := closeDelegationRecords(ctx, db, bus); err != nil {
		return fmt.Errorf("delegation records: %w", err)
	}

	// Memory is a compose piece; the process-level facts it needs (the
	// LadybugDB extension directory, the one-time data-directory rename,
	// the fresh-home check for --seed-memory) are resolved in mount.go
	// next to the piece, because a piece must not mutate state it cannot undo.
	memReq, alayaDir, err := resolveMemoryRequest(cfg, paths.DataDir, bus, seedPath != "")
	if err != nil {
		return err
	}
	if err := mounted.mountMemory(ctx, memReq); err != nil {
		return err
	}
	alayaSys := mounted.getMemory()
	if seedPath != "" { // the conformance fixture's memory seed, then exit (memory-browse)
		if err := seedMemory(ctx, alayaSys, alayaDir, seedPath); err != nil {
			return err
		}
		log.Printf("%s: --seed-memory: seeded %s from %s", prod.Name, alayaDir, seedPath)
		return nil
	}
	// Agent tool plane: NOT built here. The pieces published their
	// capabilities into the plate's registry (15 — the tools shard its
	// builtins and live MCP roster at its mount, the memory piece its
	// memory and knowledge tools at its); the ward host's account is the
	// product's, relayed below. The engine's base provider is the
	// registry's research plane, read live.

	// Recall settings are applied inside the memory piece's On, atomically
	// with the open: nothing downstream can observe a half-configured system.

	// The embeddings producer is a compose piece (Needs memory): a chain of
	// preconditions — warm model cache, provisioned ONNX runtime, embedder
	// init, a smoke embedding — that never downloads. An unprovisioned
	// machine yields an ACTIVE piece publishing "off" with a reason code;
	// the health surface reports it (memoryStatusProvider, a server adapter
	// that stays here like alayaReader). Off drains the worker.
	embedOut, err := mounted.mountEmbeddings(ctx, cfg.Alaya.Embedding.Model, home, log.Printf)
	if err != nil {
		return err
	}
	embedStatus := mounted.getEmbeddings(embedOut)

	if alayaSys != nil { // the memory store's once-per-boot reconciliations (knowledge-graph R1, B4, C2)
		alayaMaintenance(ctx, alayaSys, db, prod.Name)
	}

	// Quick chat's BASE plane is EMPTY: the planes mount per exchange in
	// wireChatToolPlane below, from the capability registry — the memory
	// and knowledge tools (15: a model told it can remember can) and MCP;
	// the builtins stay off the lean surface (operator direction, now the
	// builtin capability's own declaration); recall rides the quick_chat
	// kind's <context> section (27).
	chatSvc := chat.NewStoreBacked(db, provStore, providers.NewChatClient(), emptyProvider{}, bus, nil)

	// Wards are a PRODUCT concern (06, Decision 3): the vault lives in
	// agent-jk, which calls this recipe with a provider. A nil provider
	// (zbotd) leaves every ward seam unbound — the routes are not mounted
	// (404), the restart recovery is skipped, nothing else changes.
	var wardProvider domain.WardProvider
	var wardVault domain.WardVault
	if prod.Wards != nil {
		if wardProvider, err = prod.Wards(ctx, home, cfg); err != nil {
			return err
		}
		if wardProvider != nil {
			wardVault = wardProvider.Vault()
			if wardVault != nil {
				// The one line an operator needs: WHICH vault this daemon
				// opened (rule 1: outside the home; bootstrap/migrate touch
				// it write-once) — never silent.
				log.Printf("%s: ward vault %s", prod.Name, wardVault.Root())
			}
		}
		if wardVault != nil {
			// Resume a ward deletion a previous daemon staged before a crash
			// (the one vault write the constitution gives the daemon) — WITH the
			// memory forget bound, as the live path binds it (R3): a crash between
			// the commit and the forget would otherwise leave the realm in alaya
			// forever, this recovery being the only thing that runs afterwards.
			recovery := warddelete.ForVault(db, wardVault)
			if alayaSys != nil {
				recovery.ForgetMemory = func(ctx context.Context, ward string) error {
					_, err := alayaSys.ForgetRealm(ctx, domain.RealmForWard(ward))
					return err
				}
			}
			if err := recovery.Recover(ctx); err != nil {
				return fmt.Errorf("ward deletion recovery: %w", err)
			}
			migrateWardInstructions(ctx, wardVault, reg.Snapshot())
			compileWardInstructions(ctx, wardVault, reg.Snapshot())
			// An agent edit in ~/.zbot/agents reaches its ward's compiled instructions.
			// Off the watcher's thread (it must not block); the snapshot is current here.
			reg.Subscribe(func(c registry.Change) {
				if c.Kind != registry.KindAgent {
					return
				}
				snap := reg.Snapshot()
				go compileWardInstructions(ctx, wardVault, snap)
			})
		}
	}

	// The product's ward host publishes its own capability (15): the
	// account of the ward tools is the product's — their provider and
	// planes (the text fields left in 38d) — and the root only relays it
	// into the registry. A daemon with no ward provider publishes none.
	if cp, ok := wardProvider.(domain.CapabilityPublisher); ok {
		for _, c := range cp.Capabilities() {
			mounted.caps.Publish(c)
		}
	}
	// Engine: a compose piece (the mount list is the one front door). The
	// recipe below — the ordered setters, the catalog and budget derived
	// mid-way — is WIRING and stays here, in the composition root; the
	// piece owns the engine's lifecycle. catalog and budget come back out
	// of the recipe for the consumers further down.
	kit := &engineKit{}
	componentCatalog := surface.OpenCatalog(paths.ConfigDir("ui-components"))
	// The skill index (34): written once at boot; a run's rows are read
	// fresh — the user's skills and the session's active ward's.
	if shadowed, err := writeSkillIndex(ctx, home, wardProvider, activeSharedSkillRoot(reg)); err != nil {
		return err
	} else if len(shadowed) > 0 {
		log.Printf("%s: skills: a user skill shadows %s (the user's is offered)", prod.Name, strings.Join(shadowed, ", "))
	}
	if !cfg.SystemPromptIsDefault() {
		log.Printf("zbotd: config.yaml: system_prompt: is retired — the selection was translated into %s once; edit the kinds", sysprompt.KindsDir(paths.ConfigDir("prompts")))
	}
	renderer := sysprompt.NewRenderer(sysprompt.KindsDir(paths.ConfigDir("prompts")), reg.Snapshot, sysprompt.Inputs{})
	semantic := newSemanticWriter(ctx, home, kit, provStore, cfg.Skills.SemanticModel, wardVault)
	skillRows := skillRowsFor(home, kit, semantic, func() string { return activeSharedSkillRoot(reg) }) // lazy: the engine assigns activeWardView in mountEngine, below
	contextPolicies := contextPoliciesFor(cfg.Compaction, compaction.KnownPolicies(), log.Printf)       // the one registry both planes ask (39)
	var actionLifecycle atomic.Pointer[connectorworker.Lifecycle]
	connectorAction, connectorCatalog := connectorRunCapabilities(cfg.Server.ConnectorAddress != "" || prod.desktopConnectorTicket != "", &actionLifecycle)
	artifactService, err := artifacts.New(home)
	if err != nil {
		return err
	}
	defer artifactService.Close()
	if err := mounted.mountEngine(ctx, engineMountInputs{artifacts: artifactService, connectorAction: connectorAction, connectorCatalog: connectorCatalog, components: componentCatalog, cfg: cfg, reg: reg, provStore: provStore, db: db, bus: bus, alayaSys: alayaSys, caps: mounted.caps, skillRows: skillRows, wardProvider: wardProvider, renderKind: renderer.Render, pinKind: renderer.Pin, paths: paths,
		contextPolicies: contextPolicies, delegation: cfg.Delegation}, kit); err != nil {
		return err
	}
	catalog := kit.catalog

	go semantic.Run(nil) // after the mount: the pick reads the catalog the mount restored
	wireCatalogReports(provStore, prod.Name)
	// Quick Chat: its kind is the exchange's one system message (the
	// recall rides inside as the context section).
	skillSuggest := newSkillSuggester(ctx, home, provStore.Lookup, prod.Name) // the operator's two decisions, read on every send (U2)
	wireLeanChat(chatSvc, alayaSys, renderer, skillRows, skillSuggest)
	// The context policy (39): the same clearing the engine applies, over the chat's messages.
	wireChatContextPolicy(chatSvc, kit, contextPolicies)

	// Resource index: registry snapshot + probed MCP tools → alaya
	// reserved kinds; reconciled on boot (the coalescing worker's
	// initial signal) and on every registry change.
	resIndex := &resourceindex.Indexer{
		Sys:  alayaSys,
		Host: domain.AlayaHostContext{Source: domain.SourceDistiller, AgentID: "resource-index"},
	}

	runEngine := mounted.getEngine()
	// The MCP retrieval plane is a compose piece; Off kills its server processes.
	mcpExec := mounted.mountTools(ctx, log.Printf)

	// Quick chat's tool plane (operator direction): ward read/write/
	// shell + the live MCP tools — no clock/echo/alaya tools.
	wireChatToolPlane(chatSvc, wardProvider, mounted.caps, db, bus, kit, catalog)

	// The session model (add-chat-modes): research sessions run the
	// engine pipeline in their own transcript, and ward enters update
	// the session-row binding.
	wireSessionModel(chatSvc, kit, runEngine, db, wardVault != nil)

	// An operator-selected non-loopback bind adapts the request guard
	// (Host enforcement is a loopback-posture defense; see guard.go).
	if bindHost, _, err := net.SplitHostPort(cfg.Server.Address); err == nil {
		server.SetExposedBind(exposedBindFor(bindHost))
	}

	// Scheduler: cron-fired goal runs over the registry + engine —
	// the WRAPPED engine, so scheduled root goals get the middleware
	// like every other goal run.
	sched := scheduler.New(reg, runEngine, bus, func() string { return fmt.Sprintf("evt-sched-%d", time.Now().UnixNano()) }, nil, filepath.Join(paths.DataDir, "scheduler-state.json"))
	sched.SetRunAdmission(chatSvc.TrySessionLease)
	daemonSrv := server.New(provStore, providers.NewClient(), catalog, chatSvc, runEngine, bus, db, reg, mcpprobe.GoSDKProber{}, sched, wardVault, version)
	authorization := wireChatGPT(ctx, accounts, provStore, catalog, daemonSrv)
	defer authorization.Close()
	daemonSrv.SetAgentSoulPreview(renderer.AgentSoul)
	daemonSrv.SetAgentPromptCompiler(renderer.CompileAgentPreview)
	daemonSrv.SetAttachmentConfig(cfg.Attachments)
	daemonSrv.SetAttachmentCleanup(kit.clearAttachmentCopies)
	daemonSrv.SetComponentCatalog(componentCatalog)
	if prod.UI != nil {
		daemonSrv.MountUI(prod.UI) // the product's web UI (09), after every contract route
	}
	// health's memory.embeddings (memory-recall-embeddings D-E1).
	daemonSrv.SetMemoryStatus(memoryStatusProvider(alayaSys, embedStatus))
	daemonSrv.SetOntologyService(alayaSys)          // the knowledge types surface (knowledge-ontology D-O10)
	daemonSrv.SetAlayaReader(alayaReader{alayaSys}) // the memory browse surface (memory-browse)
	daemonSrv.SetAlayaForgetter(alayaSys)           // the operator forget routes (knowledge-graph R4)
	// The OpenAI-compatible channel's optional bearer guard
	// (server.api_token; empty = loopback posture).
	speechService := speech.New(ctx, home)
	defer speechService.Close()
	daemonSrv.SetSpeech(speechService)
	daemonSrv.SetArtifacts(artifactService)
	daemonSrv.SetHome(home) // --home reaches every file the server writes (daemon-parity-2 D-N1)
	// POST /api/admin/shutdown IS the SIGTERM path: it cancels the run
	// context (the child of main's signal context), exactly as a signal does.
	daemonSrv.SetShutdown(runCancel)
	daemonSrv.SetV1Token(cfg.Server.ApiToken)
	daemonSrv.SetConnectorDesktopTicket(prod.desktopConnectorTicket)
	// POST /api/sessions/{id}/continue reaches the engine directly (33):
	// the model decides at the bound, the person can grant steps before it.
	if extender, ok := runEngine.(domain.StepExtender); ok {
		daemonSrv.SetEngineExtender(func(sessionID string, additional int) (int, error) {
			return extender.ExtendSteps(context.WithoutCancel(ctx), sessionID, additional)
		})
	}
	// LeaveWard / DeleteWard reach the session hosts (30): the routes
	// answered 204/503 without an engine behind them since 20.
	daemonSrv.SetWardDropper(kit.dropWard)
	daemonSrv.SetWardEvictor(kit.evictWard)
	daemonSrv.SetSkillHub(skillhub.NewHTTPIndexClient(), skillhub.NewGitHubRepoFetcher(), skillStore)
	// Probed MCP tools flow into the resource index (bounded context:
	// indexing is best-effort, never blocks the probe response).
	daemonSrv.SetMCPToolIndexer(func(server string, tools []mcpprobe.Tool) {
		infos := make([]resourceindex.ToolInfo, len(tools))
		for i, t := range tools {
			infos[i] = resourceindex.ToolInfo{Name: t.Name, Description: t.Description}
		}
		indexCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := resIndex.IndexTools(indexCtx, server, infos); err != nil {
			log.Printf("%s: mcp tool index failed for %s: %v", prod.Name, server, err)
		}
	})

	srv := &http.Server{
		Addr:              cfg.Server.Address,
		Handler:           daemonSrv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// Graceful shutdown on SIGINT/SIGTERM: in-flight requests drain,
	// then the daemon exits. Provider config changes apply on restart.
	go sched.Run(ctx)

	// Distiller: sessions → alaya (trusted seam, source: distiller). Settings are re-read
	// each pass from the daemon-managed distillation.json; the worker is kept — the
	// health and re-queue routes (A4) read its last pass and wake it.
	worker := distiller.New(alayaSys, storeSource{
		db: db, localPolicy: modelrouting.WardLocalOnly(wardVault, db, kit.activeWardName),
		alayaDisabled: func(agent string) bool {
			spec, ok := reg.Snapshot().Agents[agent]
			return ok && !spec.WantAlaya()
		},
	}, llmCaller{provStore, providers.NewChatClient()},
		&distiller.FileSettings{Dir: paths.ConfigDir("")},
		func(format string, args ...any) { log.Printf("%s: "+format, append([]any{prod.Name}, args...)...) })
	go worker.Run(ctx)
	daemonSrv.SetDistillationAdmin(distillAdmin{alaya: alayaSys, worker: worker, db: db}) // the health + re-queue surface (A4)
	daemonSrv.SetSkillSuggester(skillSuggest)                                             // the skill suggestions route (U2)
	if alayaSys != nil {                                                                  // the dream worker (knowledge-graph F): every realm's reflection pass when due — and the operator's Dream now
		daemonSrv.SetDreamer(dreamSeam{sys: alayaSys})
		startDreamWorker(ctx, alayaSys, db, paths.ConfigDir(""), prod.Name, dreamReader{&distiller.FileSettings{Dir: paths.ConfigDir("")}, llmCaller{provStore, providers.NewChatClient()}})
	}

	// Registry hot-reload is live from mount (the piece owns the watcher); the resource
	// index and the MCP executor's live tools follow every change through reg.
	defer watchRegistry(ctx, reg, resIndex, mcpExec, prod.Name)() // started now; its stop runs at shutdown

	// Reserve the general port first so an optional worker address cannot take it.
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", srv.Addr)
	if err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	stopConnectors := mountConnectorManagement(ctx, daemonSrv, home, cfg.Server.ConnectorAddress, cfg.Server.ApiToken, connectorworker.Dispatch{
		DesktopSetup: prod.desktopConnectorTicket != "", RecoverManaged: prod.connectorRecovery,
		Admit: daemonSrv.AdmitConnectorGoal, Forget: daemonSrv.ForgetConnectorAdmission, Answer: daemonSrv.ConnectorReplyAnswer, Fence: chatSvc.TrySessionLease,
	}, &actionLifecycle)
	defer stopConnectors()

	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(listener) }()
	log.Printf("zbotd %s listening on %s (home %s, %d provider(s))", version, cfg.Server.Address, home, len(cfg.Providers))

	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
	case <-ctx.Done():
		return gracefulStop(srv, ctx)
	}
	return nil
}
