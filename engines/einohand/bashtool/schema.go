// Package bashtool defines einohand's model-facing shell tool schemas,
// strict argument validation, and typed refusal codes.
package bashtool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

// ToolName and strict bounds for the FreeHand `bash` schema.
const (
	ToolName            = "bash"
	MaxScriptBytes      = 64 << 10
	MaxDescriptionRunes = 160
	MaxTimeoutSeconds   = 300
	MinTimeoutSeconds   = 1
)

// Stable result codes: a refusal never echoes raw arguments.
const (
	CodeInvalidInput = "invalid_input"
	CodeNotAvailable = "not_available"
	CodeNotOffered   = "not_offered"
	CodeDenied       = "denied"
	CodeTimeout      = "timeout"
	CodeCancelled    = "cancelled"
	CodeExitNonzero  = "exit_nonzero"
	CodeToolFailed   = "tool_failed"
)

// Sentinel errors for malformed or unavailable bash/karta commands.
var (
	ErrInvalidInput = errors.New("einohand: invalid command")
	ErrNotAvailable = errors.New("einohand: not available")
	ErrNotOffered   = errors.New("einohand: not offered")
)

// Args is one validated `bash` tool call payload.
type Args struct {
	Command     string `json:"command"`
	TimeoutS    *int   `json:"timeout_s,omitempty"`
	Description string `json:"description"`
}

// ParseArgs decodes and validates the model's `bash` arguments strictly.
func ParseArgs(argsJSON string) (Args, error) {
	var a Args
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(argsJSON))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return a, fmt.Errorf("%w: arguments must be a JSON object", ErrInvalidInput)
	}
	if dec.More() {
		return a, fmt.Errorf("%w: trailing JSON after the arguments", ErrInvalidInput)
	}
	if JSONKeys(argsJSON) != len(raw) {
		return a, fmt.Errorf("%w: a duplicate key in the arguments", ErrInvalidInput)
	}
	for k := range raw {
		switch k {
		case "command", "timeout_s", "description":
		default:
			return a, fmt.Errorf("%w: %q is not an argument of bash (command, timeout_s, description)", ErrInvalidInput, k)
		}
	}
	if err := json.Unmarshal([]byte(argsJSON), &a); err != nil {
		return a, fmt.Errorf("%w: arguments must be a JSON object with command, timeout_s and description only", ErrInvalidInput)
	}
	a.Command = strings.TrimSpace(a.Command)
	a.Description = strings.TrimSpace(a.Description)
	switch {
	case a.Command == "":
		return a, fmt.Errorf("%w: command is required", ErrInvalidInput)
	case len(a.Command) > MaxScriptBytes || !utf8.ValidString(a.Command):
		return a, fmt.Errorf("%w: command too long or not UTF-8", ErrInvalidInput)
	case a.Description == "" || strings.ContainsAny(a.Description, "\n\r") || utf8.RuneCountInString(a.Description) > MaxDescriptionRunes:
		return a, fmt.Errorf("%w: description is required, one line, at most %d characters", ErrInvalidInput, MaxDescriptionRunes)
	}
	if a.TimeoutS != nil && (*a.TimeoutS < MinTimeoutSeconds || *a.TimeoutS > MaxTimeoutSeconds) {
		return a, fmt.Errorf("%w: timeout_s must be between %d and %d", ErrInvalidInput, MinTimeoutSeconds, MaxTimeoutSeconds)
	}
	return a, nil
}

