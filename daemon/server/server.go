// Package server exposes the zbotd HTTP daemon: the contract surface in
// contracts/openapi.yaml, mounted from generated glue (daemon/server/
// apigen). It imports config + providers and knows nothing about clients,
// the engine, or UI code.
//
// Endpoints whose owning change has not landed (goals, sessions, SSE)
// stay on the generated Unimplemented stubs (501) so clients can tell
// "planned by the contract" from "unknown route".
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"zbot/engine/einohand/lib/surface"

	"github.com/go-chi/chi/v5"

	"zbot/daemon/artifacts"
	"zbot/daemon/chat"
	"zbot/daemon/connectorworker"
	apigen "zbot/daemon/server/apigen"
	"zbot/daemon/speech"
	"zbot/engine/einohand/lib/modelaccounts/oauth"
	accountruntime "zbot/engine/einohand/lib/modelaccounts/runtime"
	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/registry"
	zbotstore "zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/skills"
	"zbot/zh/domain"
	"zbot/zh/eventbus"
)

func (s *Server) runListed(sessionID string) bool {
	runs := s.activeRuns.Load()
	return runs != nil && (*runs)[sessionID]
}

// Server implements the daemon's contract operations. apigen.Unimplemented
// supplies 501 stubs for every operation not yet owned by a change.
type Server struct {
	chatGPTBroker       *accountruntime.Broker
	chatGPTAuth         *oauth.Service
	artifacts           *artifacts.Service
	speech              *speech.Service
	speechAdmission     sync.Mutex
	onboardingMu        sync.Mutex
	sharedSkillMu       sync.Mutex
	agentPromptCompiler func(registry.AgentSpec, bool) (registry.AgentSpec, error)
	agentSoul           func(string) (string, error)
	components          *surface.Catalog
	apigen.Unimplemented
	attachmentLimits    apigen.ChatAttachmentLimits
	attachmentUploads   atomic.Int32
	attachmentCleanup   func(string)
	goalSubmissionLocks goalSubmissionLocks

	// memoryStatus feeds /healthz's memory.embeddings (nil = omitted).
	memoryStatus func() MemoryStatus

	store   *providers.Store
	client  *providers.Client
	catalog *providers.Catalog
	chat    ChatService
	engine  domain.AgentEngine
	bus     *eventbus.Bus
	db      *zbotstore.Store
	reg     *registry.Registry
	prober  domain.Prober
	sched   ScheduleSource
	wards   domain.WardVault
	ui      fs.FS // the product's embedded SPA (09); nil = the headless daemon
	hub     *skillHub
	// engineExtender grants iterations to live runs (Continue).
	engineExtender SessionExtender
	version        string
	// indexMCPTools feeds successful probe results to the daemon's
	// resource index (nil = indexing off, e.g. tests).
	indexMCPTools func(server string, tools []domain.MCPTool)
	// apiToken guards the OpenAI-compatible /v1 channel (empty = the
	// loopback posture applies unchanged).
	apiToken           string
	connectorLifecycle *connectorworker.Lifecycle
	connectorSetup     *connectorworker.Setup
	connectorDesktop   *connectorDesktopSession
	connectorMobile    connectorMobileAccess
	// activeRuns is the live-run set for roster views (working
	// badges); refreshed before each list.
	activeRuns atomic.Pointer[map[string]bool]
	// wardDropper clears the engine's in-memory ward host on Leave.
	wardDropper func(sessionID string)
	wardEvictor func(ward string)
	// shutdown is the daemon's stop (SetShutdown): the admin endpoint's
	// acknowledgement triggers it after the response flushes.
	shutdown func()
	// ontology feeds the knowledge types surface (nil = 503).
	ontology     OntologyService
	alaya        AlayaReader       // the memory browse reads (nil = 503)
	distillation DistillationAdmin // the health + re-queue surface (nil = 503)
	alayaForget  AlayaForgetter    // the operator forget routes (nil = 503)
	dreamer      Dreamer           // the Dream now route (nil = 503)
	skillSuggest SkillSuggester    // the skill suggestions route (nil = 503)
	// home is the daemon's resolved home (SetHome, from the composition
	// root): every home-derived path the server writes resolves under it —
	// appearance.yaml, layout.yaml, ui.epoch, distillation.json — so the
	// daemon's --home flag reaches every file (daemon-parity-2 D-N1). Unset
	// (tests, older wiring) falls back to ZBOT_HOME → ~/.zbot.
	home string
	// uiPrefsDir locates the shell preferences home; unset =
	// ZBOT_HOME / ~/.zbot (the distillation pattern).
	uiPrefsDir string
}

