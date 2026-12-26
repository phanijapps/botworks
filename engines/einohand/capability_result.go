package einohand

// How a capability dispatch's result is read and rendered: a typed
// refusal's code, the error text, what the person sees of a post-tool
// hook decision, and the bounded echo of model-authored text.

import (
	"encoding/json"
	"regexp"
	"strings"

	"zbot/zh/domain"
)

// typedRefusalCode reads a typed refusal's code off a result that begins
// with one (`[not_offered] …`); "" when the output is not one.
func typedRefusalCode(output string) string {
	if len(output) < 2 || output[0] != '[' {
		return ""
	}
	end := strings.IndexByte(output, ']')
	if end < 0 {
		return ""
	}
	switch code := output[1:end]; code {
	case CodeInvalidInput, CodeNotAvailable, CodeNotOffered, CodeDenied, CodeTimeout, CodeCancelled, CodeExitNonzero:
		return code
	}
	return ""
}

// sanitisePost is what the person reads of a post-tool decision (the first
// engine never shows a post hook's own words).
func sanitisePost(d domain.HookDecision) domain.HookDecision {
	safe := d
	safe.Context = map[string]any{"result_saved_locally": true}
	switch {
	case d.Action == domain.HookBlock:
		safe.Reason = "tool result not approved"
	case d.Reason != "":
		safe.Reason = "tool review requires attention"
	}
	return safe
}

func errText(res domain.Result) string {
	if res.Err != nil {
		return res.Err.Error()
	}
	return ""
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return " — " + reason
}

func toolInput(args json.RawMessage) map[string]any {
	var m map[string]any
	if err := json.Unmarshal(args, &m); err != nil {
		return map[string]any{}
	}
	return m
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

var unprintable = regexp.MustCompile(`[^\P{C}\t]+`)

// firstWord is a verb's family word ("" when there is none).
func firstWord(verb string) string {
	if f := strings.Fields(verb); len(f) > 0 {
		return f[0]
	}
	return ""
}

// printable bounds model-authored text that a refusal echoes (a verb, a
// name) and drops control characters.
func printable(s string, max int) string {
	return boundTo(strings.TrimSpace(unprintable.ReplaceAllString(s, " ")), max)
}
