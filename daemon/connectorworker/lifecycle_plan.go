package connectorworker

import (
	"context"
	"database/sql"
	"slices"
	"strings"

	operator "zbot/daemon/server/apigen"
)

type cutoff struct {
	Connection, App, Launch string
	Generation              int
	Retired                 bool
	Drain                   int64
}

type accessPolicy struct {
	Cutoffs  map[string]cutoff
	Detached map[string]bool
}

func (p accessPolicy) blocked(id string, record connection) bool {
	cut := p.Cutoffs[id]
	return cut.Retired || cut.Generation != 0 && record.Generation <= cut.Generation ||
		p.Detached["app:"+record.App] || p.Detached["app_pause:"+record.App] || p.Detached["launch:"+record.Launch]
}

func (p accessPolicy) effective(raw *snapshot) *snapshot {
	current := *raw
	current.Connections = make(map[string]connection, len(raw.Connections))
	current.active = make(map[workerKey]struct{}, len(raw.active))
	for id, record := range raw.Connections {
		if p.blocked(id, record) {
			record.Enabled = false
		}
		current.Connections[id] = record
	}
	for key := range raw.active {
		if current.Connections[key.connection].Enabled {
			current.active[key] = struct{}{}
		}
	}
	return &current
}

func currentImpact(id string, record connection) operator.ConnectorLifecycleImpact {
	return operator.ConnectorLifecycleImpact{ConnectionId: id, AppId: record.App, LaunchId: record.Launch,
		Generation: record.Generation, Routes: []string{}, UnknownJobs: []string{}}
}

