package einohand

import (
	"context"
	"errors"
	"fmt"
	einoopenai "github.com/cloudwego/eino-ext/components/model/openai"
	"net/http"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/providers"
)

const replayExtra = "botworks.responses.replay"

type responsesModel struct {
	provider providers.Provider
	modelID  string
	tools    []providers.ChatToolDef
	client   *providers.ChatClient
}

func (m *responsesModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	next := *m
	next.tools = nil
	for _, tool := range tools {
		var d providers.ChatToolDef
		d.Type = "function"
		d.Function.Name = tool.Name
		d.Function.Description = tool.Desc
		if tool.ParamsOneOf != nil {
			params, err := tool.ToJSONSchema()
			if err != nil {
				return nil, err
			}
			d.Function.Parameters = params
		} else {
			d.Function.Parameters = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		next.tools = append(next.tools, d)
	}
	return &next, nil
}
func (m *responsesModel) Generate(ctx context.Context, input []*schema.Message, _ ...model.Option) (*schema.Message, error) {
	messages := make([]providers.ChatMessage, 0, len(input))
	for _, item := range input {
		if len(item.MultiContent) > 0 || len(item.UserInputMultiContent) > 0 {
			return nil, errors.New("ChatGPT plan model requires supported text input")
		}
		msg := providers.ChatMessage{Role: string(item.Role), Content: item.Content, ToolCallID: item.ToolCallID, Name: item.ToolName}
		if item.Extra != nil {
			msg.Replay, _ = item.Extra[replayExtra].(*providers.ResponseReplay)
		}
		for _, tc := range item.ToolCalls {
			call := providers.ChatToolCall{ID: tc.ID, Type: tc.Type}
			call.Function.Name = tc.Function.Name
			call.Function.Arguments = tc.Function.Arguments
			msg.ToolCalls = append(msg.ToolCalls, call)
		}
		messages = append(messages, msg)
	}
	out, err := m.client.ChatCompletion(ctx, m.provider, m.modelID, "", messages, m.tools)
	if err != nil {
		return nil, err
	}
	result := &schema.Message{Role: schema.Assistant, Content: out.Message.Content, ResponseMeta: &schema.ResponseMeta{FinishReason: out.FinishReason, Usage: &schema.TokenUsage{PromptTokens: int(out.Usage.PromptTokens), CompletionTokens: int(out.Usage.CompletionTokens), TotalTokens: int(out.Usage.PromptTokens + out.Usage.CompletionTokens)}}}
	for _, call := range out.Message.ToolCalls {
		result.ToolCalls = append(result.ToolCalls, schema.ToolCall{ID: call.ID, Type: call.Type, Function: schema.FunctionCall{Name: call.Function.Name, Arguments: call.Function.Arguments}})
	}
	if out.Message.Replay != nil {
		result.Extra = map[string]any{replayExtra: out.Message.Replay}
	}
	return result, nil
}
func (m *responsesModel) Stream(ctx context.Context, input []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	// The engine's ordinary Generate loop needs only the validated terminal
	// response. The common transport still consumes the live upstream stream.
	response, err := m.Generate(ctx, input, opts...)
	if err != nil {
		return nil, err
	}
	return schema.StreamReaderFromArray([]*schema.Message{response}), nil
}
func replayOf(message *schema.Message) string {
	if message == nil {
		return ""
	}
	replay, _ := message.Extra[replayExtra].(*providers.ResponseReplay)
	return providers.EncodeReplay(replay)
}

func defaultChatModel(ctx context.Context, prov providers.Provider, token, modelID string) (model.ToolCallingChatModel, error) {
	if prov.IsAccountBacked() {
		if local, _ := ctx.Value(localModelContextKey{}).(bool); local {
			return nil, fmt.Errorf("local-only model required")
		}
		return &responsesModel{provider: prov, modelID: modelID, client: providers.NewChatClient()}, nil
	}
	cfg := &einoopenai.ChatModelConfig{BaseURL: prov.BaseURL, APIKey: token, Model: modelID, ExtraFields: providers.ReasoningFields(ctx, prov, modelID)}
	if local, _ := ctx.Value(localModelContextKey{}).(bool); local {
		cfg.HTTPClient = &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return einoopenai.NewChatModel(ctx, cfg)
}
