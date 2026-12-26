package eino

import "fmt"

// inheritSourceAttempt gives descendants the root's audit identity without
// giving them ownership of closing the root goal attempt.
func (d delegateTool) inheritSourceAttempt(child *runInput) {
	if d.parent.isChild {
		child.sourceAttemptID, child.sourceRootID = d.parent.sourceAttemptID, d.parent.sourceRootID
	} else {
		child.sourceAttemptID, child.sourceRootID = d.parent.attemptID, d.parent.execID
	}
}

func (d delegateTool) createGuardedChild(child runInput, name string) (string, error) {
	if child.sourceAttemptID == nil || *child.sourceAttemptID == "" {
		if d.adapter.mcpAdmission == nil {
			return d.adapter.st.CreateGuardedChildExecution(d.parent.sessionID, d.parent.execID, name)
		}
		return "", fmt.Errorf("root attempt is unavailable")
	}
	if d.adapter.mcpAdmission == nil {
		return d.adapter.st.CreateIntentAuditedChildExecution(d.parent.sessionID, d.parent.execID, name, child.sourceRootID, *child.sourceAttemptID)
	}
	return d.adapter.st.CreateAuditedChildExecution(d.parent.sessionID, d.parent.execID, name, child.sourceRootID, *child.sourceAttemptID)
}
