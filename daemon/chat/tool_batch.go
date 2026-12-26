package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"zbot/engine/einohand/lib/providers"
	"zbot/zh/domain"
)

// toolChatDefs maps the provider's tools to OpenAI defs.
func toolChatDefs(p domain.Provider) []providers.ChatToolDef {
	var defs []providers.ChatToolDef
	for _, tool := range p.Tools() {
		d := tool.Def()
		var params any
		_ = json.Unmarshal([]byte(d.ParamsJSON), &params)
		def := providers.ChatToolDef{Type: "function"}
		def.Function.Name = d.Name
		def.Function.Description = d.Description
		def.Function.Parameters = params
		defs = append(defs, def)
	}
	// Sort the wire copy only. Execution still uses the authorized provider.
	slices.SortStableFunc(defs, func(a, b providers.ChatToolDef) int {
		return cmp.Compare(a.Function.Name, b.Function.Name)
	})
	return defs
}

// A serialized wire definition cannot declare independence. Only the
// authorized tool implementation may prepare a request-local read.
func prepareRead(p domain.Provider, call providers.ChatToolCall) func(context.Context) domain.Result {
	for _, t := range p.Tools() {
		if t.Def().Name != call.Function.Name {
			continue
		}
		reader, ok := t.(domain.IndependentReader)
		if !ok {
			return nil
		}
		run := reader.PrepareRead(call.Function.Arguments)
		if run == nil {
			return nil
		}
		return func(ctx context.Context) domain.Result { return observedTool(ctx, run) }
	}
	return nil
}

func executeTool(ctx context.Context, p domain.Provider, call providers.ChatToolCall) domain.Result {
	return observedTool(ctx, func(ctx context.Context) domain.Result {
		return domain.Execute(ctx, p, call.Function.Name, call.Function.Arguments)
	})
}

func observedTool(ctx context.Context, run func(context.Context) domain.Result) domain.Result {
	tool := domain.StartPhase(ctx, domain.ToolCall)
	result := run(ctx)
	tool.EndTool(ctx, result.Failed || result.Err != nil, len(result.Output))
	return result
}
