package domain

import (
	"context"
	"encoding/json"
)

// ConnectorActionCall carries a trusted run identity and an untrusted action request.
type ConnectorActionCall struct {
	Execution, Invocation string
	Agent, RootAgent      string
	LocalOnly             bool
	Request               json.RawMessage
}

// ConnectorActionRunner routes an action through the daemon-owned grant and job ledger.
type ConnectorActionRunner func(context.Context, ConnectorActionCall) (json.RawMessage, error)

// ConnectorActionOffer describes a read action that the current caller and root may invoke.
type ConnectorActionOffer struct {
	Connection       string          `json:"connection"`
	Scope            string          `json:"scope"`
	OperationName    string          `json:"operation_name"`
	OperationVersion int             `json:"operation_version"`
	InputSchema      json.RawMessage `json:"input_schema"`
}

// ConnectorActionCatalog lists authorized, ready actions without exposing credentials.
type ConnectorActionCatalog func(context.Context, string, string) ([]ConnectorActionOffer, error)