// SetAgentSoulPreview wires the prompt kind persona reader for the editor.
func (s *Server) SetAgentSoulPreview(read func(string) (string, error)) { s.agentSoul = read }

// SetWardDropper wires the engine's host-reset for leave-ward.
func (s *Server) SetWardDropper(fn func(sessionID string)) { s.wardDropper = fn }

// SetWardEvictor clears all engine hosts holding a deleted ward.
func (s *Server) SetWardEvictor(fn func(ward string)) { s.wardEvictor = fn }

// SetV1Token arms the /v1 bearer check (server.api_token; empty keeps
// the channel open on loopback).
func (s *Server) SetV1Token(token string) { s.apiToken = token }

// SetHome records the daemon's resolved home for every home-derived path
// the server writes (D-N1). Call it before serving.
func (s *Server) SetHome(home string) {
	s.home = home
	s.prepareUIPreferences()
}

// homeDir is the daemon's home as the server knows it: the resolved home
// when SetHome ran, else the ZBOT_HOME → ~/.zbot chain (the historical
// resolution — kept for tests and older wiring).
func (s *Server) homeDir() string {
	if s.home != "" {
		return s.home
	}
	if dir := os.Getenv("ZBOT_HOME"); dir != "" {
		return dir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".zbot")
}

// SetEngineExtender wires the Continue protocol's session-extender
// seam (the adapter's per-session closure).
func (s *Server) SetEngineExtender(fn SessionExtender) { s.engineExtender = fn }

// SetMCPToolIndexer wires the resource-index feed for probed MCP tools
// (the daemon owns the indexer).
func (s *Server) SetMCPToolIndexer(fn func(server string, tools []domain.MCPTool)) {
	s.indexMCPTools = fn
}

// ChatService is the seam the chat handlers consume (the concrete
// *chat.Service in production; a fake in handler tests). Every method
// is SESSION-SCOPED (the session model): the service loads the session
// and routes by its type — chat sessions lean, research sessions
// through the engine pipeline.
type ChatService interface {
	SendIn(ctx context.Context, sessionID, text, providerName, model string, opts ...chat.SendOption) chat.SendOutcome
	SendStreamIn(ctx context.Context, sessionID, text, providerName, model string, onDelta func(chat.Delta), opts ...chat.SendOption) chat.SendOutcome
	// PreparePick admits a skill the person picked for a message before
	// anything is stored (S2a); a *chat.SkillRefusal is a refusal.
	PreparePick(ctx context.Context, sessionID, text, name, hash string) (*skills.PreparedPick, error)
	SyncIn(sessionID string, afterSeq int64, limit int) ([]zbotstore.Message, int64, bool, error)
	// TailIn pages backward: the last rows below beforeSeq (0 = the end).
	TailIn(sessionID string, beforeSeq int64, limit int) ([]zbotstore.Message, int64, bool, error)
	AdmitStream(ctx context.Context, sessionID string) (context.Context, func(), error)
	TrySessionLease(sessionID string) (release func(), ok bool)
}

