package eino

import "zbot/zh/domain"

// builtinControlOrigin classifies the concrete host implementation, not a
// tool's name or a result's self-reported metadata. Versioned class names can
// be persisted with approved occurrences for later policy checks. The class
// is read through domain.StableBuiltinClass — the engine never names the
// builtin's Go type (rule 6.2: no import of the tools shard).
func builtinControlOrigin(tool domain.Tool) string {
	return domain.BuiltinClassOf(tool)
}

// builtinControlTool maps a stable builtin class back to the tool name
// the model was offered — the inverse of builtinControlOrigin, used when
// a recorded class must be re-checked against a tool call.
func builtinControlTool(class string) string {
	switch class {
	case "builtin.echo.v1":
		return "echo"
	case "builtin.clock.v1":
		return "clock.now"
	default:
		return ""
	}
}
