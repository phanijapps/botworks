package connectorworker

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
)

// Inventory projects the registered accounts and their redacted operator state.
func (m *Lifecycle) Inventory(ctx context.Context) (operator.ConnectorInventory, error) {
	view := operator.ConnectorInventory{Apps: []operator.ConnectorInventoryApp{}}
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	raw, current, policy, err := m.inventorySnapshot(ctx)
	if err != nil {
		return view, err
	}
	if err := m.worker.enforceSetupGrants(ctx, current); err != nil {
		return view, err
	}
	latest, err := m.ledger.latestConnectionOperations(ctx, slices.Sorted(maps.Keys(current.Connections)))
	if err != nil {
		return view, err
	}
	readiness := m.readReadiness(ctx, raw)
	resume := map[string]resumeIntent{}
	if store, err := m.resumeStore(); err == nil {
		resume, err = store.resumeIntents(ctx)
		if err != nil {
			return view, err
		}
	}
	connections := map[string][]operator.ConnectorInventoryConnection{}
	for _, id := range slices.Sorted(maps.Keys(current.Connections)) {
		record := current.Connections[id]
		out := operator.ConnectorInventoryConnection{
			Id: id, Enabled: record.Enabled, Retired: policy.Cutoffs[id].Retired || policy.Detached["app:"+record.App],
			AppPaused: policy.Detached["app_pause:"+record.App], WorkerStatus: m.worker.inventoryWorkerStatus(current, id),
			OauthSupported: current.Definitions[current.Apps[record.App].Definition].OAuth != nil,
			Routes:         []operator.ConnectorInventoryRoute{}, ActionGrants: []operator.ConnectorInventoryActionGrant{},
			LatestOperationId: receiptField(latest[id]),
		}
		if intent, ok := resume[id]; ok {
			out.Resume = m.resumeProjection(intent, out)
		}
		if t, err := resolveSetup(raw, "connection", id); err == nil {
			out.ConfigurationStatus = new(readiness.configuration(t))
			out.Authorization = readiness.authorization(t)
			source := operator.ConnectorInventoryConnectionEventSource("unmanaged")
			if t.def.OAuth != nil {
				source = "unconfigured"
			}
			out.EventSource = &source
		}
		if m.managed != nil && m.managed.ctx.Err() == nil && !out.Retired && !out.AppPaused && !policy.Detached["launch:"+record.Launch] && out.WorkerStatus != "manifest_received" {
			if pkg, err := installedReadPackage(m.packages.home, raw, id); err == nil {
				out.Activation = activationOffer(pkg.descriptor, pkg.treeDigest != "")
			}
		}
		for _, routeID := range slices.Sorted(maps.Keys(current.Routes)) {
			route := current.Routes[routeID]
			if route.Connection != id {
				continue
			}
			status, reason := availability(out, slices.Contains(record.Grants.EventTypes, route.Event), m.worker.negotiatedCapability(current, id, func(c worker.ConnectorWorkerCapabilities) bool { return slices.Contains(c.EventTypes, route.Event) }))
			if !route.Enabled {
				status = new(operator.ConnectorAvailabilityStatus("blocked"))
				reason = new(operator.ConnectorAvailabilityReason("route_disabled"))
			}
			out.Routes = append(out.Routes, operator.ConnectorInventoryRoute{AvailabilityStatus: status, UnavailableReason: reason,
				Id: routeID, Enabled: route.Enabled, Agent: route.Agent, EventType: operator.ConnectorWorkerEventType(route.Event),
				Match: route.Match, SessionPolicy: operator.ConnectorInventoryRouteSessionPolicy(route.Session),
				ReplyMode: operator.ConnectorInventoryRouteReplyMode(route.Reply),
			})
		}
		capabilities := connectionCapabilities(current, id)
		for _, grant := range record.ActionGrants {
			status, reason := availability(out, hasAction(capabilities, grant.Operation), m.worker.negotiatedCapability(current, id, func(c worker.ConnectorWorkerCapabilities) bool { return hasAction(c, grant.Operation) }))
			out.ActionGrants = append(out.ActionGrants, operator.ConnectorInventoryActionGrant{AvailabilityStatus: status, UnavailableReason: reason,
				Agent: grant.Agent, Scope: grant.Scope, Effective: record.Enabled && hasAction(capabilities, grant.Operation),
				Operation: operator.ConnectorWorkerActionVersion{Name: grant.Operation.Name, Version: grant.Operation.Version},
			})
		}
		connections[record.App] = append(connections[record.App], out)
	}
	for _, id := range slices.Sorted(maps.Keys(current.Apps)) {
		if policy.Detached["app:"+id] && len(connections[id]) == 0 {
			continue
		}
		items := connections[id]
		if items == nil {
			items = []operator.ConnectorInventoryConnection{}
		}
		app := operator.ConnectorInventoryApp{Id: id, Label: current.Definitions[current.Apps[id].Definition].Label, Connections: items}
		app.Catalog = registrationCatalog(raw, id)
		if t, err := resolveSetup(raw, "app", id); err == nil {
			app.ConfigurationStatus = new(readiness.configuration(t))
		}
		m.projectPackage(raw, id, &app)
		view.Apps = append(view.Apps, app)
	}
	return view, nil
}

