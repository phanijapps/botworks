package connectorworker

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
)

// AppAssociation reports eligible launch registrations and the revision for account creation.
func (m *Lifecycle) AppAssociation(ctx context.Context, id string) (operator.ConnectorAppAssociation, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorAppAssociation{}, err
	}
	return m.appAssociation(ctx, raw, id)
}
func (m *Lifecycle) appAssociation(ctx context.Context, raw *snapshot, id string) (operator.ConnectorAppAssociation, error) {
	out := operator.ConnectorAppAssociation{Launches: []operator.ConnectorAssociationLaunch{}, ConnectionIds: []string{}, Blockers: []string{}}
	entry, ok := raw.Apps[id]
	if !ok {
		return out, ErrLifecycleMissing
	}
	definition := raw.Definitions[entry.Definition]
	out.OauthSupported = definition.OAuth != nil
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return out, err
	}
	for _, lid := range slices.Sorted(maps.Keys(raw.Launches)) {
		launch := raw.Launches[lid]
		if launch.Definition == entry.Definition {
			out.Launches = append(out.Launches, operator.ConnectorAssociationLaunch{Id: lid, Approved: launch.Approved, Detached: policy.Detached["launch:"+lid]})
		}
	}
	for _, cid := range slices.Sorted(maps.Keys(raw.Connections)) {
		if raw.Connections[cid].App == id {
			out.ConnectionIds = append(out.ConnectionIds, cid)
		}
	}
	out.Paused = new(policy.Detached["app_pause:"+id])
	out.Retired = new(policy.Detached["app:"+id])
	if reader, ok := m.ledger.(interface {
		latestScopedOperation(context.Context, string, string) (string, error)
	}); ok {
		if receipt, e := reader.latestScopedOperation(ctx, "app", id); e == nil {
			out.LatestOperationId = receiptField(receipt)
		}
		for i := range out.Launches {
			if receipt, e := reader.latestScopedOperation(ctx, "launch", out.Launches[i].Id); e == nil {
				out.Launches[i].LatestOperationId = receiptField(receipt)
			}
		}
	}
	if policy.Detached["app:"+id] || policy.Detached["app_pause:"+id] {
		out.Blockers = append(out.Blockers, "app_unavailable")
	}
	if !slices.ContainsFunc(out.Launches, func(l operator.ConnectorAssociationLaunch) bool { return !l.Detached }) {
		out.Blockers = append(out.Blockers, "launch_unavailable")
	}
	if pkg, err := installedPackage(m.packages.home, raw, id); err == nil {
		if readActionOnly(pkg.descriptor) {
			out.Blockers = append(out.Blockers, "single_managed_connection")
		}
	} else if packageBacked(m.packages.home, raw, id) {
		out.Blockers = append(out.Blockers, "package_integrity_failed")
	}
	out.Editable = len(out.Blockers) == 0
	out.Revision, err = lifecycleHash([]any{entry, definition, out.Launches, out.ConnectionIds, out.Blockers})
	return out, err
}

// CreateConnection registers a stopped account. No credential or worker authority is issued.
func (m *Lifecycle) CreateConnection(ctx context.Context, appID string, input operator.ConnectorConnectionRegistration) (operator.ConnectorAppAssociation, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorAppAssociation{}, err
	}
	view, err := m.appAssociation(ctx, raw, appID)
	if err != nil {
		return view, err
	}
	if view.Revision != input.Revision {
		return view, ErrLifecycleStale
	}
	if !view.Editable {
		return view, ErrLifecycleBlocked
	}
	id := input.ConnectionId
	if !identifier.MatchString(id) || !slices.ContainsFunc(view.Launches, func(l operator.ConnectorAssociationLaunch) bool { return l.Id == input.LaunchId && !l.Detached }) {
		return view, ErrLifecycleInvalid
	}
	if _, ok := raw.Connections[id]; ok || raw.Apps[id].Definition != "" || raw.Definitions[id].Version != 0 || raw.Launches[id].Definition != "" {
		return view, ErrLifecycleConflict
	}
	history, err := readAuthority(m.packages.home)
	if err != nil {
		return view, err
	}
	if history.Connections[id].Generation != 0 {
		return view, ErrLifecycleConflict
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return view, err
	}
	if policy.Cutoffs[id].Generation != 0 {
		return view, ErrLifecycleConflict
	}
	account := uxValue(input.ProviderAccountId)
	if view.OauthSupported && !providerID(account) || !view.OauthSupported && account != "" {
		return view, ErrLifecycleInvalid
	}
	for _, record := range raw.Connections {
		if account != "" && record.App == appID && record.ExpectedAccount == account {
			return view, ErrLifecycleConflict
		}
	}
	if raw.Connections == nil {
		raw.Connections = map[string]connection{}
	}
	raw.Connections[id] = connection{App: appID, Launch: input.LaunchId, ExpectedAccount: account, SetupPending: view.OauthSupported, Generation: 1, Grants: worker.ConnectorWorkerCapabilities{EventTypes: []worker.ConnectorWorkerEventType{}, JobKinds: []worker.ConnectorWorkerJobKind{}}, Limits: worker.ConnectorWorkerLimits{EventBytes: 4096, ReplyBytes: 512, PendingEvents: 4, PendingJobs: 4, LeaseSeconds: 30, DrainSeconds: 10, RetentionSeconds: 90000, MaxExecuteAttempts: 1}}
	if err = saveManagedRegistration(m.packages.home, raw); err != nil {
		return view, err
	}
	return m.appAssociation(ctx, raw, appID)
}

