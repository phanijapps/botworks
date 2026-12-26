package connectorworker

import operator "zbot/daemon/server/apigen"

func (m *Lifecycle) resumeProjection(intent resumeIntent, account operator.ConnectorInventoryConnection) *operator.ConnectorResumeStatus {
	out := &operator.ConnectorResumeStatus{Revision: intent.Revision, DesiredEnabled: intent.Desired, AutomaticStart: intent.Automatic, Agent: intent.Agent, Scope: intent.Scope, State: operator.ConnectorResumeStatusState(intent.State), Reason: receiptField(intent.Reason)}
	if intent.LastAttempt > 0 {
		out.LastAttemptAt = new(lifecycleTime(intent.LastAttempt))
	}
	if intent.NextAttempt > 0 {
		out.NextRetryAt = new(lifecycleTime(intent.NextAttempt))
	}
	switch {
	case account.AppPaused:
		out.State = "paused"
	case account.Retired:
		out.State = "stopped"
	case (m.managed == nil || m.managed.ctx.Err() != nil) && intent.Desired && intent.Automatic:
		out.State = "attention_required"
		out.Reason = new("listener_off")
	case m.managed != nil:
		if child := m.managed.processes[account.Id]; child != nil {
			if account.WorkerStatus == "manifest_received" {
				if child.temporary {
					out.State = "temporary"
				} else {
					out.State = "ready"
				}
			} else if !account.Enabled {
				out.State = "stopping"
			} else {
				out.State = "starting"
			}
		} else if out.State == "ready" || out.State == "starting" {
			out.State = "attention_required"
			out.Reason = new("worker_state_unconfirmed")
		}
	}
	return out
}
