package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
)

// The one model-facing tool (plan.md §4, design D3): FreeHand's schema
// exactly — command (required), timeout_s (optional), description (REQUIRED
// there too, FreeHand agent.py:273–296).
const (
	ToolName            = "bash"
	maxDescriptionRunes = 160
	maxTimeoutSeconds   = 300
	minTimeoutSeconds   = 1
)

// Stable result codes (design D5): a result never echoes raw arguments.
const (
	CodeInvalidInput = "invalid_input"
	CodeNotAvailable = "not_available"
	CodeNotOffered   = "not_offered"
	CodeDenied       = "denied"
	CodeWardRequired = "ward_required"
	CodeTimeout      = "timeout"
	CodeCancelled    = "cancelled"
	CodeExitNonzero  = "exit_nonzero"
	CodeToolFailed   = "tool_failed"
)

// The refusal errors: a malformed command, a capability that arrives in a
// later change, a capability this run lacks.
var (
	ErrInvalidInput = errors.New("einohand: invalid command")
	ErrNotAvailable = errors.New("einohand: not available")
	ErrNotOffered   = errors.New("einohand: not offered")
)

type bashArgs struct {
	Command     string `json:"command"`
	TimeoutS    *int   `json:"timeout_s,omitempty"`
	Description string `json:"description"`
}

// parseBashArgs decodes the model's arguments strictly and validates them.
func parseBashArgs(argsJSON string) (bashArgs, error) {
	var a bashArgs
	// exactly three keys, case-sensitive, no duplicate, no trailing JSON
	var raw map[string]json.RawMessage
	dec := json.NewDecoder(strings.NewReader(argsJSON))
	if err := dec.Decode(&raw); err != nil || raw == nil {
		return a, fmt.Errorf("%w: arguments must be a JSON object", ErrInvalidInput)
	}
	if dec.More() {
		return a, fmt.Errorf("%w: trailing JSON after the arguments", ErrInvalidInput)
	}
	if jsonKeys(argsJSON) != len(raw) {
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
	case len(a.Command) > maxCommandBytes || !utf8.ValidString(a.Command):
		return a, fmt.Errorf("%w: command too long or not UTF-8", ErrInvalidInput)
	case a.Description == "" || strings.ContainsAny(a.Description, "\n\r") || utf8.RuneCountInString(a.Description) > maxDescriptionRunes:
		return a, fmt.Errorf("%w: description is required, one line, at most %d characters", ErrInvalidInput, maxDescriptionRunes)
	}
	if a.TimeoutS != nil && (*a.TimeoutS < minTimeoutSeconds || *a.TimeoutS > maxTimeoutSeconds) {
		return a, fmt.Errorf("%w: timeout_s must be between %d and %d", ErrInvalidInput, minTimeoutSeconds, maxTimeoutSeconds)
	}
	return a, nil
}

const toolDescription = "Run a bash command (bash -lc) in the active ward's directory; without an active ward a " +
	"plain command is refused — enter one with `karta ward use NAME` first. Karta's own capabilities are " +
	"commands whose FIRST word is `karta` (and only that first word: `ls | karta …`, `sudo karta`, `$(karta …)` " +
	"are plain shell): run `karta help` to list what this run may use and `karta help VERB` (or `karta VERB " +
	"--help`) for a verb's arguments — for example `karta memory recall \"the auth decision\"`, `karta skill show " +
	"NAME`, `karta delegate scout -- map the flow`. Returns combined " +
	"stdout+stderr (or the command's result) and an exit status; the process group is killed after timeout_s " +
	"seconds (default 120). Detached jobs are not supported: a command ends when its process group ends."

// bashSchema is the wire definition: FreeHand's three properties, the two
// required ones, and nothing else allowed.
const bashSchema = `{
  "type": "object",
  "properties": {
    "command":     {"type": "string", "description": "the command line"},
    "timeout_s":   {"type": "integer", "description": "seconds before the process group is killed (1-300)"},
    "description": {"type": "string", "description": "required: a one-line label for the person, in their language, never the command text"}
  },
  "required": ["command", "description"],
  "additionalProperties": false
}`

// bashTool is the one definition the model sees. Its InvokableRun is never
// called: the driver parses the calls itself so it can carry the call ID
// through Karta's own tool seam (design D5).
type bashTool struct{}

// It satisfies the framework's tool interface — the driver binds its Info —
// while its InvokableRun refuses: Karta's seam executes, never the framework.
var _ tool.BaseTool = bashTool{}

func (bashTool) Info(_ context.Context) (*schema.ToolInfo, error) {
	var wire jsonschema.Schema
	if err := json.Unmarshal([]byte(bashSchema), &wire); err != nil {
		return nil, fmt.Errorf("einohand: bash schema: %w", err)
	}
	return &schema.ToolInfo{Name: ToolName, Desc: toolDescription, ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&wire)}, nil
}

func (bashTool) InvokableRun(context.Context, string, ...tool.Option) (string, error) {
	return "", errors.New("einohand: the driver executes the bash tool through its own seam")
}

// refusal renders a typed refusal the model can read: the code, a line of
// explanation, and the next action when there is one.
func refusal(code, text string) string {
	return fmt.Sprintf("[%s] %s", code, text)
}

// jsonKeys counts the top-level keys of a JSON object literal, duplicates
// included — the decoder keeps the last of a duplicate, this sees both.
// (Decoder.Token yields no commas, so key/value position follows depth.)
func jsonKeys(obj string) int {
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
					inKey = true // a composite value closed
				}
			}
		case string:
			if depth == 1 && inKey {
				n++
				inKey = false
			} else if depth == 1 {
				inKey = true // a scalar value
			}
		default:
			if depth == 1 {
				inKey = true // a scalar value
			}
		}
	}
	return n
}
