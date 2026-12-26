package connectorworker

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	operator "zbot/daemon/server/apigen"
	worker "zbot/daemon/server/apigen/worker"
)

type readinessSnapshot struct {
	settings map[string]setupSettings
	links    map[string]accountLink
	now      int64
	known    bool
}
type readinessReader interface {
	readinessSnapshot(context.Context, []string, []string) (readinessSnapshot, error)
}

func (l *sqliteLedger) readinessSnapshot(ctx context.Context, keys, ids []string) (readinessSnapshot, error) {
	out := readinessSnapshot{settings: map[string]setupSettings{}, links: map[string]accountLink{}, now: l.clockMillis()}
	raw, err := json.Marshal(keys)
	if err != nil {
		return out, err
	}
	rows, err := l.db.QueryContext(ctx, `SELECT scope,body FROM connector_setup_settings WHERE scope IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var key string
		var body []byte
		var value setupSettings
		if err = rows.Scan(&key, &body); err != nil {
			rows.Close()
			return out, err
		}
		if err = json.Unmarshal(body, &value); err != nil {
			rows.Close()
			return out, err
		}
		out.settings[key] = value
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	raw, err = json.Marshal(ids)
	if err != nil {
		return out, err
	}
	rows, err = l.db.QueryContext(ctx, `SELECT connection_id,body FROM connector_setup_links WHERE connection_id IN (SELECT value FROM json_each(?))`, string(raw))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var body []byte
		var value accountLink
		if err = rows.Scan(&id, &body); err != nil {
			return out, err
		}
		if err = json.Unmarshal(body, &value); err != nil {
			return out, err
		}
		out.links[id] = value
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	out.known = true
	return out, nil
}
func (m *Lifecycle) readReadiness(ctx context.Context, current *snapshot) readinessSnapshot {
	reader, ok := m.ledger.(readinessReader)
	if !ok {
		return readinessSnapshot{}
	}
	keys := make([]string, 0, len(current.Apps)+len(current.Connections))
	ids := slices.Sorted(maps.Keys(current.Connections))
	for id := range current.Apps {
		keys = append(keys, "app:"+id)
	}
	for _, id := range ids {
		keys = append(keys, "connection:"+id)
	}
	out, err := reader.readinessSnapshot(ctx, keys, ids)
	if err != nil {
		return readinessSnapshot{}
	}
	return out
}
func (r readinessSnapshot) settingsFor(key string) setupSettings {
	if v, ok := r.settings[key]; ok {
		return v
	}
	return setupSettings{Revision: "initial", Values: map[string]any{}, Refs: map[string]string{}}
}
func (r readinessSnapshot) configuration(t setupTarget) operator.ConnectorConfigurationStatus {
	required := false
	for _, f := range t.def.Fields {
		if f.Scope == t.scope && flag(f.Required) {
			required = true
			break
		}
	}
	if !required {
		return "not_required"
	}
	if !r.known {
		return "unknown"
	}
	state := r.settingsFor(t.key)
	for _, f := range t.def.Fields {
		if f.Scope != t.scope || !flag(f.Required) {
			continue
		}
		if f.Kind == "secret_reference" {
			if state.Refs[f.Key] == "" {
				return "incomplete"
			}
		} else if !validFieldValue(f, state.Values[f.Key]) {
			return "incomplete"
		}
	}
	return "complete"
}
func setupLinkStamp(t setupTarget, a, c setupSettings) (string, error) {
	return lifecycleHash([]any{t.id, t.appID, t.definitionID, t.record.Generation, t.record.ExpectedAccount, t.def, a.Revision, c.Revision})
}
func (r readinessSnapshot) authorization(t setupTarget) *operator.ConnectorInventoryConnectionAuthorization {
	if t.def.OAuth == nil && !t.record.oAuthRequired {
		return new(operator.ConnectorInventoryConnectionAuthorization("unmanaged"))
	}
	if !r.known {
		return nil
	}
	link := r.links[t.id]
	status := operator.ConnectorInventoryConnectionAuthorization("unlinked")
	stamp, err := setupLinkStamp(t, r.settingsFor("app:"+t.appID), r.settingsFor(t.key))
	if err != nil {
		return nil
	}
	switch {
	case link.Revoked:
		status = "revoked"
	case t.def.OAuth == nil || link.Reconnect || link.Ref != "" && link.Stamp != stamp:
		status = "reconnect_required"
	case link.Ref == "":
	case link.Expires <= r.now:
		status = "expired"
	default:
		status = "linked"
	}
	return &status
}
func (m *Lifecycle) projectPackage(raw *snapshot, id string, out *operator.ConnectorInventoryApp) {
	entry := raw.Apps[id]
	if entry.Package != nil {
		out.ApprovedSource = &entry.Package.Source
	}
	out.SourceIntegrity = new(operator.ConnectorInventoryAppSourceIntegrity("unavailable"))
	out.GuideStatus = new(operator.ConnectorInventoryAppGuideStatus("unavailable"))
	if m.packages == nil {
		return
	}
	pkg, err := installedPackage(m.packages.home, raw, id)
	if err != nil {
		if errors.Is(err, ErrPackageIntegrity) {
			out.SourceIntegrity = new(operator.ConnectorInventoryAppSourceIntegrity("changed"))
		}
		return
	}
	out.Version = &pkg.descriptor.Version
	if entry.Package == nil {
		out.SourceIntegrity = new(operator.ConnectorInventoryAppSourceIntegrity("legacy"))
	} else {
		out.SourceIntegrity = new(operator.ConnectorInventoryAppSourceIntegrity("verified"))
		out.Ux = pkg.descriptor.Ux
	}
	doc, status := packageDocumentation(m.packages.home, pkg, entry.Package)
	out.Documentation = doc
	out.GuideStatus = &status
	events := make([]operator.ConnectorWorkerEventType, 0, len(pkg.descriptor.EventTypes))
	for _, event := range pkg.descriptor.EventTypes {
		events = append(events, operator.ConnectorWorkerEventType(event))
	}
	jobs := make([]operator.ConnectorWorkerJobKind, 0, len(pkg.descriptor.JobKinds))
	for _, job := range pkg.descriptor.JobKinds {
		jobs = append(jobs, operator.ConnectorWorkerJobKind(job))
	}
	out.Catalog = &operator.ConnectorCapabilityCatalog{Source: "reviewed_package", Actions: declaredActions(pkg.descriptor.Setup), EventTypes: events, JobKinds: jobs}
}
func registrationCatalog(raw *snapshot, id string) *operator.ConnectorCapabilityCatalog {
	out := &operator.ConnectorCapabilityCatalog{Source: "registration", Actions: declaredActions(raw.Definitions[raw.Apps[id].Definition]), EventTypes: []operator.ConnectorWorkerEventType{}, JobKinds: []operator.ConnectorWorkerJobKind{}}
	if approved := raw.Apps[id].AssociationCapabilities; approved != nil {
		for _, event := range approved.EventTypes {
			out.EventTypes = append(out.EventTypes, operator.ConnectorWorkerEventType(event))
		}
		for _, job := range approved.JobKinds {
			out.JobKinds = append(out.JobKinds, operator.ConnectorWorkerJobKind(job))
		}
	}
	for _, record := range raw.Connections {
		if record.App != id {
			continue
		}
		for _, event := range record.Grants.EventTypes {
			v := operator.ConnectorWorkerEventType(event)
			if !slices.Contains(out.EventTypes, v) {
				out.EventTypes = append(out.EventTypes, v)
			}
		}
		for _, job := range record.Grants.JobKinds {
			v := operator.ConnectorWorkerJobKind(job)
			if !slices.Contains(out.JobKinds, v) {
				out.JobKinds = append(out.JobKinds, v)
			}
		}
	}
	slices.Sort(out.EventTypes)
	slices.Sort(out.JobKinds)
	return out
}
func (s *service) negotiatedCapability(current *snapshot, id string, match func(worker.ConnectorWorkerCapabilities) bool) bool {
	for key := range current.active {
		if key.connection == id && match(intersect(s.manifests[key], connectionCapabilities(current, id))) {
			return true
		}
	}
	return false
}
func availability(out operator.ConnectorInventoryConnection, granted, negotiated bool) (*operator.ConnectorAvailabilityStatus, *operator.ConnectorAvailabilityReason) {
	status := operator.ConnectorAvailabilityStatus("blocked")
	var reason operator.ConnectorAvailabilityReason
	switch {
	case out.Retired:
		reason = "connection_retired"
	case out.AppPaused:
		reason = "app_paused"
	case !out.Enabled:
		reason = "connection_disabled"
	case out.WorkerStatus == "listener_off":
		reason = "listener_off"
	case out.WorkerStatus == "awaiting_announcement":
		status = "configured"
		reason = "worker_unannounced"
	case !granted:
		reason = "scope_not_granted"
	case !negotiated:
		status = "configured"
		reason = "capability_unnegotiated"
	default:
		status = "eligible"
		return &status, nil
	}
	return &status, &reason
}
