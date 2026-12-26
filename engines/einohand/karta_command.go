package einohand

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// The mediated word. A command is Karta's own only when its FIRST token —
// after leading whitespace, unquoted and unescaped — is this literal word;
// everything else is a shell command and never reaches this parser's verbs
// (plan.md §4: `ls | karta …`, `sudo karta`, `$(karta …)`, `env karta`,
// `nohup karta`, `exec karta`, backticks and a quoted `karta` are shell
// territory, stated in the tool description).
const mediatedWord = "karta"

// Bounds (plan.md §4): the whole command, one mediated argument, and the
// mediated result.
const (
	maxCommandBytes = 16 << 10
	maxArgBytes     = 4 << 10
	maxArgs         = 64
)

// Command is one parsed Karta command: a verb ("memory recall"), its words,
// one optional JSON object after `--json`, one optional literal task after
// `--`, and Help when the line asks for the verb's (or a family's)
// arguments: `karta memory --help`, `karta memory remember --help`.
type Command struct {
	Verb string
	Args []string
	JSON string
	Task string
	// HasTask: the line carried a `--` (even with nothing after it), so a
	// verb that takes no task can refuse the separator itself (40b).
	HasTask bool
	Help    bool
}

// helpFlag asks for a verb's arguments. Recognised alone, right after the
// first word — before a family's second word is glued and before the verb's
// arguments are validated — so asking for help is never a parse error.
const helpFlag = "--help"

// Mediated reports whether a bash command line starts with the mediated
// word — the literal token at position 0 only.
func Mediated(line string) bool {
	s := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(s, mediatedWord) {
		return false
	}
	rest := s[len(mediatedWord):]
	if rest == "" {
		return true
	}
	switch rest[0] {
	case ' ', '\t', '\r', '\n', ';', '|', '&', '(', ')', '`', '<', '>':
		return true
	}
	return false
}

// verbFamilies: verbs whose second word names the verb (plan.md §4).
var verbFamilies = map[string]bool{"artifact": true, "connector": true, "attachment": true, "ui": true, "job": true, "memory": true, "knowledge": true, "skill": true, "mcp": true, "ward": true, "session": true, "plan": true, "context": true, "delegate": true, "agent": true}

// control characters that end a shell command outside quotes; inside a
// mediated command they are a syntax error (a command, never a pipeline).
const shellControl = ";&|()`<>\r\n"

// Parse tokenizes a mediated command line. It is pure: no I/O, no
// expansion, one typed error shape.
func Parse(line string) (Command, error) {
	var c Command
	if len(line) > maxCommandBytes || !utf8.ValidString(line) {
		return c, fmt.Errorf("%w: command too long or not UTF-8", ErrInvalidInput)
	}
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, mediatedWord)
	tokens, err := tokenize(s)
	if err != nil {
		return c, err
	}
	if len(tokens) == 0 {
		return c, fmt.Errorf("%w: no verb after %s", ErrInvalidInput, mediatedWord)
	}
	c.Verb = tokens[0]
	rest := tokens[1:]
	if c.Verb == helpFlag {
		c.Verb = "help" // `karta --help` is `karta help`
	}
	// A family verb is two words (memory recall, ward use); the second word
	// is part of the verb, never an argument.
	if _, family := verbFamilies[c.Verb]; family && len(rest) > 0 && rest[0] != "--" && rest[0] != "--json" && rest[0] != helpFlag {
		c.Verb += " " + rest[0]
		rest = rest[1:]
	}
	if len(rest) == 1 && rest[0] == helpFlag {
		c.Help = c.Verb != "help" // `karta help --help` is `karta help`
		rest = nil
	}
	for i := 0; i < len(rest); i++ {
		t := rest[i]
		switch t {
		case "--json":
			if c.JSON != "" || i+1 >= len(rest) || rest[i+1] == "" {
				return Command{}, fmt.Errorf("%w: --json needs exactly one JSON object", ErrInvalidInput)
			}
			c.JSON = rest[i+1]
			i++
		case helpFlag:
			return Command{}, fmt.Errorf("%w: --help takes no other arguments", ErrInvalidInput)
		case "--":
			c.Task = strings.TrimSpace(strings.Join(rest[i+1:], " "))
			c.HasTask = true
			rest = rest[:i]
		default:
			if len(c.Args) >= maxArgs {
				return Command{}, fmt.Errorf("%w: more than %d arguments", ErrInvalidInput, maxArgs)
			}
			c.Args = append(c.Args, t)
		}
	}
	if c.Verb == "" || strings.TrimSpace(c.Verb) == "" || strings.HasPrefix(c.Verb, "-") || strings.ContainsAny(c.Verb, shellControl) {
		return Command{}, fmt.Errorf("%w: bad verb %q", ErrInvalidInput, strings.TrimSpace(c.Verb))
	}
	if c.JSON != "" {
		var obj map[string]any
		if err := json.Unmarshal([]byte(c.JSON), &obj); err != nil || obj == nil {
			return Command{}, fmt.Errorf("%w: --json payload is not a JSON object — it must be one object; run `karta help %s` for what it takes", ErrInvalidInput, printable(c.Verb, 60))
		}
	}
	if err := validateVerb(c); err != nil {
		return Command{}, err
	}
	return c, nil
}

