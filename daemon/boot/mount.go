package boot

// mount.go is the mount list: the daemon's one front door. Every capability
// that is a compose piece is mounted here, and nowhere else. A piece not in
// this list does not exist (constitution: one front door; a piece that wires
// itself into five places can never be removed).
//
// Adoption is incremental by design. Registry, memory and engine are mounted here; the
// hand-written wiring in main.go for everything else is strangled one piece
// at a time as each gets its jacket under their shard. See
// openspec/changes/add-composition-runtime.

import (
	"context"
	"fmt"
	"log"

	toolspiece "zbot/shard/tools"
	"zbot/shard/tools/mcp"

	"zbot/shard/engine/config"
	"zbot/shard/engine/intent"
	"zbot/shard/engine/intentpiece"
	"zbot/shard/engine/recoverypiece"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/registrypiece"
	"zbot/shard/engine/synthesis"
	"zbot/shard/memory/alaya"
	"zbot/shard/memory/embeddingpiece"
	"zbot/shard/memory/memorypiece"
	"zbot/zh/compose"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

// memoryRequest is what mountAll needs to open memory: everything the
// composition root resolved (directory, recall settings, bus) without the
// piece knowing how.
type memoryRequest struct {
	Dir     string
	Options alaya.Options
	Recall  domain.RecallSettings
}

// mounts is what the daemon runs. The plate outlives every request; it is
// shut down once, at process exit, by Shutdown.
type mounts struct {
	plate    *compose.Plate
	registry *compose.Slot[*registry.Registry]
	mcpSpecs *compose.Slot[map[string]domain.MCPSpec] // the registry's MCP manifests, bridged for the tools piece
	tools    *compose.Slot[domain.Provider]           // the tools piece's plane: builtins + live MCP
	mcp      *compose.Slot[*mcp.Executor]             // the live MCP executor (admission, the chat plane)
	memory   *compose.Slot[*alaya.System]
	memStore *compose.Slot[domain.MemoryStore] // the same system as the contract, for the intent/recovery pieces
	engine   *compose.Slot[domain.AgentEngine]
	// caps is the plate's capability registry (15): the pieces publish their
	// capabilities into it at mount — tools (builtins, MCP), memory (memory,
	// knowledge), the product's ward host — and the planes (the engine, the
	// chat exchange) derive their rosters and their prompts from it. The root
	// mounts the pieces; it names no tool list.
	caps *domain.CapabilityRegistry
	// memoryOpen, when set, replaces alaya.Open for the memory piece (tests:
	// the in-memory driver — a daemon test's subject is the wiring, not the
	// real LadybugDB, and twenty back-to-back real opens in one test process
	// fail intermittently with "status 1").
	memoryOpen func(dir string, opts alaya.Options) (*alaya.System, error)
}

// mcpSpecsPiece bridges the registry (a shard's *registry.Registry) to the
// tools piece's contract: the tools shard may not import the engine
// shard's registry (rule 6.2), so its dependency edge is a plain map. It
// is read once here and serves ONLY to order the mount; the LIVE roster
// reaches the executor through the piece's Specs source (see mountTools).
type mcpSpecsPiece struct {
	Registry *compose.Slot[*registry.Registry]
	Slot     *compose.Slot[map[string]domain.MCPSpec]
}

func (mcpSpecsPiece) Name() string               { return "mcp-specs" }
func (p mcpSpecsPiece) Needs() []compose.Binding { return []compose.Binding{p.Registry} }
func (p mcpSpecsPiece) On(_ context.Context, view compose.View, s *compose.Scope) (func(), error) {
	reg, _, _ := compose.Value(view, p.Registry)
	if reg == nil {
		return nil, fmt.Errorf("mcp-specs: registry not provided")
	}
	if _, err := p.Slot.Provide(s, reg.Snapshot().MCPs); err != nil {
		return nil, err
	}
	return nil, nil
}

// mountAll builds the plate, declares every slot, and mounts the pieces
// whose dependencies exist at composition time. It returns once they are
// live, so a broken config tree fails startup here rather than later.
//
// Memory is mounted separately by mountMemory because it needs the
// eventbus, which the composition root creates after the store — the
// mount list records the order; main.go follows the dependency order.
func mountAll(ctx context.Context, dirs registry.Dirs, logger *log.Logger) (*mounts, error) {
	p := compose.New()
	m := &mounts{plate: p, caps: domain.NewCapabilityRegistry()}
	m.registry = compose.NewSlot[*registry.Registry](p)
	m.mcpSpecs = compose.NewSlot[map[string]domain.MCPSpec](p)
	m.tools = compose.NewSlot[domain.Provider](p)
	m.mcp = compose.NewSlot[*mcp.Executor](p)
	m.memory = compose.NewSlot[*alaya.System](p)
	m.memStore = compose.NewSlot[domain.MemoryStore](p)
	m.engine = compose.NewSlot[domain.AgentEngine](p) // the SEAM: consumers never name the engine (18)

	ps := p.Mount(&registrypiece.Registry{
		Dirs: dirs,
		Slot: m.registry,
		Log:  func(err error) { logger.Printf("zbotd: registry: %v", err) },
	})
	switch err := ps.Wait(ctx); {
	case err == nil:
	case ctx.Err() != nil:
		return nil, ctx.Err()
	default:
		return nil, fmt.Errorf("mount registry: %w", err)
	}
	if err := m.wait(ctx, "mcp-specs", p.Mount(mcpSpecsPiece{Registry: m.registry, Slot: m.mcpSpecs})); err != nil {
		return nil, fmt.Errorf("mount mcp-specs: %w", err)
	}
	return m, nil
}

// mountMemory mounts the memory piece once its dependency (the bus) is
// available, and waits for the database to be open.
func (m *mounts) mountMemory(ctx context.Context, mem *memoryRequest) error {
	mp := m.plate.Mount(&memorypiece.Memory{Dir: mem.Dir, Options: mem.Options, Recall: mem.Recall, Slot: m.memory, StoreSlot: m.memStore, Capabilities: m.caps, Open: m.memoryOpen})
	switch err := mp.Wait(ctx); {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		return fmt.Errorf("mount memory: %w", err)
	}
}

// registry returns the live config registry through its slot — the only
// way the rest of the daemon is allowed to reach it.
func (m *mounts) getRegistry() *registry.Registry {
	reg, _, ok := m.registry.Get()
	if !ok {
		// mountAll returned successfully, so this is unreachable unless the
		// piece was unmounted out from under us; fail loudly, not silently.
		panic("mounts: registry slot is unbound")
	}
	return reg
}

// memory returns the live memory system through its slot, or nil when the
// daemon runs without memory.
func (m *mounts) getMemory() *alaya.System {
	sys, _, _ := m.memory.Get()
	return sys
}

// Shutdown unmounts every piece in reverse mount order and waits for each
// to finish unloading. Pieces that registered teardown through the plate
// need nothing else; a piece with an external process closes it in its undo.
func (m *mounts) Shutdown(ctx context.Context) error {
	// Reverse mount order: consumers of a slot unmount before its provider
	// (the plate would drain them anyway; the order keeps it visible).
	// Reverse mount order, every piece BY ITS NAME: the tools piece's Off
	// is what kills the MCP server children (constitution: "killed at
	// Off") — naming a piece that does not exist is a silent no-op
	// (07, reviewer P1: "mcp" was the donor's name; 03's piece is "tools").
	for _, name := range []string{"recovery", "intent", "embeddings", toolspiece.SlotName, "mcp-specs", "engine", "memory", "registry"} {
		if err := m.plate.Unmount(ctx, name); err != nil {
			return fmt.Errorf("unmount %s: %w", name, err)
		}
	}
	return nil
}

// resolveMemoryRequest turns the alaya config section into what the memory
// piece needs. It also performs the three process-level facts that belong
// to the composition root rather than to a piece, because none of them can
// be undone by an Off:
//
//   - alaya.SetExtensionDir: a package global selecting the vendored
//     LadybugDB extension files (a configured directory wins over the
//     exe-dir and working-directory walks; daemon-parity-2 D-N2).
//   - alaya.DataDir: the one-time rename of the pre-rename directory —
//     the ONLY sanctioned resolver. A legacy directory left beside it is
//     reported, never touched.
//   - the --seed-memory fresh-home check (G2 P1-4): the fixture seed must
//     refuse an existing database BEFORE anything opens it.
//
// dataDir is the home's data directory; seedFresh is true when the seed
// flag is set. The returned request carries the bus and the recall
// settings resolved from cfg, so the piece's On is the one place memory
// becomes fully configured.
func resolveMemoryRequest(cfg config.Config, dataDir string, bus *eventbus.Bus, seedFresh bool) (*memoryRequest, string, error) {
	alaya.SetExtensionDir(cfg.Alaya.ExtensionDir) // "" keeps the walks
	if seedFresh {
		if err := seedTargetFresh(dataDir); err != nil {
			return nil, "", err
		}
	}
	alayaDir, err := alaya.DataDir(dataDir)
	if err != nil {
		return nil, "", err
	}
	for _, left := range alaya.LegacyDirs(dataDir) {
		log.Printf("zbotd: alaya/ is in use; a legacy directory sits next to it under %s, left untouched — %s — check which of the two holds your data before removing either", dataDir, left)
	}

	rerank := true
	if cfg.Alaya.Recall.Rerank != nil {
		rerank = *cfg.Alaya.Recall.Rerank
	}
	return &memoryRequest{
		Dir:     alayaDir,
		Options: alaya.Options{Bus: bus, EmbeddingDim: cfg.Alaya.Embedding.Dim},
		Recall: domain.RecallSettings{
			WeightKeyword:       cfg.Alaya.Recall.Weights.Keyword,
			WeightVector:        cfg.Alaya.Recall.Weights.Vector,
			WeightGraph:         cfg.Alaya.Recall.Weights.Graph,
			BlendRecency:        cfg.Alaya.Recall.BlendRecency,
			BlendConfidence:     cfg.Alaya.Recall.BlendConfidence,
			BlendMentions:       cfg.Alaya.Recall.BlendMentions,
			RecencyHalfLifeDays: cfg.Alaya.Recall.HalflifeDays,
			MMRLambda:           cfg.Alaya.Recall.MMRLambda,
			Rerank:              rerank,
			RerankTop:           cfg.Alaya.Recall.RerankTop,
		},
	}, alayaDir, nil
}

// mountIntent mounts the intent middleware — the first consumer: it Needs
// the registry, memory and engine slots — runs the root's recipe, and waits
// for the wrapper goal runs use. The out slot is created here: the plate is
// the front door, so the invocation lives here, not in main.go.
func (m *mounts) mountIntent(ctx context.Context, deps intentDeps, recipe func(intentpiece.Live, intentDeps) (*intent.Wrapper, func(), error)) (*compose.Slot[*intent.Wrapper], error) {
	out := compose.NewSlot[*intent.Wrapper](m.plate)
	ps := m.plate.Mount(&intentpiece.Piece[intentDeps]{
		Slots: intentpiece.Slots{Registry: m.registry, Memory: m.memStore, Engine: m.engine},
		Deps:  intentpiece.Deps[intentDeps]{Raw: deps},
		Slot:  out,
		Configure: func(live intentpiece.Live, d intentpiece.Deps[intentDeps]) (*intent.Wrapper, func(), error) {
			return recipe(live, d.Raw)
		},
	})
	if err := m.wait(ctx, "intent", ps); err != nil {
		return nil, err
	}
	return out, nil
}

// mountRecovery mounts research-run recovery — a consumer with a real Off
// (the synthesis service's Shutdown) — and waits for the service.
func (m *mounts) mountRecovery(ctx context.Context, deps recoveryDeps, recipe func(recoverypiece.Live, recoveryDeps) (*synthesis.Service, error), log func(error)) (*compose.Slot[*synthesis.Service], error) {
	out := compose.NewSlot[*synthesis.Service](m.plate)
	ps := m.plate.Mount(&recoverypiece.Piece[recoveryDeps]{
		Slots: recoverypiece.Slots{Engine: m.engine, Memory: m.memStore, Registry: m.registry},
		Deps:  recoverypiece.Deps[recoveryDeps]{Raw: deps},
		Slot:  out,
		Log:   log,
		Configure: func(live recoverypiece.Live, d recoverypiece.Deps[recoveryDeps]) (*synthesis.Service, error) {
			return recipe(live, d.Raw)
		},
	})
	if err := m.wait(ctx, "recovery", ps); err != nil {
		return nil, err
	}
	return out, nil
}

// wait blocks until a mounted piece is live, wrapping its recipe's error.
func (m *mounts) wait(ctx context.Context, name string, ps *compose.PieceState) error {
	switch err := ps.Wait(ctx); {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	default:
		return fmt.Errorf("mount %s: %w", name, err)
	}
}

// getRecovery returns the live synthesis service through its slot.
func (m *mounts) getRecovery(out *compose.Slot[*synthesis.Service]) *synthesis.Service {
	svc, _, ok := out.Get()
	if !ok {
		panic("mounts: recovery slot is unbound")
	}
	return svc
}

// getIntent returns the live goal engine through its slot.
func (m *mounts) getIntent(out *compose.Slot[*intent.Wrapper]) *intent.Wrapper {
	w, _, ok := out.Get()
	if !ok {
		panic("mounts: goal_engine slot is unbound")
	}
	return w
}

// mountEmbeddings mounts the embeddings producer (Needs memory) and waits
// for it to evaluate the machine. "Live" means the status is published —
// on OR off with a reason; an unprovisioned machine is not a failure.
func (m *mounts) mountEmbeddings(ctx context.Context, model, home string, logf func(string, ...any)) (*compose.Slot[alaya.EmbeddingStatus], error) {
	out := compose.NewSlot[alaya.EmbeddingStatus](m.plate)
	ps := m.plate.Mount(&embeddingpiece.Piece{Slots: embeddingpiece.Slots{Memory: m.memory}, Slot: out, Home: home, Model: model, Log: logf})
	if err := m.wait(ctx, "embeddings", ps); err != nil {
		return nil, err
	}
	return out, nil
}

// getEmbeddings returns the published producer status.
func (m *mounts) getEmbeddings(out *compose.Slot[alaya.EmbeddingStatus]) alaya.EmbeddingStatus {
	st, _, ok := out.Get()
	if !ok {
		panic("mounts: embeddings slot is unbound")
	}
	return st
}
