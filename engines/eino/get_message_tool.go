package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"zbot/shard/engine/store"
	"zbot/zh/domain"
)

const getMessageToolName = reservedToolPrefix + "get_message_by_id"

// approvedMessageReader is the store seam the reader uses: one approved page
// per call. The host binds it; tests substitute a fake. The page type is
// the store's MessagePage, referenced through the adapter's store import.
type approvedMessageReader interface {
	ReadApprovedMessage(ctx context.Context, sessionID, callerExec string, orchestrator bool, id string, offset int) (store.MessagePage, error)
}

// getMessageTool lets an agent reopen the exact approved model-visible text
// of a session message by its stable ID: a user instruction, an assistant
// reply, a tool call's arguments, or a tool result. Long messages page.
// An ID never grants access: the store decides by session, execution, and
// the presence of an approved projection. Reads never replay a tool.
type getMessageTool struct {
	base    *sessionStateTools // actor + emit are shared with the feed tools
	reader  approvedMessageReader
	orch    bool
	session string
}

func (getMessageTool) Def() domain.Def {
	return domain.Def{
		Name:        getMessageToolName,
		Description: "Reopen the exact approved text of a session message by ID — a user instruction, an assistant reply, a tool call's input, or a tool result. Use the ID a summary or handoff cites. Pages are 4096 bytes; each page says where to continue. Reading never re-runs a tool.",
		ParamsJSON:  `{"type":"object","properties":{"id":{"type":"string","description":"message ID from a summary, handoff, or counterpart_id"},"offset":{"type":"integer","description":"byte offset from a previous page (default 0)"}},"required":["id"]}`,
	}
}

func (g getMessageTool) Exec(ctx context.Context, argsJSON string) domain.Result {
	var args struct {
		ID     string `json:"id"`
		Offset int    `json:"offset"`
	}
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil || args.ID == "" {
		return domain.Result{Err: errors.New("get_message_by_id: id required"), Failed: true}
	}
	page, err := g.reader.ReadApprovedMessage(ctx, g.session, g.base.actor.ExecutionID, g.base.actor.Orchestrator, args.ID, args.Offset)
	if err != nil {
		// Telemetry is metadata only: ID, allowed=false. Never a page body.
		g.base.emit(domain.EventAgentStep, fmt.Sprintf("engine: get_message_by_id %s denied", args.ID))
		return domain.Result{Err: store.ErrMessageUnreadable, Failed: true}
	}
	g.base.emit(domain.EventAgentStep, fmt.Sprintf("engine: get_message_by_id %s page=%d bytes allowed", args.ID, len(page.Content)))
	out, _ := json.Marshal(page)
	return domain.Result{Output: string(out)}
}
