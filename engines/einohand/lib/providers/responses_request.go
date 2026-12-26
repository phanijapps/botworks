package providers

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
)

// ResponseReplay is private, versioned replay material scoped to one account
// binding. It never enters generic chat JSON or public Timeline events.
type ResponseReplay struct {
	Version int               `json:"version"`
	Binding string            `json:"binding"`
	Items   []json.RawMessage `json:"items"`
}
type responseInput struct {
	Type      string  `json:"type,omitempty"`
	Role      string  `json:"role,omitempty"`
	Content   string  `json:"content,omitempty"`
	CallID    string  `json:"call_id,omitempty"`
	Name      string  `json:"name,omitempty"`
	Namespace string  `json:"namespace,omitempty"`
	Arguments string  `json:"arguments,omitempty"`
	Output    *string `json:"output,omitempty"`
}
type responseFunction struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
	Strict      bool            `json:"strict"`
}
type responseNamespace struct {
	Type        string             `json:"type"`
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Tools       []responseFunction `json:"tools"`
}
type responseRequest struct {
	Model     string              `json:"model"`
	Input     []json.RawMessage   `json:"input"`
	Tools     []responseNamespace `json:"tools,omitempty"`
	Store     bool                `json:"store"`
	Stream    bool                `json:"stream"`
	Include   []string            `json:"include"`
	Reasoning map[string]string   `json:"reasoning,omitempty"`
}

func wireCallID(id string) string {
	if strings.HasPrefix(id, "call_") {
		return id
	}
	digest := sha256.Sum256([]byte(id))
	return "call_" + hex.EncodeToString(digest[:16])
}
func responseBody(p Provider, model string, messages []ChatMessage, tools []ChatToolDef, effort string) ([]byte, error) {
	request := responseRequest{Model: model, Stream: true, Include: []string{"reasoning.encrypted_content"}, Input: []json.RawMessage{}}
	if effort != "" {
		request.Reasoning = map[string]string{"effort": effort}
	}
	appendInput := func(item responseInput) error {
		raw, err := json.Marshal(item)
		if err == nil {
			request.Input = append(request.Input, raw)
		}
		return err
	}
	for _, message := range messages {
		if message.Role == "assistant" && message.Replay != nil && message.Replay.Version == 1 && message.Replay.Binding == replayBinding(p, model) && replayMatches(message) {
			request.Input = append(request.Input, message.Replay.Items...)
			continue
		}
		role := message.Role
		switch role {
		case "system":
			role = "developer"
		case "summary":
			role = "assistant"
		case "user", "assistant", "developer":
		case "tool":
			if err := appendInput(responseInput{Type: "function_call_output", CallID: wireCallID(message.ToolCallID), Output: &message.Content}); err != nil {
				return nil, err
			}
			continue
		default:
			return nil, errors.New("unsupported message role")
		}
		if message.Content != "" {
			if err := appendInput(responseInput{Type: "message", Role: role, Content: message.Content}); err != nil {
				return nil, err
			}
		}
		for _, call := range message.ToolCalls {
			if err := appendInput(responseInput{Type: "function_call", CallID: wireCallID(call.ID), Name: call.Function.Name, Namespace: "local", Arguments: call.Function.Arguments}); err != nil {
				return nil, err
			}
		}
	}
	if len(tools) > 0 {
		group := responseNamespace{Type: "namespace", Name: "local", Description: "Local workspace tools"}
		for _, tool := range tools {
			params, err := json.Marshal(tool.Function.Parameters)
			if err != nil {
				return nil, err
			}
			if string(params) == "null" {
				params = json.RawMessage(`{"type":"object","properties":{}}`)
			}
			group.Tools = append(group.Tools, responseFunction{Type: "function", Name: tool.Function.Name, Description: tool.Function.Description, Parameters: params})
		}
		request.Tools = []responseNamespace{group}
	}
	body, err := json.Marshal(request)
	if err == nil && len(body) > 16<<20 {
		return nil, errors.New("ChatGPT request exceeds bounded context size")
	}
	return body, err
}

// EncodeReplay returns only versioned private replay material.
func EncodeReplay(replay *ResponseReplay) string {
	if replay == nil {
		return ""
	}
	raw, err := json.Marshal(replay)
	if err != nil || len(raw) > 4<<20 {
		return ""
	}
	return string(raw)
}

// DecodeReplay restores private replay from conversation storage.
func DecodeReplay(raw string) *ResponseReplay {
	if raw == "" || len(raw) > 4<<20 {
		return nil
	}
	var replay ResponseReplay
	if json.Unmarshal([]byte(raw), &replay) != nil || replay.Version != 1 || replay.Binding == "" {
		return nil
	}
	return &replay
}

func replayMatches(message ChatMessage) bool {
	text := ""
	calls := 0
	for _, raw := range message.Replay.Items {
		var item responseItem
		if json.Unmarshal(raw, &item) != nil {
			return false
		}
		switch item.Type {
		case "message":
			for _, content := range item.Content {
				if content.Type == "output_text" {
					text += content.Text
				}
			}
		case "reasoning":
			if item.EncryptedContent == "" {
				return false
			}
		case "function_call":
			if calls >= len(message.ToolCalls) {
				return false
			}
			call := message.ToolCalls[calls]
			if call.ID != item.CallID || call.Function.Name != item.Name || call.Function.Arguments != item.Arguments {
				return false
			}
			calls++
		default:
			return false
		}
	}
	return text == message.Content && calls == len(message.ToolCalls)
}

func replayBinding(p Provider, model string) string { return Fingerprint(p) + "\x00" + model }

// ReplayMatchesBinding identifies private replay usable by this account model.
func ReplayMatchesBinding(replay *ResponseReplay, p Provider, model string) bool {
	return p.IsAccountBacked() && replay != nil && replay.Version == 1 && replay.Binding == replayBinding(p, model)
}

// ReplayBytes measures private replay omitted from generic chat serialization.
func ReplayBytes(replay *ResponseReplay) int {
	if replay == nil {
		return 0
	}
	n := 0
	for _, item := range replay.Items {
		n += len(item)
	}
	return n
}
