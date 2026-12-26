package kartaclient

// Package kartaclient is the run bridge's client (20): what a script's
// `karta` call runs. It is its own tiny package — stdlib only, no engine
// code — so the client binary never carries the model libraries' startup
// noise into a script's output.
// A script's `karta` call is `exec "$KARTA_BIN" __karta "$@"`; this dials
// the run's socket (the engine listens), sends the words, prints the
// engine's reply and exits with its code. `--json -` reads the object from
// stdin and `--json @file` from a file, resolved here so the engine's
// parser never sees them. No capability is ever a CLI process: this is a
// transport.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"time"
)

// Run is the client's main: it returns the process's exit code.
func Run(args []string) int {
	sock := os.Getenv("KARTA_SOCKET")
	if sock == "" {
		fmt.Fprintln(os.Stderr, "[run_ended] no run to call: KARTA_SOCKET is not set")
		return 4
	}
	words, err := resolveJSONInputs(args, os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[invalid_input] "+err.Error())
		return 3
	}
	cwd, err := os.Getwd() // the record's "where from"; an unknown cwd is empty
	if err != nil {
		cwd = ""
	}
	conn, err := net.DialTimeout("unix", sock, 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "[run_ended] the run has ended")
		return 4
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Minute))
	if err := json.NewEncoder(conn).Encode(map[string]any{"argv": words, "cwd": cwd, "step_id": os.Getenv("KARTA_STEP")}); err != nil {
		fmt.Fprintln(os.Stderr, "[run_ended] the run has ended: "+err.Error())
		return 4
	}
	var reply struct {
		Stdout string `json:"stdout"`
		Stderr string `json:"stderr"`
		Code   int    `json:"code"`
	}
	if err := json.NewDecoder(bufio.NewReader(conn)).Decode(&reply); err != nil {
		// a reply is one JSON value: a connection that closes without one is
		// the run ending, never a success
		fmt.Fprintln(os.Stderr, "[run_ended] the run has ended: "+err.Error())
		return 4
	}
	if _, err := fmt.Fprint(os.Stdout, reply.Stdout); err != nil {
		return 4 // the script's stdout is gone: the run may as well be
	}
	if _, err := fmt.Fprint(os.Stderr, reply.Stderr); err != nil {
		return 4
	}
	return reply.Code
}

// resolveJSONInputs rewrites `--json -` (read stdin) and `--json @file`
// (read the file) into the literal object, leaving every other word alone.
func resolveJSONInputs(args []string, stdin io.Reader) ([]string, error) {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		if args[i] != "--json" || i+1 >= len(args) {
			out = append(out, args[i])
			continue
		}
		v := args[i+1]
		i++
		switch {
		case v == "-":
			b, err := io.ReadAll(stdin)
			if err != nil {
				return nil, fmt.Errorf("--json -: %w", err)
			}
			v = strings.TrimSpace(string(b))
		case strings.HasPrefix(v, "@"):
			b, err := os.ReadFile(v[1:])
			if err != nil {
				return nil, fmt.Errorf("--json %s: %w", v, err)
			}
			v = strings.TrimSpace(string(b))
		}
		if v == "" {
			return nil, fmt.Errorf("--json needs an object, a `-` (stdin) or a `@file`")
		}
		out = append(out, "--json", v)
	}
	return out, nil
}