// Summaries returns only app identity and effective enabled state for ordinary clients.
func (m *Lifecycle) Summaries(ctx context.Context) (operator.ConnectorSummaryList, error) {
	view := operator.ConnectorSummaryList{Apps: []operator.ConnectorSummary{}}
	m.worker.mu.Lock()
	defer m.worker.mu.Unlock()
	_, current, policy, err := m.inventorySnapshot(ctx)
	if err != nil {
		return view, err
	}
	registered := map[string]bool{}
	enabled := map[string]bool{}
	accounts := map[string][]string{}
	resume := map[string]resumeIntent{}
	if store, err := m.resumeStore(); err == nil {
		resume, err = store.resumeIntents(ctx)
		if err != nil {
			return view, err
		}
	}
	for cid, record := range current.Connections {
		accounts[record.App] = append(accounts[record.App], cid)
		registered[record.App] = true
		enabled[record.App] = enabled[record.App] || record.Enabled
	}
	for _, id := range slices.Sorted(maps.Keys(current.Apps)) {
		if policy.Detached["app:"+id] && !registered[id] {
			continue
		}
		out := operator.ConnectorSummary{Id: id, Label: current.Definitions[current.Apps[id].Definition].Label, Enabled: enabled[id]}
		if len(accounts[id]) == 1 {
			cid := accounts[id][0]
			if intent, ok := resume[cid]; ok {
				record := current.Connections[cid]
				status := m.resumeProjection(intent, operator.ConnectorInventoryConnection{Id: cid, Enabled: record.Enabled, Retired: policy.Cutoffs[cid].Retired || policy.Detached["app:"+id], AppPaused: policy.Detached["app_pause:"+id], WorkerStatus: m.worker.inventoryWorkerStatus(current, cid)})
				out.DesiredEnabled = &status.DesiredEnabled
				out.RuntimeState = new(operator.ConnectorSummaryRuntimeState(status.State))
			}
		}
		view.Apps = append(view.Apps, out)
	}
	return view, nil
}

// inventorySnapshot requires the worker lock and applies the current lifecycle policy.
func (m *Lifecycle) inventorySnapshot(ctx context.Context) (*snapshot, *snapshot, accessPolicy, error) {
	raw, err := m.worker.read()
	if err != nil && m.packages != nil && packageSnapshotMissing(m.packages.home) {
		raw, err = initialPackageSnapshot(m.packages.home)
	}
	if err != nil {
		return nil, nil, accessPolicy{}, err
	}
	policy, err := m.ledger.lifecycleAccess(ctx)
	if err != nil {
		return nil, nil, accessPolicy{}, err
	}
	return raw, m.worker.effectiveManaged(ctx, raw, policy), policy, nil
}

func (s *service) inventoryWorkerStatus(current *snapshot, id string) operator.ConnectorInventoryConnectionWorkerStatus {
	if !current.Connections[id].Enabled {
		return "disabled"
	}
	if s.suspendAdmissions {
		return "listener_off"
	}
	for key := range current.active {
		if _, announced := s.manifests[key]; key.connection == id && announced {
			return "manifest_received"
		}
	}
	return "awaiting_announcement"
}

func (l *sqliteLedger) latestConnectionOperations(ctx context.Context, ids []string) (map[string]string, error) {
	result := map[string]string{}
	if len(ids) == 0 {
		return result, nil
	}
	targets, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT recent.connection, op.operation_id FROM (
		SELECT requested.value AS connection, max(operations.rowid) AS last_row
		FROM connector_lifecycle_operations operations, json_each(operations.body, '$.affected') impact
		JOIN json_each(?) requested ON requested.value = json_extract(impact.value, '$.connection_id')
		GROUP BY requested.value
		) recent JOIN connector_lifecycle_operations op ON op.rowid = recent.last_row`, string(targets))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, operation string
		if err := rows.Scan(&id, &operation); err != nil {
			return nil, err
		}
		result[id] = operation
	}
	return result, rows.Err()
}
