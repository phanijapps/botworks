package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

type responseItem struct {
	Type             string `json:"type"`
	Status           string `json:"status"`
	ID               string `json:"id"`
	CallID           string `json:"call_id"`
	Name             string `json:"name"`
	Namespace        string `json:"namespace"`
	Arguments        string `json:"arguments"`
	EncryptedContent string `json:"encrypted_content"`
	Content          []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}
type responseTerminal struct {
	Status string            `json:"status"`
	Output []json.RawMessage `json:"output"`
	Error  struct {
		Code string `json:"code"`
	} `json:"error"`
	Usage struct {
		Input  *int64 `json:"input_tokens"`
		Output *int64 `json:"output_tokens"`
		// the Responses API's spelling of the cached input (S0)
		InputDetails *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}
type responseEvent struct {
	Type     string           `json:"type"`
	Sequence *int64           `json:"sequence_number"`
	Delta    string           `json:"delta"`
	Response responseTerminal `json:"response"`
	Code     string           `json:"code"`
}

func (c *ChatClient) accountCompletion(ctx context.Context, p Provider, model string, messages []ChatMessage, tools []ChatToolDef, onDelta func(ChatStreamDelta)) (ChatResponse, error) {
	if err := p.CheckModelAdmission(model); err != nil {
		return ChatResponse{}, err
	}
	ctx, token, release, err := p.account.authority.Acquire(ctx, p.account.id, p.account.epoch, model)
	if err != nil {
		return ChatResponse{}, err
	}
	defer release()
	body, err := responseBody(p, model, messages, tools, ReasoningEffort(ctx, p, model))
	if err != nil {
		return ChatResponse{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, accountOrigin+"/responses", bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	client := c.AccountHTTP
	if client == nil {
		client = accountHTTPClient()
	}
	resp, err := client.Do(req)
	if err != nil {
		return ChatResponse{}, &Failure{Reason: ReasonUnreachable, Err: errors.New("ChatGPT inference unavailable")}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ChatResponse{}, accountFailure(p, resp.StatusCode, resp.Body)
	}
	// The plan endpoint may omit Content-Type on a successful SSE response.
	// The terminal event, not the response header, establishes completion.
	// A JSON response is never treated as successful streamed inference.
	if strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "json") {
		return ChatResponse{}, errors.New("ChatGPT returned JSON instead of the requested event stream")
	}
	result, err := walkResponses(ctx, p, model, resp.Body, tools, onDelta)
	if err != nil {
		return result, err
	}
	if ctx.Err() != nil {
		return ChatResponse{}, ctx.Err()
	}
	if err := p.CheckAdmission(); err != nil {
		return ChatResponse{}, err
	}
	return result, nil
}

func walkResponses(ctx context.Context, p Provider, model string, body io.Reader, tools []ChatToolDef, onDelta func(ChatStreamDelta)) (ChatResponse, error) {
	scan := bufio.NewScanner(io.LimitReader(body, 32<<20))
	scan.Buffer(make([]byte, 4096), 4<<20)
	var data []string
	var lastSequence int64
	haveSequence := false
	for scan.Scan() {
		if ctx.Err() != nil {
			return ChatResponse{}, ctx.Err()
		}
		line := scan.Text()
		if strings.HasPrefix(line, "data:") {
			data = append(data, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			continue
		}
		if line != "" || len(data) == 0 {
			continue
		}
		var event responseEvent
		if json.Unmarshal([]byte(strings.Join(data, "\n")), &event) != nil {
			return ChatResponse{}, errors.New("invalid ChatGPT event")
		}
		data = nil
		if event.Sequence != nil {
			if haveSequence && *event.Sequence <= lastSequence {
				if *event.Sequence == lastSequence {
					continue
				}
				return ChatResponse{}, errors.New("out-of-order ChatGPT stream event")
			}
			lastSequence = *event.Sequence
			haveSequence = true
		}
		switch event.Type {
		case "response.output_text.delta":
			if onDelta != nil && event.Delta != "" {
				onDelta(ChatStreamDelta{Kind: DeltaContent, Text: event.Delta})
			}
		case "response.completed":
			result, err := completedResponse(p, model, event.Response, tools)
			if err != nil {
				return ChatResponse{}, err
			}
			if ctx.Err() != nil {
				return ChatResponse{}, ctx.Err()
			}
			return result, nil
		case "response.failed", "response.incomplete", "error":
			failure := ChatResponse{Usage: event.Response.usage()}
			if event.Code == "subscription_sharing_usage_limit_exceeded" || event.Response.Error.Code == "subscription_sharing_usage_limit_exceeded" {
				return failure, accountQuota(p, 429)
			}
			if code := firstNonEmptyStr(event.Code, event.Response.Error.Code); code != "" {
				return failure, planFailure(p, 502, code)
			}
			return failure, errors.New("ChatGPT response failed or incomplete")
		}
	}
	return ChatResponse{}, errors.New("ChatGPT stream ended without response.completed")
}

func (terminal responseTerminal) usage() ChatUsage {
	var usage ChatUsage
	if terminal.Usage.Input != nil {
		usage.PromptReported = true
		usage.PromptTokens = *terminal.Usage.Input
	}
	if terminal.Usage.Output != nil {
		usage.CompletionReported = true
		usage.CompletionTokens = *terminal.Usage.Output
	}
	if d := terminal.Usage.InputDetails; d != nil && d.CachedTokens != nil {
		usage.CachedTokens, usage.CachedTokensReported = *d.CachedTokens, true
	}
	return usage
}

func completedResponse(p Provider, model string, terminal responseTerminal, tools []ChatToolDef) (ChatResponse, error) {
	if terminal.Status != "completed" {
		return ChatResponse{}, errors.New("ChatGPT response not complete")
	}
	out := ChatResponse{Message: ChatMessage{Role: "assistant"}, FinishReason: "stop", Usage: terminal.usage()}
	replay := &ResponseReplay{Version: 1, Binding: replayBinding(p, model)}

	offered := map[string]bool{}
	for _, tool := range tools {
		offered[tool.Function.Name] = true
	}
	calls := map[string]bool{}
	itemIDs := map[string]bool{}
	for _, raw := range terminal.Output {
		var item responseItem
		if json.Unmarshal(raw, &item) != nil {
			return ChatResponse{}, errors.New("invalid ChatGPT output item")
		}
		if item.ID == "" || itemIDs[item.ID] || (item.Status != "" && item.Status != "completed") {
			return ChatResponse{}, errors.New("invalid or incomplete ChatGPT output item")
		}
		itemIDs[item.ID] = true
		switch item.Type {
		case "message":
			for _, content := range item.Content {
				if content.Type == "output_text" {
					out.Message.Content += content.Text
				}
			}
			replay.Items = append(replay.Items, raw)
		case "reasoning":
			if item.EncryptedContent != "" {
				replay.Items = append(replay.Items, raw)
			}
		case "function_call":
			var args map[string]json.RawMessage
			if item.ID == "" || item.CallID == "" || !strings.HasPrefix(item.CallID, "call_") || calls[item.CallID] || !offered[item.Name] || (item.Namespace != "" && item.Namespace != "local") || json.Unmarshal([]byte(item.Arguments), &args) != nil || args == nil {
				return ChatResponse{}, errors.New("invalid ChatGPT tool call")
			}
			calls[item.CallID] = true
			call := ChatToolCall{ID: item.CallID, Type: "function"}
			call.Function.Name = item.Name
			call.Function.Arguments = item.Arguments
			out.Message.ToolCalls = append(out.Message.ToolCalls, call)
			replay.Items = append(replay.Items, raw)
			out.FinishReason = "tool_calls"
		default:
			return ChatResponse{}, errors.New("unsupported ChatGPT output item")
		}
	}
	if out.Message.Content == "" && len(out.Message.ToolCalls) == 0 {
		return ChatResponse{}, errors.New("ChatGPT returned no usable output")
	}
	if len(replay.Items) > 0 {
		out.Message.Replay = replay
	}
	return out, nil
}