// New builds a server over: the provider store and its HTTP client, the
// model catalog, the chat service, the engine (domain.AgentEngine), the
// event bus, the session store, the control-plane registry (MCP + skill
// management) with its MCP prober, the schedule source, and the ward
// vault. A nil wardSvc is a product without wards: the five ward routes
// are then NOT MOUNTED (404 — see Routes); every other dependency is
// read through its handlers' own nil checks (503 when a test leaves it
// out). version lands in /healthz (the root injects its build version;
// "dev" in development).
func New(store *providers.Store, client *providers.Client, catalog *providers.Catalog, chatSvc ChatService, eng domain.AgentEngine, bus *eventbus.Bus, db *zbotstore.Store, reg *registry.Registry, prober domain.Prober, sched ScheduleSource, wardSvc domain.WardVault, version string) *Server {
	return &Server{store: store, client: client, catalog: catalog, chat: chatSvc, engine: eng, bus: bus, db: db, reg: reg, prober: prober, sched: sched, wards: wardSvc, version: version}
}

// wardRoutes are the contract's ward operations. They are mounted only
// when a WardVault is bound (06, Decision 3): a product without wards must
// not advertise them — absent from the routing tree (404), never a stub.
// Paths stay in lockstep with contracts/openapi.yaml via the generated
// glue; this set is asserted against it by TestWardRoutesGatedByVault.
var wardRoutes = map[string]bool{
	"GET /api/wards":                            true,
	"POST /api/wards":                           true,
	"POST /api/wards/{name}/location":           true,
	"DELETE /api/wards/{name}":                  true,
	"GET /api/wards/{name}":                     true,
	"POST /api/wards/{name}/warden":             true,
	"POST /api/sessions/{sessionId}/leave-ward": true,
}

// Routes is the routing tree under the guards (browse no-store, the
// cross-origin mutation guard). Mutating methods pass the guard first.
// With no vault bound the ward routes are absent (404); the handlers'
// own nil-vault 503 branches are defence in depth, unreachable here.
func (s *Server) Routes() http.Handler {
	return guardBrowse(guardMutations(s.tree()))
}

// tree mounts the contract operations and returns the bare chi router:
// with a vault bound, all of them; without, every one but the ward
// routes. Bare so the routing tree itself can be inspected (the gate test).
func (s *Server) tree() chi.Router {
	r := chi.NewRouter()
	// Small non-contract endpoint: the chat's default model (last-used).
	r.Get("/api/chat/default-model", s.GetDefaultModel)
	// The memory browse routes are no-store BEFORE any binding (also when
	// the Host guard rejects them — memory-browse-exposed withdrew the
	// loopback-only refusal); every generated binding failure is a typed 400 (D-MB11).
	// guardBrowse is OUTSIDE guardMutations: a browse request the Host guard
	// rejects still carries no-store.
	full := apigen.HandlerWithOptions(s, apigen.ChiServerOptions{
		BaseRouter: r, ErrorHandlerFunc: typedBindingError,
	})
	tree := s.mountWithoutUnboundWards(full)
	// The UI (09) is mounted AFTER the contract and the ward gate: every
	// API route is already in the tree, so the SPA's catch-all can only
	// take what the contract does not own.
	if s.ui != nil {
		s.mountUI(tree)
	}
	return tree
}

// mountWithoutUnboundWards re-registers every route of the generated
// router except the ward ones when no vault is bound — chi has no
// unmount, and the generated glue mounts all operations at once, so the
// tree is rebuilt route by route. With a vault bound it returns the
// router as generated.
func (s *Server) mountWithoutUnboundWards(full http.Handler) chi.Router {
	if s.wards != nil {
		return full.(chi.Router) // the generated glue's type; see failClosed
	}
	routes, ok := full.(chi.Routes)
	if !ok {
		// The generated glue returns a *chi.Mux; if that ever changes the
		// filter cannot run — fail CLOSED (nothing is mounted rather than
		// the ward routes leaking), and the suite catches it at once.
		return failClosedRouter()
	}
	filtered := chi.NewRouter()
	err := chi.Walk(routes, func(method, route string, h http.Handler, middlewares ...func(http.Handler) http.Handler) error {
		if wardRoutes[method+" "+route] {
			return nil
		}
		for i := len(middlewares) - 1; i >= 0; i-- {
			h = middlewares[i](h)
		}
		filtered.Method(method, route, h)
		return nil
	})
	if err != nil {
		// The walk never returns an error unless the tree is malformed —
		// fail closed rather than mount a partial API.
		return failClosedRouter()
	}
	return filtered
}

