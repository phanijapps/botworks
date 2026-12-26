package einohand

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestConnectorActionHonorsRunToolPolicy(t *testing.T) {
	count := 0
	e := New(Deps{ConnectorAction: func(context.Context, domain.ConnectorActionCall) (json.RawMessage, error) {
		count++
		return json.RawMessage(`{"record_id":"x"}`), nil
	}})
	cmd := Command{Verb: "connector call", JSON: "{}"}
	scope := runScope{execID: "execution", agent: "lead", actionInvocation: "call"}
	scope.connectorAllowed = allowsConnectorAction([]string{ShellInner}, false)
	if result := e.dispatch(t.Context(), scope, nil, nil, cmd, time.Now()); result.code != CodeNotOffered || count != 0 {
		t.Fatalf("shell-only run could invoke connector actions: %+v", result)
	}
	scope.connectorAllowed = allowsConnectorAction([]string{connectorActionTool}, false)
	if result := e.dispatch(t.Context(), scope, nil, nil, cmd, time.Now()); result.err != "" || count != 1 {
		t.Fatalf("approved run could not invoke connector action: %+v", result)
	}
}

func TestDirectConnectorDiscoveryAndCall(t *testing.T) {
	var invocation string
	e := New(Deps{
		ConnectorAction: func(_ context.Context, call domain.ConnectorActionCall) (json.RawMessage, error) {
			if call.Agent != "lead" || call.RootAgent != "lead" || call.Execution != "execution" || call.Invocation == "" {
				t.Fatalf("invalid principal: %+v", call)
			}
			invocation = call.Invocation
			return json.RawMessage(`{"text":"Hello Karta"}`), nil
		},
		ConnectorCatalog: func(_ context.Context, agent, root string) ([]domain.ConnectorActionOffer, error) {
			if agent != "lead" || root != "lead" {
				t.Fatal("unexpected catalog caller")
			}
			return []domain.ConnectorActionOffer{{Connection: "echo", Scope: "local", OperationName: "echo.text", OperationVersion: 1, InputSchema: json.RawMessage(`{"type":"object"}`)}}, nil
		},
	})
	rc := runScope{execID: "execution", agent: "lead", connectorAllowed: true}
	call := func(command string) toolResult {
		raw, _ := json.Marshal(map[string]string{"command": command, "description": "Test connector capability"})
		return e.resolveBash(t.Context(), rc, nil, nil, string(raw))
	}
	if result := call("karta help"); !strings.Contains(result.output, "karta connector list") || !strings.Contains(result.output, "karta connector call") {
		t.Fatalf("missing help: %s", result.output)
	}
	if result := call("karta connector list"); !strings.Contains(result.output, "echo.text") {
		t.Fatalf("missing action: %+v", result)
	}
	if result := call("karta connector call --json '{}'"); result.err != "" || result.output != `{"text":"Hello Karta"}` || result.eventID != invocation {
		t.Fatalf("direct result: %+v", result)
	}
	rc.connectorAllowed = false
	if result := call("karta connector list"); result.code != CodeNotOffered {
		t.Fatalf("ungranted discovery: %+v", result)
	}
}

func TestConnectorCatalogPagesPreserveCompleteSchemas(t *testing.T) {
	offers := make([]domain.ConnectorActionOffer, 12)
	for i := range offers {
		schema, _ := json.Marshal(map[string]string{"description": strings.Repeat("x", 7000)})
		offers[i] = domain.ConnectorActionOffer{Connection: "echo", Scope: "local", OperationName: "echo.text", OperationVersion: 1, InputSchema: schema}
	}
	offset := 0
	for offset < len(offers) {
		result := connectorCatalogPage(offers, offset)
		var page struct {
			Actions    []domain.ConnectorActionOffer `json:"actions"`
			NextOffset *int                          `json:"next_offset"`
		}
		if result.Err != nil || len(result.Output) > maxVisibleOutput || json.Unmarshal([]byte(result.Output), &page) != nil || len(page.Actions) == 0 {
			t.Fatalf("invalid page: %v", result.Err)
		}
		offset += len(page.Actions)
		if offset < len(offers) && (page.NextOffset == nil || *page.NextOffset != offset) {
			t.Fatal("missing continuation")
		}
	}
}
