package eino

import (
	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
)

// contextContributions measures overlapping subsets using the same request
// estimator as the guard. Fixed includes schemas and system instructions;
// protected includes the policy's verbatim prefix and latest tool batch plus
// schemas. The figures overlap and must never be added together.
func contextContributions(state *adk.ChatModelAgentState, ids *messageIDs) (fixed, protected int, err error) {
	fixedState := *state
	fixedState.Messages = nil
	for _, message := range state.Messages {
		if message != nil && message.Role == schema.System {
			fixedState.Messages = append(fixedState.Messages, message)
		}
	}
	fixed, err = composedEstimate(&fixedState)
	if err != nil {
		return 0, 0, err
	}
	start, end := compaction.ReclaimableSpan(toDomainMessages(state.Messages, ids))
	protectedState := *state
	protectedState.Messages = append([]*schema.Message{}, state.Messages[:start]...)
	protectedState.Messages = append(protectedState.Messages, state.Messages[end:]...)
	protected, err = composedEstimate(&protectedState)
	return fixed, protected, err
}