// DefaultDescription describes the model-facing `bash` tool.
const DefaultDescription = `Run a Bash command or multiline script (bash -lc).
Combine related operations in one call when the script can make the intermediate decisions.
Use a separate call when you need to inspect a result before deciding what to do.
Use karta delegate wait for a child instead of repeated status checks. Reserve sleep for intentional delays.
Keep routine output compact. When offered, use "karta skill search QUERY" and "karta skill load NAME" to read one in full before following its procedure; "karta skill read NAME PATH" reads a reference or template the skill points at.

Bash runs in the active ward, the agent's folder, or the run directory.
When offered, use "karta ward list" to find wards and "karta ward use NAME" to enter one.
A literal first word "karta" selects a direct command.
Quote literal punctuation. Use separate direct calls instead of pipes, redirection or chaining.
To call several Karta capabilities together, start with a shell statement such as "set -e" and
invoke karta inside the script. Each capability call is recorded.
Use "karta help" for available commands and "karta help VERB" or "karta VERB --help" for arguments.
When offered, use "karta connector list" to discover the agent’s granted connector actions.

Returns bounded combined stdout and stderr (or the direct command's result) and an exit status.
The process group is killed after timeout_s seconds (default 120). Detached jobs are unsupported.`

// SchemaJSON is the wire JSON Schema for the `bash` tool.
const SchemaJSON = `{
  "type": "object",
  "properties": {
    "command":     {"type": "string", "description": "a Bash command or multiline Bash script"},
    "timeout_s":   {"type": "integer", "description": "seconds before the process group is killed (1-300)"},
    "description": {"type": "string", "description": "required: a one-line label for the person, in their language, never the command text"}
  },
  "required": ["command", "description"],
  "additionalProperties": false
}`

// DescriptionFor and SchemaFor expose the same command contract in the
// detected interpreter's language.
func DescriptionFor(name string) string {
	desc := DefaultDescription
	if runtime.GOOS == "windows" {
		desc = strings.ReplaceAll(desc, "process group is killed", "shell process is stopped")
	}
	if name == "powershell" {
		return strings.NewReplacer("Bash command or multiline script (bash -lc)", "PowerShell command or multiline script (native PowerShell)", "Bash runs", "PowerShell runs", "set -e", "$ErrorActionPreference = 'Stop'").Replace(desc)
	}
	return desc
}

// SchemaFor describes the command language and timeout for a shell tool.
func SchemaFor(name string) string {
	wire := SchemaJSON
	if runtime.GOOS == "windows" {
		wire = strings.ReplaceAll(wire, "process group is killed", "shell process is stopped")
	}
	if name == "powershell" {
		wire = strings.ReplaceAll(wire, "Bash", "PowerShell")
	}
	return wire
}

// Tool is the Eino shell tool definition bound to the chat model.
// InvokableRun refuses because einohand executes through its own inner seam.
type Tool struct{ Name string }

var _ tool.BaseTool = Tool{}

// Info builds the Eino ToolInfo for `bash`.
func (t Tool) Info(_ context.Context) (*schema.ToolInfo, error) {
	name := t.Name
	if name == "" {
		name = ToolName
	}
	var wire jsonschema.Schema
	if err := json.Unmarshal([]byte(SchemaFor(name)), &wire); err != nil {
		return nil, fmt.Errorf("einohand: bash schema: %w", err)
	}
	return &schema.ToolInfo{Name: name, Desc: DescriptionFor(name), ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&wire)}, nil
}

// InvokableRun always fails: einohand dispatches bash calls on its own seam.
func (Tool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return "", errors.New("einohand: the driver executes the bash tool through its own seam")
}

// Refusal formats a typed refusal line the model can read.
func Refusal(code, text string) string {
	return fmt.Sprintf("[%s] %s", code, text)
}

// JSONKeys counts top-level keys including duplicates, or returns -1 for invalid input.
func JSONKeys(obj string) int {
	dec := json.NewDecoder(strings.NewReader(obj))
	tok, err := dec.Token()
	if err != nil {
		return -1
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return -1
	}
	n, depth := 0, 1
	inKey := true
	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return -1
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{', '[':
				depth++
			case '}', ']':
				depth--
				if depth == 1 {
					inKey = true
				}
			}
		case string:
			if depth == 1 && inKey {
				n++
				inKey = false
			} else if depth == 1 {
				inKey = true
			}
		default:
			if depth == 1 {
				inKey = true
			}
		}
	}
	return n
}
