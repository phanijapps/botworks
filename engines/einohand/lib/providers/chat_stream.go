package providers

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func readChatStream(body io.ReadCloser, onDelta func(ChatStreamDelta)) (ChatResponse, error) {
	// SSE walk: data lines accumulate into events (multi-line data joins
	// with newlines per the SSE spec) until the blank-line delimiter; the
	// [DONE] sentinel or EOF ends the stream. Completion state is tracked:
	// a stream that ends with NEITHER the sentinel NOR a finish reason is a
	// TRUNCATION, not a success.
	var out ChatResponse
	out.Message.Role = "assistant"
	type frag struct{ id, name, args string }
	frags := map[int]*frag{}
	var event assembly
	sawDone := false
	sawFinish := false
	errorEvent := false
	process := func(payload string) error {
		if payload == "[DONE]" && !errorEvent {
			sawDone = true
			return errStopStream
		}
		var chunk chatChunkRaw
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			return &Failure{Reason: ReasonMalformed, Err: fmt.Errorf("decode stream chunk: %w", err)}
		}
		if chunk.Usage != nil {
			out.Usage = *chunk.Usage
		}
		if errorEvent || chunk.Error != nil {
			return &Failure{Reason: ReasonMalformed, Err: errors.New("provider reported a stream error")}
		}
		if len(chunk.Choices) == 0 {
			return nil // usage-only chunks
		}
		if sawFinish || len(chunk.Choices) != 1 {
			return &Failure{Reason: ReasonMalformed, Err: errors.New("unexpected choice in stream")}
		}
		ch := chunk.Choices[0]
		if ch.FinishReason != "" {
			sawFinish = true
			out.FinishReason = ch.FinishReason
		}
		d := ch.Delta
		if rc := firstNonEmptyStr(d.ReasoningContent, d.Reasoning); rc != "" {
			out.Message.Reasoning += rc
			onDelta(ChatStreamDelta{Kind: DeltaReasoning, Text: rc})
		}
		if d.Content != "" {
			out.Message.Content += d.Content
			onDelta(ChatStreamDelta{Kind: DeltaContent, Text: d.Content})
		}
		for _, tc := range d.ToolCalls {
			if tc.Type != "" && tc.Type != "function" || tc.Index == nil && (len(d.ToolCalls) > 1 || len(frags) > 1) {
				return &Failure{Reason: ReasonMalformed, Err: errors.New("ambiguous tool fragment")}
			}
			idx := 0
			if tc.Index != nil {
				idx = *tc.Index
			}
			f, ok := frags[idx]
			if !ok {
				f = &frag{}
				frags[idx] = f
			}
			if tc.ID != "" {
				if f.id != "" && f.id != tc.ID {
					return &Failure{Reason: ReasonMalformed, Err: errors.New("conflicting tool identity")}
				}
				f.id = tc.ID
			}
			// Name fragments ACCUMULATE (a provider may split the name).
			f.name += tc.Function.Name
			f.args += tc.Function.Arguments
		}
		return nil
	}
	br := http.MaxBytesReader(nil, body, 64<<20)
	sc := bufio.NewScanner(br)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "":
			if payload := event.take(); payload != "" || errorEvent {
				if err := process(payload); err != nil {
					if errors.Is(err, errStopStream) {
						sawDone = true
						err = nil
					}
					if err != nil {
						return out, err
					}
					break
				}
			}
		case strings.HasPrefix(line, "event:") && strings.TrimSpace(strings.TrimPrefix(line, "event:")) == "error":
			errorEvent = true
		case strings.HasPrefix(line, "data:"):
			event.data.WriteString(strings.TrimSpace(strings.TrimPrefix(line, "data:")))
			event.data.WriteString("\n")
		default:
			// event:/comment lines are not payloads
		}
		if sawDone {
			break
		}
	}
	if err := sc.Err(); err != nil {
		return out, &Failure{Reason: ReasonUnreachable, Err: fmt.Errorf("read stream: %w", err)}
	}
	if payload := event.take(); !sawDone && (payload != "" || errorEvent) {
		if err := process(payload); err != nil && !errors.Is(err, errStopStream) {
			return out, err
		}
	}
	if !sawDone && !sawFinish {
		return out, &Failure{Reason: ReasonMalformed, Err: fmt.Errorf("stream truncated: ended without [DONE] or a finish reason")}
	}
	if err := sc.Err(); err != nil {
		return out, &Failure{Reason: ReasonUnreachable, Err: fmt.Errorf("read stream: %w", err)}
	}
	// Dispatch order is the provider's index, not first arrival. Require
	// contiguous slots and a complete object before returning any batch.
	ids := make(map[string]bool, len(frags))
	var calls []ChatToolCall
	for idx := range len(frags) {
		f := frags[idx]
		var args map[string]json.RawMessage
		if f == nil || f.id == "" || ids[f.id] || f.name == "" || out.FinishReason != "tool_calls" ||
			json.Unmarshal([]byte(f.args), &args) != nil || args == nil {
			return out, &Failure{Reason: ReasonMalformed, Err: errors.New("incomplete streamed tool call")}
		}
		ids[f.id] = true
		var call ChatToolCall
		call.ID = f.id
		call.Type = "function"
		call.Function.Name = f.name
		call.Function.Arguments = f.args
		calls = append(calls, call)
	}
	out.Message.ToolCalls = calls
	return out, nil
}

// assembly accumulates multi-line SSE data payloads.
type assembly struct{ data strings.Builder }

// take returns the joined payload (trailing newline trimmed) and resets.
func (a *assembly) take() string {
	if a.data.Len() == 0 {
		return ""
	}
	payload := strings.TrimSuffix(a.data.String(), "\n")
	a.data.Reset()
	return payload
}

// errStopStream is the internal [DONE] stop signal.
var errStopStream = errors.New("stream done")
