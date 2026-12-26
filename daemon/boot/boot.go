// Package boot is Karta's composition recipe: resolve the home, strictly
// load config.yaml, compose every shard and the daemon over the plate,
// and serve the contract on the configured loopback address — with or
// without the product's ward vault. Wiring only; behavior lives in the
// shards + daemon. Two mains call it (zbotd, agent-jk).
package boot

import (
	"io/fs"
	"path/filepath"

	"github.com/google/uuid"

	"zbot/daemon/warddelete"

	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"zbot/shard/memory/distiller"
	"zbot/zh/domain"

	"zbot/daemon/chat"
	"zbot/daemon/mcpprobe"
	"zbot/daemon/scheduler"
	"zbot/daemon/server"
	"zbot/daemon/skillhub"
	"zbot/shard/engine/config"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/registry"
	zbotstore "zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
	"zbot/zh/eventbus"

	"zbot/shard/engine/intent"
	"zbot/shard/engine/resourceindex"
	"zbot/shard/engine/sysprompt"
)

// version is stamped via -ldflags "-X zbot/daemon/boot.version=..." in
// releases (no Taskfile task does yet).
var version = "dev"

// Config is what a product gives the recipe: where its home is, whether
// it has wards (nil provider = the ward seams stay unbound — 07's
// daemon), an optional embedded UI, and the binary's name for logs.
type Config struct {
	Name string
	Home string
	// Wards, when set, builds the product's ward provider once the home is
	// resolved and the config loaded (the vault root is a config key) —
	// nil = no ward seams bound (07's daemon).
	Wards func(ctx context.Context, home string, cfg config.Config) (domain.WardProvider, error)
	UI    fs.FS
}

