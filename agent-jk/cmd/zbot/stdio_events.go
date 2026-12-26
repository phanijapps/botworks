package main

import (
	"context"
	"encoding/json"
)

func (s *stdioConn) sessionRequest(ctx context.Context, req stdioRequest) (any, func(), error) {
	var params struct {
		SessionID string `json:"session_id"`
	}
	if decodeStdioParams(req.Params, &params) != nil || params.SessionID == "" {
		return nil, nil, &stdioError{Code: -32602, Message: "session_id is required"}
	}
	if req.Method == "session.attach" {
		state, err := s.api.GetSessionState(ctx, params.SessionID)
		return state, nil, err
	}
	if s.stopEvents != nil {
		s.stopEvents()
	}
	streamCtx, stop := context.WithCancel(ctx)
	s.stopEvents = stop
	return params, func() { s.reportStreamError(s.forwardEvents(streamCtx, params.SessionID, req.ID)) }, nil
}

type stdioEvent struct {
	SessionID      string          `json:"session_id"`
	SubscriptionID json.RawMessage `json:"subscription_id"`
	Event          string          `json:"event,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
	Error          string          `json:"error,omitempty"`
}

func (s *stdioConn) forwardEvents(ctx context.Context, sessionID string, subscriptionID json.RawMessage) error {
	send := func(method string, params stdioEvent) error {
		params.SessionID = sessionID
		params.SubscriptionID = subscriptionID
		return s.writer.write(struct {
			JSONRPC string     `json:"jsonrpc"`
			Method  string     `json:"method"`
			Params  stdioEvent `json:"params"`
		}{"2.0", method, params})
	}
	frames, errs, closeStream, err := s.api.Stream(ctx, sessionID)
	if err == nil {
		defer closeStream()
		for frame := range frames {
			if ctx.Err() != nil {
				return nil
			}
			if err := send("session.event", stdioEvent{Event: frame.Event, Data: json.RawMessage(frame.Data)}); err != nil {
				return err
			}
		}
		err = <-errs
	}
	if ctx.Err() != nil {
		return nil
	}
	var end stdioEvent
	if err != nil {
		end.Error = err.Error()
	}
	return send("session.events_closed", end)
}