func lifecyclePlan(ctx context.Context, tx *sql.Tx, current *snapshot, input operator.ConnectorLifecycleInput) (operator.ConnectorLifecyclePreview, error) {
	plan := operator.ConnectorLifecyclePreview{Input: input, Affected: []operator.ConnectorLifecycleImpact{},
		Blockers: []string{}, ManagedFiles: []string{}, Cleanup: []operator.ConnectorLifecycleCleanup{}}
	policy, err := readAccessPolicy(ctx, tx)
	if err != nil {
		return plan, err
	}
	affected, err := selectLifecycleScope(current, policy, input)
	if err != nil {
		return plan, err
	}
	resumeRevisions := map[string]string{}
	for _, id := range affected {
		var revision string
		err := tx.QueryRowContext(ctx, `SELECT json_extract(body,'$.Revision') FROM connector_resume_intents WHERE connection_id=?`, id).Scan(&revision)
		if err != nil && err != sql.ErrNoRows {
			return plan, err
		}
		if revision != "" {
			resumeRevisions[id] = revision
		}
		record := current.Connections[id]
		prior := policy.Cutoffs[id]
		if record.Generation == 0 {
			record.App, record.Launch, record.Generation = prior.App, prior.Launch, prior.Generation
		}
		// A registration can disappear after newer work was accepted. The
		// ledger high-water mark makes a destructive preview cover that work.
		var acceptedGeneration int
		scope := integrationReceiptKey(id, "").scope
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(max(generation),0) FROM (
			SELECT json_extract(binding,'$.Generation') AS generation FROM connector_events WHERE scope=?
			UNION ALL
			SELECT json_extract(action,'$.Generation') AS generation FROM connector_jobs WHERE scope=? AND action IS NOT NULL
		)`, scope, scope).Scan(&acceptedGeneration); err != nil {
			return plan, err
		}
		record.Generation = max(record.Generation, acceptedGeneration)
		impact := currentImpact(id, record)
		for routeID, route := range current.Routes {
			if route.Connection == id {
				impact.Routes = append(impact.Routes, routeID)
			}
		}
		slices.Sort(impact.Routes)
		if err := loadImpact(ctx, tx, &impact); err != nil {
			return plan, err
		}
		plan.Affected = append(plan.Affected, impact)
		if blocker := lifecycleBlocker(input, policy, record, impact); blocker != "" {
			plan.Blockers = append(plan.Blockers, blocker+":"+id)
		}
	}
	if input.Action == operator.Enable && policy.Detached["app:"+input.TargetId] {
		plan.Blockers = append(plan.Blockers, "app_retired")
	}
	plan.Cleanup = collectCleanup(current, policy, input, affected)
	plan.Revision, err = lifecycleHash(struct {
		Registration    *snapshot
		Policy          accessPolicy
		Preview         operator.ConnectorLifecyclePreview
		ResumeRevisions map[string]string
	}{current, policy, plan, resumeRevisions})
	return plan, err
}

func selectLifecycleScope(current *snapshot, policy accessPolicy, input operator.ConnectorLifecycleInput) ([]string, error) {
	ids := []string{}
	switch input.Scope {
	case operator.Connection:
		_, registered := current.Connections[input.TargetId]
		_, tracked := policy.Cutoffs[input.TargetId]
		if !registered && !tracked {
			return nil, ErrLifecycleMissing
		}
		return []string{input.TargetId}, nil
	case operator.App:
		if _, ok := current.Apps[input.TargetId]; !ok && !policy.Detached["app:"+input.TargetId] {
			return nil, ErrLifecycleMissing
		}
	case operator.Launch:
		if _, ok := current.Launches[input.TargetId]; !ok && !policy.Detached["launch:"+input.TargetId] {
			return nil, ErrLifecycleMissing
		}
	}
	for id, record := range current.Connections {
		if (input.Scope == operator.App && record.App == input.TargetId) ||
			(input.Scope == operator.Launch && record.Launch == input.TargetId) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func lifecycleBlocker(input operator.ConnectorLifecycleInput, policy accessPolicy, record connection, impact operator.ConnectorLifecycleImpact) string {
	active := record.Enabled && !policy.blocked(impact.ConnectionId, record)
	switch {
	case input.Action == operator.Uninstall && active:
		return "launch_in_use"
	case input.Action == operator.Purge && active:
		return "connection_enabled"
	case input.Action == operator.Purge && (impact.PendingEvents != 0 || impact.PendingJobs != 0 || impact.BegunJobs != 0 || len(impact.UnknownJobs) != 0):
		return "unsettled_work"
	}
	return ""
}

func loadImpact(ctx context.Context, tx *sql.Tx, impact *operator.ConnectorLifecycleImpact) error {
	scope := integrationReceiptKey(impact.ConnectionId, "").scope
	const generation = `COALESCE(json_extract(e.binding,'$.Generation'),0)<=?`
	if err := tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN status IN ('queued','running') THEN 1 END)
		FROM connector_events e WHERE e.scope=? AND `+generation, scope, impact.Generation).
		Scan(&impact.Events, &impact.PendingEvents); err != nil {
		return err
	}
	const jobGeneration = `COALESCE(json_extract(j.action,'$.Generation'),json_extract(e.binding,'$.Generation'),0)<=?`
	if err := tx.QueryRowContext(ctx, `SELECT count(CASE WHEN j.status IN ('queued','leased') THEN 1 END),
		count(CASE WHEN j.status='begun' THEN 1 END) FROM connector_jobs j
		LEFT JOIN connector_events e USING(acceptance_id) WHERE j.scope=? AND `+jobGeneration, scope, impact.Generation).
		Scan(&impact.PendingJobs, &impact.BegunJobs); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT j.job_id,j.execution_attempt FROM connector_jobs j
		JOIN connector_events e USING(acceptance_id) WHERE j.scope=? AND j.status='unknown' AND `+generation+` ORDER BY j.job_id`, scope, impact.Generation)
	if err != nil {
		return err
	}
	defer rows.Close()
	impact.UnknownJobs = []string{}
	impact.UnknownAttempts = []operator.ConnectorLifecycleUnknownAttempt{}
	for rows.Next() {
		var id string
		var attempt int
		if err := rows.Scan(&id, &attempt); err != nil {
			return err
		}
		impact.UnknownJobs = append(impact.UnknownJobs, id)
		impact.UnknownAttempts = append(impact.UnknownAttempts, operator.ConnectorLifecycleUnknownAttempt{ExecutionAttempt: attempt, JobId: id})
	}
	return rows.Err()
}

func collectCleanup(current *snapshot, policy accessPolicy, input operator.ConnectorLifecycleInput, affected []string) []operator.ConnectorLifecycleCleanup {
	resources := []operator.ConnectorLifecycleCleanup{}
	if input.Action != operator.Disconnect && input.Action != operator.RemoveApp {
		return resources
	}
	status := operator.ConnectorLifecycleCleanupStatusNotRequested
	if flag(input.ProviderCleanup) {
		status = operator.ConnectorLifecycleCleanupStatusCleanupPending
	}
	apps := make(map[string]bool)
	if input.Action == operator.RemoveApp {
		apps[input.TargetId] = true
	}
	for _, id := range affected {
		record := current.Connections[id]
		apps[record.App] = true
		if record.CleanupResource != "" {
			resources = append(resources, operator.ConnectorLifecycleCleanup{Scope: operator.Connection, OwnerId: id, ResourceId: record.CleanupResource, Status: status})
		}
	}
	for appID := range apps {
		resource := current.Apps[appID].CleanupResource
		if resource == "" {
			continue
		}
		appStatus := status
		if input.Action == operator.Disconnect {
			appStatus = operator.ConnectorLifecycleCleanupStatusSharedRetained
		}
		for id, record := range current.Connections {
			if record.App == appID && !slices.Contains(affected, id) && !policy.Cutoffs[id].Retired {
				appStatus = operator.ConnectorLifecycleCleanupStatusSharedRetained
				break
			}
		}
		resources = append(resources, operator.ConnectorLifecycleCleanup{Scope: operator.App, OwnerId: appID, ResourceId: resource, Status: appStatus})
	}
	slices.SortFunc(resources, func(a, b operator.ConnectorLifecycleCleanup) int {
		return strings.Compare(string(a.Scope)+":"+a.OwnerId, string(b.Scope)+":"+b.OwnerId)
	})
	return resources
}
