package einohand

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"zbot/zh/domain"
)

const connectorActionTool = "karta_connector_action"
const connectorListTool = "karta_connector_list"

type connectorActionCapability struct {
	run  domain.ConnectorActionRunner
	call domain.ConnectorActionCall
}

func (t connectorActionCapability) Def() domain.Def {
	return domain.Def{Name: connectorActionTool,
		Description: "Call an approved connector action. Run karta connector list to discover connection, scope, operation and input schema.", ParamsJSON: `{"type":"object","properties":{"connection":{"type":"string"},"scope":{"type":"string"},"operation":{"type":"object","properties":{"name":{"type":"string"},"version":{"type":"integer"}},"required":["name","version"]},"input":{"type":"object"}},"required":["connection","scope","operation","input"]}`}
}

func (t connectorActionCapability) Exec(ctx context.Context, args string) domain.Result {
	t.call.Request = json.RawMessage(args)
	result, err := t.run(ctx, t.call)
	if err != nil {
		code := err.Error()
		switch code {
		case "action_denied", "action_unavailable", "invalid_input", "idempotency_conflict", "backpressure",
			"invalid_result", "result_unavailable", "result_withheld", "action_cancelled", "deadline_exceeded", "stale_lease":
		default:
			code = "action_unavailable"
		}
		return domain.Result{Output: refusal(code, "connector action did not return an authorized result"), Err: errors.New(code)}
	}
	return domain.Result{Output: string(result)}
}

func (rc runScope) actionRoot() string {
	if rc.rootAgent != "" {
		return rc.rootAgent
	}
	return rc.agent
}

func allowsConnectorAction(allowed []string, localOnly bool) bool {
	return !localOnly && (allowed == nil || slices.Contains(allowed, connectorActionTool))
}

type connectorListCapability struct {
	catalog     domain.ConnectorActionCatalog
	agent, root string
}

func (t connectorListCapability) Def() domain.Def {
	return domain.Def{Name: connectorListTool, Description: "List ready connector actions granted to this agent, including input schemas. Pass next_offset as offset to continue.", ParamsJSON: `{"type":"object","properties":{"offset":{"type":"integer","minimum":0}},"additionalProperties":false}`}
}
func (t connectorListCapability) Exec(ctx context.Context, args string) domain.Result {
	var request struct {
		Offset int `json:"offset"`
	}
	decoder := json.NewDecoder(bytes.NewReader([]byte(args)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&request) != nil || request.Offset < 0 {
		return domain.Result{Output: refusal(CodeInvalidInput, "connector list offset must be a nonnegative integer"), Err: ErrInvalidInput}
	}
	offers, err := t.catalog(ctx, t.agent, t.root)
	if err != nil {
		return domain.Result{Output: refusal("action_unavailable", "connector catalog unavailable"), Err: err}
	}
	if len(offers) == 0 {
		return domain.Result{Output: "No ready connector actions are granted to this run."}
	}
	return connectorCatalogPage(offers, request.Offset)

}

func (e *Engine) connectorInventory(rc runScope, inv []domain.Tool) []domain.Tool {
	if !rc.connectorAllowed || rc.localOnly || rc.execID == "" || e.deps.ConnectorAction == nil {
		return inv
	}
	inv = append(append([]domain.Tool(nil), inv...), connectorActionCapability{})
	if e.deps.ConnectorCatalog != nil {
		inv = append(inv, connectorListCapability{catalog: e.deps.ConnectorCatalog, agent: rc.agent, root: rc.actionRoot()})
	}
	return inv
}

func connectorCatalogPage(offers []domain.ConnectorActionOffer, offset int) domain.Result {
	if offset > len(offers) {
		return domain.Result{Output: refusal(CodeInvalidInput, "connector list offset is out of range"), Err: ErrInvalidInput}
	}
	// Keep every returned schema complete and leave space below the tool-output ceiling.
	page := struct {
		Actions    []json.RawMessage `json:"actions"`
		NextOffset *int              `json:"next_offset,omitempty"`
	}{Actions: []json.RawMessage{}}
	size := 0
	for i := offset; i < len(offers); i++ {
		raw, err := json.Marshal(offers[i])
		if err != nil {
			return domain.Result{Err: err}
		}
		if size+len(raw)+1 > 32<<10 {
			page.NextOffset = new(i)
			break
		}
		page.Actions = append(page.Actions, raw)
		size += len(raw) + 1
	}
	raw, err := json.Marshal(page)
	return domain.Result{Output: string(raw), Err: err}
}
