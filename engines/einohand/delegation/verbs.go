// Package delegation defines einohand's `karta delegate` verbs and inner
// capability wrappers over a Runner seam.
package delegation

import (
	"fmt"
	"strconv"
	"strings"

	"zbot/engine/einohand/bashtool"
)

// Inner capability names for the five delegation verbs.
const (
	RunName    = "delegate_run"
	WaitName   = "delegate_wait"
	StatusName = "delegate_status"
	CancelName = "delegate_cancel"
	ReadName   = "delegate_read"
)

// Default timeout bounds for `karta delegate wait`.
const (
	WaitDefaultSecs = 300
	WaitMaxSecs     = 600
)

// CommandInput is the parsed command shape handed to ParseVerb.
type CommandInput struct {
	Verb    string
	Args    []string
	JSON    string
	Task    string
	HasTask bool
}

// KnownVerb reports whether verb is one of the five delegation verbs.
func KnownVerb(verb string) bool {
	switch verb {
	case "delegate run", "delegate wait", "delegate status", "delegate cancel", "delegate read":
		return true
	}
	return false
}

// ParseVerb validates a delegation verb's words and returns its argument map.
func ParseVerb(cmd CommandInput) (map[string]any, error) {
	switch cmd.Verb {
	case "delegate run":
		if cmd.JSON != "" {
			return nil, fmt.Errorf("%w: `karta delegate run` takes no --json — the task goes after `--`", bashtool.ErrInvalidInput)
		}
		if len(cmd.Args) != 2 || cmd.Args[0] != "--agent" {
			return nil, fmt.Errorf("%w: `karta delegate run --agent NAME -- TASK` takes --agent NAME, then the task after `--`", bashtool.ErrInvalidInput)
		}
		if strings.TrimSpace(cmd.Task) == "" {
			return nil, fmt.Errorf("%w: `karta delegate run --agent NAME -- TASK` takes the task after `--`", bashtool.ErrInvalidInput)
		}
		return map[string]any{"agent": cmd.Args[1], "task": strings.TrimSpace(cmd.Task)}, nil
	case "delegate wait":
		args := map[string]any{}
		if cmd.JSON != "" || cmd.HasTask {
			return nil, fmt.Errorf("%w: `karta delegate wait ID [--timeout SECONDS]` takes the child's id", bashtool.ErrInvalidInput)
		}
		switch {
		case len(cmd.Args) == 1:
		case len(cmd.Args) == 3 && cmd.Args[1] == "--timeout":
			n, err := strconv.Atoi(cmd.Args[2])
			if err != nil || n < 1 || n > WaitMaxSecs {
				return nil, fmt.Errorf("%w: --timeout takes 1 to %d seconds", bashtool.ErrInvalidInput, WaitMaxSecs)
			}
			args["timeout_seconds"] = n
		default:
			return nil, fmt.Errorf("%w: `karta delegate wait ID [--timeout SECONDS]` takes the child's id", bashtool.ErrInvalidInput)
		}
		args["id"] = cmd.Args[0]
		return args, nil
	case "delegate status", "delegate cancel":
		if cmd.JSON != "" || cmd.HasTask || len(cmd.Args) != 1 {
			return nil, fmt.Errorf("%w: `karta delegate %s ID` takes the child's id", bashtool.ErrInvalidInput, strings.TrimPrefix(cmd.Verb, "delegate "))
		}
		return map[string]any{"id": cmd.Args[0]}, nil
	case "delegate read":
		if cmd.JSON != "" || cmd.HasTask {
			return nil, fmt.Errorf("%w: `karta delegate read ID [--offset BYTES]` takes the child's id", bashtool.ErrInvalidInput)
		}
		args := map[string]any{}
		switch {
		case len(cmd.Args) == 1:
		case len(cmd.Args) == 3 && cmd.Args[1] == "--offset":
			n, err := strconv.Atoi(cmd.Args[2])
			if err != nil || n < 0 {
				return nil, fmt.Errorf("%w: --offset takes a byte count of 0 or more", bashtool.ErrInvalidInput)
			}
			args["offset"] = n
		default:
			return nil, fmt.Errorf("%w: `karta delegate read ID [--offset BYTES]` takes the child's id", bashtool.ErrInvalidInput)
		}
		args["id"] = cmd.Args[0]
		return args, nil
	default:
		return nil, fmt.Errorf("%w: unknown delegate verb %q", bashtool.ErrInvalidInput, cmd.Verb)
	}
}
