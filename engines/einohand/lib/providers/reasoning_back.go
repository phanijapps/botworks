package providers

import (
	"net/url"
	"regexp"
	"strings"
)

// Which models' makers expect a tool-calling assistant's earlier reasoning
// back on later requests — "interleaved thinking" (Z.ai's name), the
// continuity DeepSeek's thinking mode requires. Borrowed from Freehand
// (`.review/FreeHand`, runtime/providers.py: `_chat_sends_reasoning`).
//
// Other OpenAI-compatible servers often reject unknown fields on assistant
// messages, so for them the engine strips the reasoning before the request.
// Freehand also FILLS `reasoning_content: ""` on a tool-call reply that has
// none for DeepSeek, Kimi, Z.ai and GLM (they reject a MISSING field with
// HTTP 400); the Eino chat model omits an empty field, so that part is not
// borrowed — a reply with no reasoning from those makers has not been seen
// to fail here, and it would need a request-level hook.

var interleavedHosts = []string{
	"deepseek.com", "moonshot.ai", "moonshot.cn", "kimi.ai", "kimi.com",
	"bigmodel.cn", "z.ai", "minimax.io", "minimax.cn", "minimaxi.com",
	"aliyuncs.com", "qwencloud.com", "openrouter.ai",
}

var interleavedModel = regexp.MustCompile(`^(?:deepseek-(?:reasoner|r\d|v3\.2|v[4-9]|flash)|kimi-k[2-9]|glm-(?:4\.[5-9]|[5-9])|minimax-m[2-9]|qwen[3-9]|qwq)`)

// SendsReasoningBack reports whether earlier reasoning goes back to this
// provider for this model: by the model's name first (a GLM or a DeepSeek
// served through any gateway keeps its maker's expectation), then by the
// endpoint's host.
func SendsReasoningBack(prov Provider, model string) bool {
	if interleavedModel.MatchString(modelSlug(model)) {
		return true
	}
	host := hostOf(prov.BaseURL)
	for _, h := range interleavedHosts {
		if strings.HasSuffix(host, h) {
			return true
		}
	}
	return false
}

// modelSlug is the model id's last path segment, lower-cased, without a
// snapshot suffix ("zai/glm-5.3" and "glm-5.3" are the same model;
// "deepseek-v4.1-flash:cloud" keeps its tag, the pattern matches the prefix).
func modelSlug(model string) string {
	raw := strings.ToLower(strings.TrimSpace(model))
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		raw = raw[i+1:]
	}
	if i := strings.Index(raw, "@"); i >= 0 {
		raw = raw[:i]
	}
	return raw
}

func hostOf(base string) string {
	if u, err := url.Parse(strings.TrimSpace(base)); err == nil && u.Host != "" {
		return strings.ToLower(u.Hostname())
	}
	return strings.ToLower(strings.TrimSpace(base))
}
