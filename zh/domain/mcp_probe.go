// The MCP probe contract: "test this MCP server config" — the daemon's
// GoSDKProber implements it over the MCP SDK; the server's config
// handlers consume it. Entered with 06 by reference (the daemon's handlers
// named every declaration here).
package domain

import (
	"context"
)

// Failure is a typed probe failure for one transport.
type Failure struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// MCPTool is one discovered tool's static description. (Named MCPTool to
// distinguish it from Tool, the model-facing tool contract in tool.go.)
type MCPTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// ProbeResult carries one result per declared transport (stdio first).
type ProbeResult struct {
	Results []TransportResult
}

// Prober verifies MCP server manifests. Server handlers take this seam;
// tests inject fakes (zero processes, zero network).
type Prober interface {
	Test(ctx context.Context, spec MCPSpec) ProbeResult
}

// Probe failure reasons and statuses — stable API surface (contract enum).
const (
	ReasonSpawnFailed   = "spawn_failed"
	ReasonConnectFailed = "connect_failed"
	ReasonTimeout       = "timeout"
	ReasonProtocolError = "protocol_error"
	StatusOK            = "ok"
	StatusFailed        = "failed"
	TransportStdio      = "stdio"
	TransportHTTP       = "http"
)

// TransportResult is the probe outcome for one declared transport.
type TransportResult struct {
	Transport string    `json:"transport"`
	Status    string    `json:"status"`
	Tools     []MCPTool `json:"tools,omitempty"`
	Truncated bool      `json:"truncated,omitempty"`
	Failure   *Failure  `json:"failure,omitempty"`
}