// Association describes configured routes and grants. Changes require a stopped and drained connection.
func (m *Lifecycle) Association(ctx context.Context, id string) (operator.ConnectorAssociationView, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorAssociationView{}, err
	}
	return m.association(ctx, raw, id)
}
func (m *Lifecycle) association(ctx context.Context, raw *snapshot, id string) (operator.ConnectorAssociationView, error) {
	out := operator.ConnectorAssociationView{Routes: []operator.ConnectorRouteDraft{}, ActionGrants: []operator.ConnectorActionGrantDraft{}, Blockers: []string{}}
	record, ok := raw.Connections[id]
	if !ok {
		return out, ErrLifecycleMissing
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return out, err
	}
	if policy.Cutoffs[id].Retired || policy.Detached["app:"+record.App] || policy.Detached["launch:"+record.Launch] {
		out.Blockers = append(out.Blockers, "connection_retired")
	}
	if record.Enabled && !policy.blocked(id, record) {
		out.Blockers = append(out.Blockers, "disable_connection_first")
	}
	if m.managed != nil && m.managed.processes[id] != nil {
		out.Blockers = append(out.Blockers, "worker_stopping")
	}
	impact, err := m.ledger.previewLifecycle(ctx, raw, operator.ConnectorLifecycleInput{Action: operator.Disable, Scope: operator.Connection, TargetId: id})
	if err != nil {
		return out, err
	}
	for _, i := range impact.Affected {
		if i.PendingEvents > 0 || i.PendingJobs > 0 || i.BegunJobs > 0 || len(i.UnknownJobs) > 0 {
			out.Blockers = append(out.Blockers, "unsettled_work")
			break
		}
	}
	catalog := registrationCatalog(raw, record.App)
	if pkg, err := installedPackage(m.packages.home, raw, record.App); err == nil {
		if readActionOnly(pkg.descriptor) {
			out.Blockers = append(out.Blockers, "managed_activation_selects_agent")
		}
		catalog.Source = "reviewed_package"
		catalog.EventTypes = []operator.ConnectorWorkerEventType{}
		catalog.JobKinds = []operator.ConnectorWorkerJobKind{}
		for _, event := range pkg.descriptor.EventTypes {
			catalog.EventTypes = append(catalog.EventTypes, operator.ConnectorWorkerEventType(event))
		}
		for _, job := range pkg.descriptor.JobKinds {
			catalog.JobKinds = append(catalog.JobKinds, operator.ConnectorWorkerJobKind(job))
		}
	} else if packageBacked(m.packages.home, raw, record.App) {
		out.Blockers = append(out.Blockers, "package_integrity_failed")
	}
	out.Catalog = *catalog
	for _, rid := range slices.Sorted(maps.Keys(raw.Routes)) {
		r := raw.Routes[rid]
		if r.Connection == id {
			out.Routes = append(out.Routes, operator.ConnectorRouteDraft{Id: rid, Agent: r.Agent, Enabled: r.Enabled, EventType: operator.ConnectorWorkerEventType(r.Event), Match: r.Match, SessionPolicy: r.Session, ReplyMode: r.Reply})
		}
	}
	for _, g := range record.ActionGrants {
		out.ActionGrants = append(out.ActionGrants, operator.ConnectorActionGrantDraft{Operation: operator.ConnectorWorkerActionVersion{Name: g.Operation.Name, Version: g.Operation.Version}, Agent: g.Agent, Scope: g.Scope})
	}
	out.Editable = len(out.Blockers) == 0
	out.Revision, err = lifecycleHash([]any{record, raw.Definitions[raw.Apps[record.App].Definition], out.Routes, out.ActionGrants, out.Blockers, impact.Revision})
	return out, err
}

