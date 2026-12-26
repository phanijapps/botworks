package intent

import (
	"encoding/json"

	"zbot/zh/domain"
)

// goalPlanInstructions supplies the same validated plan the host uses to
// gate work; it is guidance and does not grant access to otherwise denied tools.
func goalPlanInstructions(steps []domain.IntentPlanStep) string {
	if len(steps) == 0 {
		return ""
	}
	body, err := json.Marshal(steps)
	if err != nil {
		return ""
	}
	return "\n\n## Goal plan\n" + string(body) + "\nUse the step_id when delegating. Start root-owned steps with karta_plan_step and mark them complete or failed when the work finishes. Revise pending steps with karta_plan_update if needed; preserve started work. Dependencies must complete before dependent steps start. Completion is work status, not factual verification."
}
