package providers

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"unicode"
)

// ReasoningEfforts returns verified controls for the configured endpoint.
func (m Model) ReasoningEfforts(p Provider) []string {
	if m.ThinkingKnown && m.ProviderFingerprint == Fingerprint(p) {
		return m.ThinkingEfforts
	}
	levels := m.CatalogEffortLevels
	// A bound metadata toggle needs a known wire transport. Ollama's native
	// discovery above has precedence regardless of the catalog binding.
	host := reasoningHost(p)
	if !m.CatalogThinkingToggle || (host != "api.z.ai" && host != "open.bigmodel.cn" && host != "openrouter.ai") {
		return levels
	}
	if len(levels) == 0 {
		return []string{"off", "on"}
	}
	if len(levels) < 16 && !slices.Contains(levels, "none") && !slices.Contains(levels, "off") {
		return append(slices.Clone(levels), "off")
	}
	return levels
}

// ReasoningEfforts returns the controls on a flattened catalog entry.
func (m CatalogModel) ReasoningEfforts(p Provider) []string {
	return (Model{ThinkingKnown: m.ThinkingKnown, ThinkingEfforts: m.ThinkingEfforts, ProviderFingerprint: m.ProviderFingerprint, CatalogEffortLevels: m.CatalogEffortLevels, CatalogThinkingToggle: m.CatalogThinkingToggle}).ReasoningEfforts(p)
}

// validReasoningEffort accepts named provider levels without allowing control characters.
func validReasoningEffort(level string) bool {
	return len(level) > 0 && len(level) <= 32 && strings.IndexFunc(level, func(r rune) bool {
		return !unicode.IsLower(r) && !unicode.IsDigit(r) && r != '-' && r != '_'
	}) == -1
}

// ollamaThinking interprets explicit model controls, or the older capability
// declaration and known model families when the server predates thinking.values.
func ollamaThinking(values []json.RawMessage, capabilities []string, architecture, model string) (bool, []string) {
	if values != nil {
		var levels []string
		for _, raw := range values {
			var level string
			switch string(raw) {
			case "true":
				level = "on"
			case "false":
				level = "off"
			default:
				if json.Unmarshal(raw, &level) != nil {
					continue
				}
			}
			if validReasoningEffort(level) && !slices.Contains(levels, level) && len(levels) < 16 {
				levels = append(levels, level)
			}
		}
		if len(levels) == 1 && levels[0] == "off" {
			return true, nil
		}
		return true, levels
	}
	if !slices.Contains(capabilities, "thinking") {
		return capabilities != nil, nil
	}
	switch {
	case architecture == "gpt-oss":
		return true, []string{"low", "medium", "high"}
	case strings.HasPrefix(model, "glm-5.3"), strings.HasPrefix(model, "glm-5.4"):
		return true, []string{"low", "high", "max"}
	case strings.HasPrefix(model, "glm-5.2"):
		return true, []string{"none", "high", "max"}
	default:
		return true, []string{"off", "on"}
	}
}

type reasoningKey struct{}

type reasoningChoice struct {
	provider, fingerprint, model, effort string
}

// WithReasoningEffort binds an admitted choice to its model for the lifetime
// of one request, including subsequent tool rounds.
func WithReasoningEffort(ctx context.Context, p Provider, model, effort string) context.Context {
	return context.WithValue(ctx, reasoningKey{}, reasoningChoice{p.Name, Fingerprint(p), model, effort})
}

// ReasoningEffort returns the selected effort only for its original model.
func ReasoningEffort(ctx context.Context, p Provider, model string) string {
	choice, _ := ctx.Value(reasoningKey{}).(reasoningChoice)
	if choice.provider == p.Name && choice.fingerprint == Fingerprint(p) && choice.model == model {
		if choice.effort == "default" {
			return ""
		}
		return choice.effort
	}
	return ""
}

// HasReasoningOverride distinguishes explicit provider defaults from agent inheritance.
func HasReasoningOverride(ctx context.Context, p Provider, model string) bool {
	choice, ok := ctx.Value(reasoningKey{}).(reasoningChoice)
	return ok && choice.provider == p.Name && choice.fingerprint == Fingerprint(p) && choice.model == model
}

// ReasoningLabel exposes the admitted model choice in existing execution logs.
func ReasoningLabel(ctx context.Context, provider, model string) string {
	choice, _ := ctx.Value(reasoningKey{}).(reasoningChoice)
	if choice.provider == provider && choice.model == model && choice.effort != "" && choice.effort != "default" {
		return " · reasoning " + choice.effort
	}
	return ""
}

// ReasoningFields adapts the admitted effort to the OpenAI-compatible endpoint.
// ChatGPT's separate Responses transport consumes ReasoningEffort directly.
func ReasoningFields(ctx context.Context, p Provider, model string) map[string]any {
	effort := ReasoningEffort(ctx, p, model)
	if effort == "" {
		return nil
	}
	host := reasoningHost(p)
	switch host {
	case "openrouter.ai":
		if effort == "on" || effort == "off" {
			return map[string]any{"reasoning": map[string]bool{"enabled": effort == "on"}}
		}
		return map[string]any{"reasoning": map[string]string{"effort": effort}}
	case "api.z.ai", "open.bigmodel.cn":
		if effort == "none" || effort == "off" {
			return map[string]any{"thinking": map[string]string{"type": "disabled"}}
		}
		fields := map[string]any{"thinking": map[string]string{"type": "enabled"}}
		if effort != "on" {
			fields["reasoning_effort"] = effort
		}
		return fields
	}
	// Ollama's compatibility API maps none to false and recognized
	// nonzero efforts to true on boolean-only models.
	switch effort {
	case "off":
		effort = "none"
	case "on":
		effort = "medium"
	}
	return map[string]any{"reasoning_effort": effort}
}

func reasoningHost(p Provider) string {
	endpoint, err := url.Parse(p.BaseURL)
	if err != nil {
		return ""
	}
	return endpoint.Hostname()
}