// PreviewAssociation validates the exact replacement without writing registrations.
func (m *Lifecycle) PreviewAssociation(ctx context.Context, id string, input operator.ConnectorAssociationEdit) (operator.ConnectorAssociationEdit, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return input, err
	}
	view, err := m.association(ctx, raw, id)
	if err != nil {
		return input, err
	}
	if input.Revision != view.Revision {
		return input, ErrLifecycleStale
	}
	if !view.Editable {
		return input, ErrLifecycleBlocked
	}
	if err = m.validateAssociation(ctx, raw, id, view.Catalog, input); err != nil {
		return input, err
	}
	input.Revision, err = associationApproval(view.Revision, input)
	return input, err
}
func associationApproval(revision string, input operator.ConnectorAssociationEdit) (string, error) {
	return lifecycleHash([]any{revision, input.Routes, input.ActionGrants})
}

// ApplyAssociation commits the confirmed preview. Existing credentials are revoked by generation.
func (m *Lifecycle) ApplyAssociation(ctx context.Context, id string, input operator.ConnectorAssociationEdit) (operator.ConnectorAssociationView, error) {
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, err := m.worker.read()
	if err != nil {
		return operator.ConnectorAssociationView{}, err
	}
	view, err := m.association(ctx, raw, id)
	if err != nil {
		return view, err
	}
	approval, err := associationApproval(view.Revision, input)
	if err != nil {
		return view, err
	}
	if approval != input.Revision {
		return view, ErrLifecycleStale
	}
	if !view.Editable {
		return view, ErrLifecycleBlocked
	}
	if err = m.validateAssociation(ctx, raw, id, view.Catalog, input); err != nil {
		return view, err
	}
	record := raw.Connections[id]
	if view.Catalog.Source == "registration" {
		entry := raw.Apps[record.App]
		approved := worker.ConnectorWorkerCapabilities{EventTypes: []worker.ConnectorWorkerEventType{}, JobKinds: []worker.ConnectorWorkerJobKind{}}
		for _, event := range view.Catalog.EventTypes {
			approved.EventTypes = append(approved.EventTypes, worker.ConnectorWorkerEventType(event))
		}
		for _, job := range view.Catalog.JobKinds {
			approved.JobKinds = append(approved.JobKinds, worker.ConnectorWorkerJobKind(job))
		}
		entry.AssociationCapabilities = &approved
		raw.Apps[record.App] = entry
	}
	generation := record.Generation
	for rid, r := range raw.Routes {
		if r.Connection == id {
			generation = max(generation, r.Revision)
			delete(raw.Routes, rid)
		}
	}
	for _, g := range record.ActionGrants {
		generation = max(generation, g.Revision)
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return view, err
	}
	generation = max(generation, policy.Cutoffs[id].Generation) + 1
	if !positive(generation) {
		return view, ErrLifecycleConflict
	}
	record.Enabled = false
	record.Generation = generation
	record.ActionGrants = nil
	record.Grants = worker.ConnectorWorkerCapabilities{EventTypes: []worker.ConnectorWorkerEventType{}, JobKinds: []worker.ConnectorWorkerJobKind{}}
	if raw.Routes == nil {
		raw.Routes = map[string]route{}
	}
	for _, r := range input.Routes {
		raw.Routes[r.Id] = route{Connection: id, Revision: generation, Enabled: r.Enabled, Event: worker.ConnectorWorkerEventType(r.EventType), Match: r.Match, Agent: r.Agent, Session: r.SessionPolicy, Reply: r.ReplyMode}
		if r.Enabled && !slices.Contains(record.Grants.EventTypes, worker.ConnectorWorkerEventType(r.EventType)) {
			record.Grants.EventTypes = append(record.Grants.EventTypes, worker.ConnectorWorkerEventType(r.EventType))
		}
		if r.Enabled && r.ReplyMode == "same_origin" && !slices.Contains(record.Grants.JobKinds, worker.Reply) {
			record.Grants.JobKinds = append(record.Grants.JobKinds, worker.Reply)
		}
	}
	for _, g := range input.ActionGrants {
		record.ActionGrants = append(record.ActionGrants, actionGrant{Operation: worker.ConnectorWorkerActionVersion{Name: g.Operation.Name, Version: g.Operation.Version}, Agent: g.Agent, Scope: g.Scope, Revision: generation})
	}
	if len(record.ActionGrants) > 0 {
		record.Grants.JobKinds = append(record.Grants.JobKinds, worker.Action)
	}
	raw.Connections[id] = record
	for key, credential := range raw.Credentials {
		if credential.Connection == id {
			delete(raw.Credentials, key)
		}
	}
	if err = saveManagedRegistration(m.packages.home, raw); err != nil {
		return view, err
	}
	return m.association(ctx, raw, id)
}
func (m *Lifecycle) validateAssociation(ctx context.Context, raw *snapshot, id string, catalog operator.ConnectorCapabilityCatalog, input operator.ConnectorAssociationEdit) error {
	if input.Routes == nil || input.ActionGrants == nil || len(input.Routes) > 64 || len(input.ActionGrants) > 128 {
		return ErrLifecycleInvalid
	}
	resolve := m.worker.intake.policy.Resolve
	if resolve == nil {
		return ErrLifecycleInvalid
	}
	validAgent := func(name string) bool {
		if !identifier.MatchString(name) {
			return false
		}
		resolved, _, ok := resolve(ctx, name)
		return ok && resolved == name
	}
	seen := map[string]bool{}
	for i, r := range input.Routes {
		if !identifier.MatchString(r.Id) || seen[r.Id] || !validAgent(r.Agent) || !slices.Contains(catalog.EventTypes, r.EventType) || r.ReplyMode == "same_origin" && !slices.Contains(catalog.JobKinds, operator.ConnectorWorkerJobKind("reply")) {
			return ErrLifecycleInvalid
		}
		if existing, ok := raw.Routes[r.Id]; ok && existing.Connection != id {
			return ErrLifecycleConflict
		}
		row := route{Connection: id, Revision: 1, Enabled: r.Enabled, Event: worker.ConnectorWorkerEventType(r.EventType), Match: r.Match, Agent: r.Agent, Session: r.SessionPolicy, Reply: r.ReplyMode}
		if !row.valid() {
			return ErrLifecycleInvalid
		}
		seen[r.Id] = true
		for _, other := range input.Routes[:i] {
			if r.Enabled && other.Enabled && r.EventType == other.EventType && overlappingRoutes(r.Match, other.Match) {
				return ErrLifecycleConflict
			}
		}
	}
	seenGrants := map[operator.ConnectorActionGrantDraft]bool{}
	for _, g := range input.ActionGrants {
		if seenGrants[g] || !validAgent(g.Agent) || !identifier.MatchString(g.Scope) || !slices.Contains(catalog.JobKinds, operator.ConnectorWorkerJobKind("action")) || !slices.ContainsFunc(catalog.Actions, func(a operator.ConnectorDeclaredAction) bool { return a.Operation == g.Operation && a.Effect == "read" }) {
			return ErrLifecycleInvalid
		}
		seenGrants[g] = true
	}
	return nil
}
func overlappingRoutes(a, b map[string]string) bool {
	for key, v := range a {
		if other, ok := b[key]; ok && other != v {
			return false
		}
	}
	return true
}

func (l *sqliteLedger) latestScopedOperation(ctx context.Context, scope, id string) (string, error) {
	var result string
	err := l.db.QueryRowContext(ctx, `SELECT operation_id FROM connector_lifecycle_operations WHERE json_extract(body,'$.preview.input.scope')=? AND json_extract(body,'$.preview.input.target_id')=? ORDER BY rowid DESC LIMIT 1`, scope, id).Scan(&result)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return result, err
}

// A missing or changed imported package cannot acquire manual-registration permissions.
func packageBacked(home string, raw *snapshot, appID string) bool {
	if raw.Apps[appID].Package != nil {
		return true
	}
	path, err := filepath.Rel(filepath.Join(home, "connectors"), raw.Launches[appID].Executable)
	return err == nil && strings.HasPrefix(filepath.ToSlash(path), appID+"/")
}
