package wardtools

import (
	"context"
	"encoding/json"
	"fmt"

	"zbot/zh/domain"
)

// Def is the tool-definition shape (aliased from the engine tool
// plane — one vocabulary).
type Def = domain.Def

// Result is one tool execution outcome (aliased from the engine tool
// plane).
type Result = domain.Result

// decodeArgs parses one tool-call argument object.
func decodeArgs(argsJSON string, out any) error {
	if err := json.Unmarshal([]byte(argsJSON), out); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// compile-time: the tools satisfy the engine tool interface.
var (
	_ domain.Tool = UseTool{}
	_ domain.Tool = WardsTool{}
	_ domain.Tool = CreateTool{}
)

// ExecContext exists for symmetry with future file tools.
type ExecContext = context.Context

// compile-time: the file tools satisfy the engine tool interface.
var (
	_ domain.Tool = ReadTool{}
	_ domain.Tool = WriteTool{}
	_ domain.Tool = ListTool{}
)
