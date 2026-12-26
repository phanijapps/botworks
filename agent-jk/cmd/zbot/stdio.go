package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/spf13/cobra"

	c "zbot/daemon/apiclient"
)

const stdioVersion = 1

type stdioRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type stdioError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    string `json:"data,omitempty"`
}

func (e *stdioError) Error() string { return e.Message }

type stdioResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *stdioError     `json:"error,omitempty"`
}

type stdioWriter struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func (w *stdioWriter) write(msg any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.enc.Encode(msg)
}

type stdioGoals interface {
	submitGoal(context.Context, string, string, c.GoalSubmissionInput) (*c.GoalSubmission, error)
	readGoal(context.Context, string, string) (*c.GoalSubmission, error)
	cancelGoal(context.Context, string, string) (*c.GoalSubmission, error)
}

type stdioConn struct {
	api         API
	goals       stdioGoals
	writer      *stdioWriter
	diagnostics io.Writer
	initialized bool
	stopEvents  context.CancelFunc
}

func newStdioCmd(api apiProvider) *cobra.Command {
	return &cobra.Command{
		Use: "stdio", Short: "Serve Karta JSON-RPC v1 on stdin and stdout", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client := api()
			if client == nil {
				return errNoAPI
			}
			return serveStdio(cmd.Context(), client, cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr())
		},
	}
}

func serveStdio(ctx context.Context, api API, in io.Reader, out, diagnostics io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn := stdioConn{api: api, diagnostics: diagnostics, writer: &stdioWriter{enc: json.NewEncoder(out)}}
	conn.goals, _ = api.(stdioGoals)
	lines := bufio.NewScanner(in)
	lines.Buffer(make([]byte, 4096), 512<<10)
	for lines.Scan() {
		var req stdioRequest
		if err := json.Unmarshal(lines.Bytes(), &req); err != nil {
			code := -32700
			if json.Valid(lines.Bytes()) {
				code = -32600
			}
			if err := conn.respond(nil, nil, &stdioError{Code: code, Message: "expected a JSON-RPC request object"}); err != nil {
				return err
			}
			continue
		}
		if req.JSONRPC != "2.0" || req.Method == "" || !validStdioID(req.ID) {
			if err := conn.respond(nil, nil, &stdioError{Code: -32600, Message: "invalid JSON-RPC request"}); err != nil {
				return err
			}
			continue
		}
		if req.ID == nil {
			continue // All supported operations are requests with an ID.
		}
		result, start, err := conn.dispatch(ctx, req)
		if err := conn.respond(req.ID, result, err); err != nil {
			return err
		}
		if start != nil {
			go start()
		}
	}
	return lines.Err()
}

func (s *stdioConn) reportStreamError(err error) {
	if err != nil {
		fmt.Fprintf(s.diagnostics, "zbot: session events: %v\n", err)
	}
}

func validStdioID(id json.RawMessage) bool {
	if len(id) == 0 || string(id) == "null" || id[0] == '"' {
		return true
	}
	return id[0] == '-' || id[0] >= '0' && id[0] <= '9'
}

func (s *stdioConn) respond(id json.RawMessage, result any, err error) error {
	resp := stdioResponse{JSONRPC: "2.0", ID: id}
	if err == nil {
		resp.Result, err = json.Marshal(result)
		if err != nil {
			return err
		}
	} else {
		var daemonErr *APIError
		switch {
		case errors.As(err, &resp.Error):
		case errors.As(err, &daemonErr):
			resp.Error = &stdioError{Code: -32000, Message: daemonErr.Message, Data: daemonErr.Code}
		default:
			resp.Error = &stdioError{Code: -32000, Message: err.Error()}
		}
	}
	return s.writer.write(resp)
}

type stdioGoalParams struct {
	SessionID    string                 `json:"session_id"`
	SubmissionID string                 `json:"submission_id"`
	Input        *c.GoalSubmissionInput `json:"input"`
}

func (s *stdioConn) dispatch(ctx context.Context, req stdioRequest) (any, func(), error) {
	if req.Method == "initialize" {
		return s.initialize(req.Params)
	}
	if !s.initialized {
		return nil, nil, &stdioError{Code: -32000, Message: "initialize the connection first"}
	}
	switch req.Method {
	case "session.create":
		if decodeStdioParams(req.Params, &struct{}{}) != nil {
			return nil, nil, &stdioError{Code: -32602, Message: "session.create takes no parameters"}
		}
		session, err := s.api.CreateSession(ctx, nil)
		return session, nil, err
	case "session.attach", "session.subscribe":
		return s.sessionRequest(ctx, req)
	case "session.unsubscribe":
		if decodeStdioParams(req.Params, &struct{}{}) != nil {
			return nil, nil, &stdioError{Code: -32602, Message: "session.unsubscribe takes no parameters"}
		}
		if s.stopEvents != nil {
			s.stopEvents()
		}
		return true, nil, nil
	case "goal.submit", "goal.read", "goal.cancel":
		result, err := s.goalRequest(ctx, req)
		return result, nil, err
	default:
		return nil, nil, &stdioError{Code: -32601, Message: "method not found"}
	}
}

func (s *stdioConn) initialize(raw json.RawMessage) (any, func(), error) {
	var params struct {
		Version int `json:"protocol_version"`
	}
	if decodeStdioParams(raw, &params) != nil || params.Version != stdioVersion {
		return nil, nil, &stdioError{Code: -32602, Message: "protocol_version must be 1"}
	}
	s.initialized = true
	return params, nil, nil
}

func (s *stdioConn) goalRequest(ctx context.Context, req stdioRequest) (*c.GoalSubmission, error) {
	var params stdioGoalParams
	if err := decodeStdioParams(req.Params, &params); err != nil {
		return nil, &stdioError{Code: -32602, Message: err.Error()}
	}
	if params.SessionID == "" || params.SubmissionID == "" {
		return nil, &stdioError{Code: -32602, Message: "session_id and submission_id are required"}
	}
	if s.goals == nil {
		return nil, &stdioError{Code: -32000, Message: "the client does not support goal submissions"}
	}
	switch req.Method {
	case "goal.submit":
		if params.Input == nil {
			return nil, &stdioError{Code: -32602, Message: "input is required"}
		}
		return s.goals.submitGoal(ctx, params.SessionID, params.SubmissionID, *params.Input)
	case "goal.read":
		return s.goals.readGoal(ctx, params.SessionID, params.SubmissionID)
	default:
		return s.goals.cancelGoal(ctx, params.SessionID, params.SubmissionID)
	}
}

func decodeStdioParams(raw json.RawMessage, dest any) error {
	if len(raw) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dest)
}
