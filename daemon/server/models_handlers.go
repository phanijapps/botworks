package server

import (
	"errors"
	"net/http"
	"time"

	apigen "zbot/daemon/server/apigen"
	"zbot/engine/einohand/lib/modelsdev"
	"zbot/engine/einohand/lib/providers"
)

// ListModels reads the daemon's model catalog: flat provider+id entries
// with per-provider refresh timestamps. Served from memory — this never
// contacts a provider, so an unreachable provider cannot slow it down.
// Entries are reconciled against the CURRENT provider set at read time:
// a deleted or renamed provider's stale entries and timestamps drop out
// no matter how the store changed (API, watcher, hand edit).
func (s *Server) ListModels(w http.ResponseWriter, r *http.Request) {
	configured := make(map[string]providers.Provider, 8)
	for _, p := range s.store.List() {
		configured[p.Name] = p
	}
	snap := s.catalog.Snapshot()
	models := make([]apigen.ModelEntry, 0, len(snap.Models))
	for _, m := range snap.Models {
		provider, ok := configured[m.Provider]
		if !ok || (provider.IsAccountBacked() && m.ProviderFingerprint != providers.Fingerprint(provider)) {
			continue
		}
		capability := apigen.ModelEntryChatCapability(m.ChatEligibility(provider))
		entry := apigen.ModelEntry{Provider: apigen.Id(m.Provider), Id: m.ID, ChatCapability: &capability}
		if m.DisplayName != "" {
			entry.DisplayName = &m.DisplayName
		}
		if m.ContextWindow > 0 {
			entry.ContextWindow = &m.ContextWindow
		}
		// The effective window, its source, and the resulting input budget,
		// resolved through the same chain the engine uses — so a fallback
		// or a file override is visible in Settings before a run, not after.
		window, reserve, src := providers.Resolve(asModel(m), s.store.Limits())
		if reserve == 0 {
			reserve = providers.DefaultReserveTokens
		}
		entry.EffectiveWindow = &window
		source := apigen.WindowSource(src)
		entry.WindowSource = &source
		budget := max(0, window-reserve)
		entry.InputBudget = &budget
		describeSnapshot(&entry.OutputLimit, &entry.Tools, &entry.Reasoning, &entry.AcceptedEfforts, &entry.MetadataScope, m.CatalogScope, m.CatalogOutput, m.CatalogTools, m.CatalogReasoning, m.CatalogEffortLevels)
		entry.AcceptedEfforts = nil
		if efforts := m.ReasoningEfforts(provider); len(efforts) > 0 {
			entry.AcceptedEfforts = &efforts
		}
		models = append(models, entry)
	}
	body := apigen.ModelCatalog{Models: models}
	if names := s.store.HistoricalAccountNames(); len(names) > 0 {
		ids := make([]apigen.Id, len(names))
		for i, name := range names {
			ids[i] = apigen.Id(name)
		}
		body.AccountProviders = &ids
	}
	status := catalogStatusView(s.store.CatalogStatus())
	body.Catalog = &status
	if len(snap.RefreshedAt) > 0 {
		refreshed := map[string]time.Time{}
		for name, ts := range snap.RefreshedAt {
			if _, ok := configured[name]; ok {
				refreshed[name] = ts
			}
		}
		if len(refreshed) > 0 {
			body.RefreshedAt = &refreshed
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// RefreshProviderModels live-fetches one provider's models, updates the
// catalog, and returns them. A failure keeps the previous catalog entry.
// The Settings Test connection exercises this same path, so every
// successful discovery warms the catalog.
func (s *Server) RefreshProviderModels(w http.ResponseWriter, r *http.Request, name apigen.ProviderName) {
	models, err := s.discoverModels(r.Context(), string(name))
	if err != nil {
		s.writeDiscoveryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, apigen.ModelList{Models: s.contractModels(string(name), models)})
}

// contractModels maps discovered models to the contract shape: each
// with its effective window and source through the chain, and the
// snapshot's facts — so a client labels a model without a second call.
func (s *Server) contractModels(provider string, models []providers.Model) []apigen.Model {
	out := make([]apigen.Model, 0, len(models))
	for _, m := range models {
		entry := apigen.Model{Id: m.ID}
		if m.DisplayName != "" {
			entry.DisplayName = &m.DisplayName
		}
		if m.ContextWindow > 0 {
			entry.ContextWindow = &m.ContextWindow
		}
		full := s.catalog.ModelOrID(provider, m.ID)
		window, _, src := providers.Resolve(full, s.store.Limits())
		entry.EffectiveWindow = &window
		source := apigen.WindowSource(src)
		entry.WindowSource = &source
		describeSnapshot(&entry.OutputLimit, nil, nil, nil, &entry.MetadataScope, full.CatalogScope, full.CatalogOutput, nil, nil, nil)
		out = append(out, entry)
	}
	return out
}

// asModel rebuilds the engine's model shape from a flat entry — only
// the fields the chain reads (the provider's report and the snapshot's
// facts), so the listing resolves exactly as a run would.
func asModel(m providers.CatalogModel) providers.Model {
	return providers.Model{ID: m.ID, ContextWindow: m.ContextWindow, CatalogScope: m.CatalogScope, CatalogContext: m.CatalogContext, CatalogContextMin: m.CatalogContextMin, CatalogOutput: m.CatalogOutput}
}

// describeSnapshot writes the snapshot's facts onto a listing entry.
// Tools, reasoning and effort levels ride only a bound match — a cross
// match never declares a capability.
func describeSnapshot(outLimit **int, tools **apigen.ToolSupport, reasoning **bool, efforts **[]string, scope **apigen.ModelMetadataScope, catalogScope string, output int, catalogTools, catalogReasoning *bool, levels []string) {
	if catalogScope != modelsdev.ScopeBound && catalogScope != modelsdev.ScopeCross {
		return
	}
	sc := apigen.ModelMetadataScope(catalogScope)
	*scope = &sc
	if output > 0 {
		o := output
		*outLimit = &o
	}
	if catalogScope != modelsdev.ScopeBound {
		return
	}
	if catalogTools != nil {
		t := apigen.Supported
		if !*catalogTools {
			t = apigen.Unsupported
		}
		*tools = &t
	}
	if catalogReasoning != nil {
		r := *catalogReasoning
		*reasoning = &r
	}
	if len(levels) > 0 {
		l := levels
		*efforts = &l
	}
}

// catalogStatusView maps the store's snapshot status to the contract.
// No snapshot reads as source "none", origin `none`, no digest — said,
// not guessed.
func catalogStatusView(st providers.CatalogStatus) apigen.ModelCatalogStatus {
	view := apigen.ModelCatalogStatus{Source: st.Source, Vendors: st.Vendors, Models: st.Models, Origin: apigen.ModelCatalogStatusOrigin(st.Origin), RefreshEnabled: st.RefreshEnabled}
	if st.SHA256 != "" {
		sha := st.SHA256
		view.Sha256 = &sha
	}
	if view.Source == "" || st.Origin == providers.OriginNone {
		view.Source, view.Origin = "none", apigen.ModelCatalogStatusOriginNone
	}
	if view.Origin == "" {
		view.Origin = apigen.ModelCatalogStatusOriginBundled
	}
	if t, ok := modelsdev.ParseTime(st.FetchedAt); ok {
		view.FetchedAt = t
	}
	if t, ok := modelsdev.ParseTime(st.LastCheckedAt); ok {
		view.LastCheckedAt = &t
	}
	if st.ETag != "" {
		view.Etag = &st.ETag
	}
	if st.Note != "" {
		view.Note = &st.Note
	}
	return view
}

// RefreshModelCatalog performs the one explicit request on the catalog's
// behalf. 404 when no URL is configured (the operation does not exist);
// 502 typed — unreachable, or refused because what came back must not
// be trusted. A failure keeps the active snapshot and the status says so.
func (s *Server) RefreshModelCatalog(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.RefreshCatalog(r.Context())
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, catalogStatusView(st))
	case errors.Is(err, providers.ErrCatalogDisabled):
		writeError(w, http.StatusNotFound, "not_found", "no model catalog URL is configured; the refresh is disabled")
	case errors.Is(err, modelsdev.ErrUnreachable):
		writeError(w, http.StatusBadGateway, "catalog_unreachable", err.Error())
	case errors.Is(err, modelsdev.ErrRefused):
		writeError(w, http.StatusBadGateway, "catalog_invalid", err.Error())
	default:
		// A fetched document that could not be cached: nothing changed on our
		// side, and the error names the cache path — the client sees it.
		writeError(w, http.StatusBadGateway, "catalog_unreachable", err.Error())
	}
}

// writeDiscoveryError maps discovery failures for the read/refresh
// surfaces: 404 unknown provider; 502 credential-unavailable when the
// keyring cannot be resolved; 502 typed provider failure otherwise.
func (s *Server) writeDiscoveryError(w http.ResponseWriter, err error) {
	if providers.IsUnknown(err) {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	if errors.Is(err, providers.ErrKeyringUnavailable) {
		writeProviderError(w, http.StatusBadGateway, "credential_unavailable", "the stored credential could not be retrieved from the OS keyring (is it running and unlocked?)", apigen.ProviderFailureReason("credential_unavailable"))
		return
	}
	if reason := providers.ReasonOf(err); reason != "" {
		writeProviderError(w, http.StatusBadGateway, "provider_failure", err.Error(), apigen.ProviderFailureReason(reason))
		return
	}
	writeError(w, http.StatusInternalServerError, "internal", "model discovery failed")
}