// Main is the binary entry both products share: flags, the one context
// root, the one-time setup, then Run. A product's main is one line:
// boot.Main(boot.Config{Name: "zbotd"}) — or with a vault and a UI.
func Main(cfg Config) {
	homeFlag := flag.String("home", cfg.Home, "z-Bot home root (default ~/.zbot; ZBOT_HOME also honored)")
	seedFlag := flag.String("seed-memory", "", "write a fixture seed (JSON: sessions with observations, entities, relationships) through the real distillation path into a FRESH home's alaya and exit — conformance fixtures only")
	setupFlag := flag.Bool("setup", false, "run the one-time setup (the embedding runtime and model under the home) and exit — the daemon itself never downloads")
	flag.Parse()

	// The one context root (go-rules 2.2: Background only in main). It
	// is created before any wiring so bootstrap-era work is cancellable.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *setupFlag { // the one-time setup, then exit — never the daemon
		if err := runSetup(ctx, os.Stdout, flag.CommandLine); err != nil {
			fmt.Fprintln(os.Stderr, cfg.Name+" --setup:", err)
			os.Exit(1)
		}
		return
	}

	if err := Run(ctx, cfg, *homeFlag, *seedFlag); err != nil {
		log.Fatalf("%s: %v", cfg.Name, err)
	}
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
	paths := config.NewPaths(home)
	if err := config.Bootstrap(ctx, paths); err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}
	cfg, err := config.Load(paths)
	if err != nil {
		return err // Load errors already name config.yaml and the detail.
	}

	// The provider store merges config.yaml entries with the managed
	// config/providers/ directory and watches it for external changes.
	// Close is deferred IMMEDIATELY: every later early-return (vault
	// bootstrap, engine wiring, listen) must still stop the watcher.
	provStore, err := providers.NewStore(paths, cfg, providers.NewKeyringStore(home))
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
	dirs := registry.Dirs{
		Prompts:    paths.ConfigDir("prompts"),
		Agents:     paths.AgentsDir,
		Skills:     paths.SkillsDir,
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

	bus := eventbus.New()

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

	// Quick chat's BASE plane is EMPTY: the planes mount per exchange in
	// wireChatToolPlane below, from the capability registry — the memory
	// and knowledge tools (15: a model told it can remember can) and MCP;
	// the builtins stay off the lean surface (operator direction, now the
	// builtin capability's own declaration); recall also rides the ##
	// Context section.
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
			// (the one vault write the constitution gives the daemon).
			if err := (warddelete.Coordinator{Store: db, Root: wardVault.Root()}).Recover(ctx); err != nil {
				return fmt.Errorf("ward deletion recovery: %w", err)
			}
		}
	}

	// The product's ward host publishes its own capability (15): the
	// account of the ward tools is the product's — names, descriptions,
	// prompt — and the root only relays it into the registry. A daemon
	// with no ward provider publishes none, and its prompts offer none.
	if cp, ok := wardProvider.(domain.CapabilityPublisher); ok {
		for _, c := range cp.Capabilities() {
			mounted.caps.Publish(c)
		}
	}
	// Composed system prompt: static sections for BOTH surfaces (chat
	// is static-only; goal runs add dynamic sections in the wrapper).
	// The lean persona + memory recall (the session model: quick chat is
	// persona + Context and nothing more; the research discipline joins
	// via the wrapper's composed prompt).
	wireLeanChat(chatSvc, cfg, reg, alayaSys)

	// Engine: a compose piece (the mount list is the one front door). The
	// recipe below — the ordered setters, the catalog and budget derived
	// mid-way — is WIRING and stays here, in the composition root; the
	// piece owns the engine's lifecycle. catalog and budget come back out
	// of the recipe for the consumers further down.
	kit := &engineKit{}
	if err := mounted.mountEngine(ctx, engineMountInputs{cfg: cfg, reg: reg, provStore: provStore, db: db, bus: bus, caps: mounted.caps, wardProvider: wardProvider, paths: paths}, kit); err != nil {
		return err
	}
	catalog, budget := kit.catalog, kit.budget
	wireCatalogReports(reg, provStore, catalog, prod.Name)
	// The marker sits in the Tools position; the plane fills it with the
	// roster it actually offers (15) — but only eino fills it: einohand
	// would be sent the literal marker, so its persona is composed without.
	personaOpts := []sysprompt.Option{}
	if kit.rendersRoster {
		personaOpts = append(personaOpts, sysprompt.WithToolRoster())
	}
	composePersona := func() (string, error) {
		return sysprompt.Compose(cfg.SystemPrompt, reg.Snapshot(), personaOpts...)
	}

	// Resource index: registry snapshot + probed MCP tools → alaya
	// reserved kinds; reconciled on boot (the coalescing worker's
	// initial signal) and on every registry change.
	resIndex := &resourceindex.Indexer{
		Sys:  alayaSys,
		Host: domain.AlayaHostContext{Source: domain.SourceDistiller, AgentID: "resource-index"},
	}

	// The intent middleware is a compose piece — the plate's first consumer
	// (Needs registry, memory, engine; re-forms if any is replaced). The
	// recipe is wiring and stays here; intentpiece owns the lifecycle.
	intentOut, err := mounted.mountIntent(ctx, intentDeps{
		cfg: cfg, db: db, bus: bus, provStore: provStore, catalog: catalog,
		wardVault: wardVault, resIndex: resIndex, composePersona: composePersona, kit: kit,
		configDir: paths.ConfigDir(""), ctx: ctx,
	}, intentRecipe)
	if err != nil {
		return err
	}
	runEngine := domain.AgentEngine(mounted.getIntent(intentOut))
	// The MCP retrieval plane is a compose piece; Off kills its server processes.
	mcpExec := mounted.mountTools(ctx, kit, log.Printf)

	// Quick chat's tool plane (operator direction): ward read/write/
	// shell + the live MCP tools — no clock/echo/alaya tools.
	chatSvc.SetCapabilities(mounted.caps)
	wireChatToolPlane(chatSvc, wardProvider, mounted.caps, db, bus, catalog)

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
	if prod.UI != nil {
		daemonSrv.MountUI(prod.UI) // the product's web UI (09), after every contract route
	}
	// health's memory.embeddings (memory-recall-embeddings D-E1).
	daemonSrv.SetMemoryStatus(memoryStatusProvider(alayaSys, embedStatus))
	daemonSrv.SetOntologyService(alayaSys)          // the knowledge types surface (knowledge-ontology D-O10)
	daemonSrv.SetAlayaReader(alayaReader{alayaSys}) // the memory browse surface (memory-browse)
	// The OpenAI-compatible channel's optional bearer guard
	// (server.api_token; empty = loopback posture).
	daemonSrv.SetHome(home) // --home reaches every file the server writes (daemon-parity-2 D-N1)
	// POST /api/admin/shutdown IS the SIGTERM path: it cancels the run
	// context (the child of main's signal context), exactly as a signal does.
	daemonSrv.SetShutdown(runCancel)
	daemonSrv.SetV1Token(cfg.Server.ApiToken)
	// Research-run recovery is a compose piece (a consumer with a real
	// Off: the synthesis service's Shutdown drains its workers). The recipe
	// applies the engine's recovery-facing setters and builds the service;
	// the server is wired to it here, after mount.
	var recovery *synthesis.Service
	if kit.recovery != nil {
		recoveryOut, err := mounted.mountRecovery(ctx, recoveryDeps{
			db: db, providerStore: provStore, catalog: catalog, vault: wardVault, bus: bus,
			budget: budget, slowObservationMS: cfg.Execution.SlowObservationMS,
		}, kit.recovery, func(err error) { log.Printf("%s: %v", prod.Name, err) })
		if err != nil {
			return err
		}
		recovery = mounted.getRecovery(recoveryOut)
	}
	if kit.dropWard != nil {
		daemonSrv.SetWardDropper(kit.dropWard)
	}
	if kit.dropSourceIndex != nil {
		daemonSrv.SetSourceIndexDropper(kit.dropSourceIndex)
	}
	if recovery != nil {
		daemonSrv.SetSynthesisService(recovery)
	}
	if kit.evictWard != nil {
		daemonSrv.SetWardEvictor(kit.evictWard)
	}
	daemonSrv.SetSkillHub(skillhub.NewHTTPIndexClient(), skillhub.NewGitHubRepoFetcher(), skillStore)
	// The Intent Analysis card: the wrapped engine is the probe, the
	// config dir locates the settings file, config.yaml's kill-switch
	// shows in the derivation.
	if wrapper, ok := runEngine.(*intent.Wrapper); ok {
		daemonSrv.SetIntentTester(wrapper)
	}
	daemonSrv.SetIntentEnabled(cfg.Intent.On())
	daemonSrv.SetIntentConfigDir(paths.ConfigDir(""))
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

	// Distiller: sessions → alaya (trusted seam, source: distiller).
	// Settings re-read each pass from the daemon-managed
	// distillation.json (Settings → Advanced); ticker-only in v1.
	go distiller.New(alayaSys, storeSource{db: db, localPolicy: modelrouting.WardLocalOnly(wardVault, db, kit.activeWardName)}, llmCaller{provStore, providers.NewChatClient()},
		&distiller.FileSettings{Dir: paths.ConfigDir("")},
		func(format string, args ...any) { log.Printf("%s: "+format, append([]any{prod.Name}, args...)...) }).
		Run(ctx)

	// Registry hot-reload is live from mount (the piece owns the watcher).
	// Everything that must follow config edits subscribes through reg;
	// the piece's Off stops the watcher at shutdown.
	//
	// Resource index follows the registry: every change SIGNALS a
	// coalescing worker (the watcher callback must not block — sync
	// does alaya I/O; the worker takes the latest snapshot).
	indexDirty := make(chan struct{}, 1)
	indexDirty <- struct{}{} // register before startup sync: no gap at the seam
	go func() {
		for range indexDirty {
			if err := resIndex.Sync(ctx, reg.Snapshot()); err != nil {
				log.Printf("%s: resource index sync failed: %v", prod.Name, err)
			}
		}
	}()
	reg.Subscribe(func(registry.Change) {
		mcpExec.Refresh(context.WithoutCancel(ctx)) // live tools follow the registry
		select {                                    // coalesce: one pending signal is enough
		case indexDirty <- struct{}{}:
		default:
		}
	})

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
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