// failClosedRouter is a chi router that mounts nothing and answers 503 to
// every path: the shape the guards expect, with no route to leak.
func failClosedRouter() chi.Router {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "router unavailable", http.StatusServiceUnavailable)
	})
	return r
}

// writeJSON emits one typed response body.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError emits the contract's generic Error body.
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, apigen.Error{Code: code, Message: message})
}

// MemoryStatus is the memory embeddings producer's state for /healthz
// (memory-recall-embeddings D-E1): Producer "on"|"off"; Reason empty
// when on, else one of the contract's codes (cold_cache, init_failed,
// no_model); Model the configured embedding model id; Pending the
// records still lacking an embedding.
type MemoryStatus struct {
	Producer string
	Reason   string
	Model    string
	Pending  int
}

// SetMemoryStatus installs the health provider; nil (the default, as in
// most tests) omits the field — an older daemon's shape.
func (s *Server) SetMemoryStatus(fn func() MemoryStatus) { s.memoryStatus = fn }

// GetHealth answers the liveness probe.
func (s *Server) GetHealth(w http.ResponseWriter, r *http.Request) {
	s.writeDesktopLaunchProof(w, r)
	h := apigen.Health{
		Service: apigen.Zbotd,
		Status:  apigen.HealthStatusOk,
		Version: s.version,
	}
	if s.memoryStatus != nil {
		st := s.memoryStatus()
		h.Memory = &apigen.MemoryHealth{Embeddings: apigen.MemoryEmbeddingsHealth{
			Producer: apigen.MemoryEmbeddingsHealthProducer(st.Producer),
			Reason:   apigen.MemoryEmbeddingsHealthReason(st.Reason),
			Model:    st.Model,
			Pending:  int64(st.Pending),
		}}
		// The Flagged tab's count rides the health answer the Memory view
		// already reads (its request budget forbids a read of its own).
		if s.alayaForget != nil {
			if list, err := s.alayaForget.ListFlagged(r.Context()); err == nil {
				h.Memory.Flagged = &apigen.MemoryFlaggedHealth{Count: len(list.Items), Capped: len(list.Items) >= 200}
			}
		}
	}
	writeJSON(w, http.StatusOK, h)
}

// providerView maps a resolved provider to its contract shape. The
// credential status is resolved per request (deadline-bounded for
// keyring references); no credential VALUE ever crosses this boundary.
func (s *Server) providerView(ctx context.Context, p providers.Provider) apigen.Provider {
	credential := apigen.ProviderCredential(p.CredentialKind())
	view := apigen.Provider{
		Name:                 apigen.Id(p.Name),
		Type:                 apigen.ProviderType(p.Type),
		BaseUrl:              p.BaseURL,
		Origin:               apigen.ProviderOrigin(p.Origin),
		Credential:           &credential,
		CredentialStatus:     apigen.CredentialStatus(providers.CredentialStatusFor(ctx, p, s.store.Secrets())),
		CredentialConfigured: false,
	}
	if id := p.AccountID(); id != "" {
		x := apigen.Id(id)
		view.AccountId = &x
	}
	if p.Locality != "" {
		locality := apigen.ProviderLocality(p.Locality)
		view.Locality = &locality
	}
	if view.CredentialStatus == apigen.CredentialStatus(providers.CredentialReady) {
		view.CredentialConfigured = true
	}
	if p.APIKeyEnv != "" {
		name := p.APIKeyEnv
		view.ApiKeyEnv = &name
	}
	if p.Catalog != "" {
		view.Catalog = &p.Catalog
	}
	return view
}
