package registry

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Sentinel errors for `$<agent> <prompt>` command parsing and lookup.
var (
	ErrMissingAgentPrompt = errors.New("agent command requires a prompt")
	ErrUnknownAgent       = errors.New("unknown agent")
)

// ParseAgentCommand parses a leading `$<agent> <prompt>` command (e.g.,
// `$coder fix the race test`). Agent names must start with an ASCII letter so
// currency values like `$100` are never misparsed as agent commands.
func ParseAgentCommand(text string) (agentName, prompt string, ok bool, err error) {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "$") || len(trimmed) < 2 {
		return "", text, false, nil
	}
	rest := trimmed[1:]
	if !isASCIIAlpha(rune(rest[0])) {
		return "", text, false, nil
	}
	end := 1
	for end < len(rest) && isAgentNameChar(rune(rest[end])) {
		end++
	}
	// If non-whitespace punctuation immediately follows (e.g. `$USD/EUR`),
	// treat it as plain text rather than an agent command.
	if end < len(rest) {
		nextRune, _ := utf8.DecodeRuneInString(rest[end:])
		if !unicode.IsSpace(nextRune) {
			return "", text, false, nil
		}
	}
	name := rest[:end]
	body := strings.TrimSpace(rest[end:])
	if body == "" {
		return name, "", true, fmt.Errorf("%w: `$%s` needs a message after it", ErrMissingAgentPrompt, name)
	}
	return name, body, true, nil
}

// IsAgentCommand reports whether text begins with a `$<agent>` command token.
func IsAgentCommand(text string) bool {
	_, _, ok, err := ParseAgentCommand(text)
	return ok || err != nil
}

// ResolveAgent looks up name in snap.Agents; when absent it returns
// ErrUnknownAgent naming the configured agents.
func ResolveAgent(snap Snapshot, name string) (AgentSpec, error) {
	if spec, ok := snap.Agents[name]; ok {
		return spec, nil
	}
	avail := AgentNames(snap)
	if len(avail) == 0 {
		return AgentSpec{}, fmt.Errorf("%w %q (no agents are configured)", ErrUnknownAgent, name)
	}
	return AgentSpec{}, fmt.Errorf("%w %q; available agents: %s", ErrUnknownAgent, name, strings.Join(avail, ", "))
}

// AgentNames returns all configured agent names in sorted order.
func AgentNames(snap Snapshot) []string {
	out := make([]string, 0, len(snap.Agents))
	for name := range snap.Agents {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func isASCIIAlpha(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func isAgentNameChar(r rune) bool {
	return isASCIIAlpha(r) || (r >= '0' && r <= '9') || r == '-' || r == '_'
}