// validateVerb checks a known verb's shape at parse time, so a malformed
// command is refused before anything resolves (plan.md §4).
func validateVerb(c Command) error {
	if c.Help {
		return nil // a help request carries nothing to validate
	}
	if c.HasTask && !strings.HasPrefix(c.Verb, "delegate ") {
		return fmt.Errorf("%w: unexpected -- task. Use one direct command and check karta help for its arguments", ErrInvalidInput)
	}
	if spec, ok := verbTable[c.Verb]; ok {
		if c.JSON != "" {
			return nil // --json passes through for every table verb
		}
		_, err := spec.mapArg(c.Args)
		if err != nil {
			return fmt.Errorf("%w — run `karta help %s` for what it takes", err, c.Verb)
		}
		return nil
	}
	if _, ok := jsonOnly[c.Verb]; ok && len(c.Args) != 0 {
		return fmt.Errorf("%w: karta %s takes only --json followed by one object. Run karta help %s", ErrInvalidInput, c.Verb, c.Verb)
	}
	if _, ok := jsonOnly[c.Verb]; ok && c.JSON == "" {
		return fmt.Errorf("%w: `karta %s` takes --json {…} — run `karta help %s` for what it takes", ErrInvalidInput, c.Verb, c.Verb)
	}
	return nil
}

// tokenize splits on whitespace outside quotes: single quotes keep
// everything literal, double quotes allow \" and \\; an unquoted shell
// control character is refused.
func tokenize(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	inWord := false
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		switch {
		case quote != 0:
			if ch == '\\' && quote == '"' && i+1 < len(s) {
				i++
				cur.WriteByte(s[i])
				continue
			}
			if ch == quote {
				quote = 0
				continue
			}
			cur.WriteByte(ch)
		case ch == '\'' || ch == '"':
			quote = ch
			inWord = true
		case ch == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			inWord = true
		case ch == '{' && !inWord:
			// a JSON object is one token, captured verbatim (its quotes and
			// braces are data, never shell syntax)
			j, ok := jsonEnd(s, i)
			if !ok {
				return nil, fmt.Errorf("%w: unterminated JSON object", ErrInvalidInput)
			}
			if j-i > maxArgBytes {
				return nil, fmt.Errorf("%w: a JSON argument is longer than %d bytes", ErrInvalidInput, maxArgBytes)
			}
			out = append(out, s[i:j])
			i = j - 1
			continue
		case strings.IndexByte(shellControl, ch) >= 0:
			operator := s[i : i+1]
			for _, pair := range []string{"&&", "||", ">>", "<<", ">&", "<&", "&>", "|&"} {
				if strings.HasPrefix(s[i:], pair) {
					operator = pair
					break
				}
			}
			return nil, fmt.Errorf("%w: unquoted %q is shell syntax. Send one karta command per call. Quote literal punctuation and use a separate call for the next operation", ErrInvalidInput, operator)
		case ch == ' ' || ch == '\t':
			if inWord {
				out = append(out, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteByte(ch)
			inWord = true
		}
		if cur.Len() > maxArgBytes {
			return nil, fmt.Errorf("%w: an argument is longer than %d bytes", ErrInvalidInput, maxArgBytes)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("%w: unterminated quote", ErrInvalidInput)
	}
	if inWord {
		out = append(out, cur.String())
	}
	return out, nil
}

// jsonEnd returns the index just past the JSON object that starts at i,
// following braces outside strings.
func jsonEnd(s string, i int) (int, bool) {
	depth, inStr, esc := 0, false, false
	for j := i; j < len(s); j++ {
		ch := s[j]
		switch {
		case esc:
			esc = false
		case inStr && ch == '\\':
			esc = true
		case ch == '"':
			inStr = !inStr
		case inStr:
		case ch == '{':
			depth++
		case ch == '}':
			depth--
			if depth == 0 {
				return j + 1, true
			}
		}
	}
	return 0, false
}
