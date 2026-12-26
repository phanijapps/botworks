package einohand

// The help surface (26): `karta help`, `karta help VERB` and `karta VERB
// --help` answer from the run's live inventory — the description, the
// schema and an example derived from it — so discovery reaches a verb's
// arguments. Nothing here executes a capability.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"zbot/zh/domain"
)

const helpFooter = "Run `karta help VERB` for a verb's arguments."

// Bounds of a help text: a one-line summary, a verb's full description,
// and the rendered schema.
const (
	maxSummary         = 160
	maxHelpDescription = 400
	maxHelpSchema      = 6 << 10
)

// helpText lists the verbs this run may actually use, one line each with a
// one-line summary of the capability, from the live inventory (plan.md §4:
// discovery is the tool description plus this).
func helpText(inv []domain.Tool) string {
	lines := verbLines(inv, "")
	head := []string{"Karta capabilities are commands whose first word is karta. This run may use:"}
	if len(lines) == 0 {
		head = append(head, "  (no Karta verbs are offered to this run)")
	}
	return strings.Join(append(append(head, lines...), helpFooter), "\n")
}

// verbLines is `karta VERB … — summary` for every offered verb, sorted;
// with a family, only that family's.
func verbLines(inv []domain.Tool, family string) []string {
	byName := map[string]domain.Tool{}
	for _, t := range inv {
		byName[t.Def().Name] = t
	}
	var lines []string
	for verb, spec := range verbTable {
		if t, ok := byName[spec.inner]; ok && inFamily(verb, family) {
			lines = append(lines, strings.TrimRight("karta "+verb+" "+spec.usage, " ")+" — "+summary(t.Def().Description))
		}
	}
	for verb, inner := range jsonOnly {
		if t, ok := byName[inner]; ok && inFamily(verb, family) {
			lines = append(lines, "karta "+verb+" --json {…} — "+summary(t.Def().Description))
		}
	}
	sort.Strings(lines)
	return lines
}

func inFamily(verb, family string) bool {
	return family == "" || verb == family || strings.HasPrefix(verb, family+" ")
}

// summary is a description's first sentence, whitespace-collapsed, bounded.
func summary(desc string) string {
	s := strings.Join(strings.Fields(desc), " ")
	if i := strings.Index(s, ". "); i >= 0 {
		s = s[:i+1]
	}
	if len(s) > maxSummary {
		at := runeStart(s, maxSummary) // never split a rune
		if cut := strings.LastIndex(s[:at], " "); cut > 0 {
			return s[:cut] + "…"
		}
		return s[:at] + "…"
	}
	return s
}

// helpForVerb answers `karta help VERB` / `karta VERB --help` from the
// live inventory: the capability's description, its schema and an example
// derived from it; a family lists its verbs. Nothing runs.
func helpForVerb(inv []domain.Tool, verb string) toolResult {
	if verb == "" {
		return toolResult{inner: ToolName, output: helpText(inv), started: time.Now()}
	}
	// one normalised verb for the lookups and the text: `karta help ' memory'`
	// is `karta help memory`
	verb = strings.Join(strings.Fields(printable(verb, 60)), " ")
	shown := verb
	// a later verb says so before a family lists it: every `skill` verb
	// arrives with its change
	if change, ok := laterVerbs[firstWord(shown)]; ok {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` arrives in change %s", shown, change))
	}
	if verbFamilies[verb] {
		lines := verbLines(inv, verb)
		head := []string{"karta " + verb + " commands this run may use:"}
		if len(lines) == 0 {
			head = append(head, "  (no karta "+verb+" verbs are offered to this run)")
		}
		return toolResult{inner: ToolName, output: strings.Join(append(append(head, lines...), helpFooter), "\n"), started: time.Now()}
	}
	inner, usage, jsonVerb := "", "", false
	if spec, ok := verbTable[verb]; ok {
		inner, usage = spec.inner, spec.usage
	} else if name, ok := jsonOnly[verb]; ok {
		inner, jsonVerb = name, true
	} else {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` is not a Karta command; run `karta help`", shown))
	}
	for _, t := range inv {
		if t.Def().Name != inner {
			continue
		}
		return toolResult{inner: ToolName, output: verbHelp(verb, t, usage, jsonVerb), started: time.Now()}
	}
	return refusalResult(ToolName, CodeNotOffered, fmt.Sprintf("`karta %s` is not offered to this run; run `karta help`", shown))
}

// verbHelp is one verb's help: the line, the description, how its words
// become arguments, the schema, an example.
func verbHelp(verb string, t domain.Tool, usage string, jsonVerb bool) string {
	def := t.Def()
	line := "karta " + verb
	if usage != "" {
		line += " " + usage
	} else if jsonVerb {
		line += " --json {…}"
	}
	var args, example string
	switch {
	case usage != "":
		args = "Arguments — " + usage + " is one word or a quoted string, sent as {\"" + strings.ToLower(usage) + "\": " + usage + "}; `" + line + " --json {…}` passes an object through instead:"
		example = "Example: karta " + verb + ` "…"`
	case !jsonVerb:
		args = "Arguments — none; `" + line + " --json {…}` passes an object through:"
		example = "Example: " + line
	default:
		args = "Arguments — the JSON object after --json:"
		example = "Example: karta " + verb + " --json '" + exampleText(schemaOf(def)) + "'"
	}
	sc := schemaOf(def)
	delete(sc, "description") // said once, on the line above
	return strings.Join([]string{line, boundTo(strings.Join(strings.Fields(def.Description), " "), maxHelpDescription), args,
		boundTo(renderSchema(sc, 0), maxHelpSchema), example}, "\n")
}

// schemaOf is a definition's ParamsJSON as data (nil when it is not one
// JSON object).
func schemaOf(def domain.Def) map[string]any {
	var m map[string]any
	_ = json.Unmarshal([]byte(def.ParamsJSON), &m)
	return m
}

var schemaKeyOrder = []string{"type", "description", "items", "properties", "required", "additionalProperties"}

// renderSchema prints a JSON schema readably: a schema node with
// properties (or items with properties) one key per line, its properties
// one per line, everything else compact on one line. Keys are sorted
// except that the usual schema keys come first.
func renderSchema(v any, depth int) string {
	m, ok := v.(map[string]any)
	if !ok || !schemaNode(m) {
		return compactJSON(v)
	}
	pad, in := strings.Repeat("  ", depth), strings.Repeat("  ", depth+1)
	var lines []string
	for _, k := range schemaKeys(m) {
		val, present := m[k]
		if !present {
			continue
		}
		switch k {
		case "properties":
			// the block is one element, so the commas between keys land once
			props, _ := val.(map[string]any)
			var pl []string
			for _, name := range sortedKeys(props) {
				pl = append(pl, in+"  "+strconv.Quote(name)+": "+renderSchema(props[name], depth+2))
			}
			lines = append(lines, in+`"properties": {`+"\n"+strings.Join(pl, ",\n")+"\n"+in+"}")
		case "items":
			lines = append(lines, in+`"items": `+renderSchema(val, depth+1))
		default:
			lines = append(lines, in+strconv.Quote(k)+": "+compactJSON(val))
		}
	}
	return "{\n" + strings.Join(lines, ",\n") + "\n" + pad + "}"
}

func schemaNode(m map[string]any) bool {
	if _, ok := m["properties"]; ok {
		return true
	}
	if items, ok := m["items"].(map[string]any); ok {
		_, ok = items["properties"]
		return ok
	}
	return false
}

// schemaKeys is the map's keys, the usual schema keys first (in their
// order), the rest sorted.
func schemaKeys(m map[string]any) []string {
	var rest []string
	for k := range m {
		if !slices.Contains(schemaKeyOrder, k) {
			rest = append(rest, k)
		}
	}
	sort.Strings(rest)
	return append(slices.Clone(schemaKeyOrder), rest...)
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func compactJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// exampleText derives a minimal example from a schema: an object shows its
// required properties in order, an array one item, an enum its first value,
// a string "…".
func exampleText(schema map[string]any) string {
	if schema == nil {
		return "null"
	}
	if e, ok := schema["enum"].([]any); ok && len(e) > 0 {
		return compactJSON(e[0])
	}
	switch schema["type"] {
	case "object":
		props, _ := schema["properties"].(map[string]any)
		req, _ := schema["required"].([]any)
		parts := make([]string, 0, len(req))
		for _, r := range req {
			name, _ := r.(string)
			sub, _ := props[name].(map[string]any)
			parts = append(parts, strconv.Quote(name)+":"+exampleText(sub))
		}
		return "{" + strings.Join(parts, ",") + "}"
	case "array":
		if items, ok := schema["items"].(map[string]any); ok {
			return "[" + exampleText(items) + "]"
		}
		return "[]"
	case "string":
		return `"…"`
	case "number":
		return "0"
	case "integer":
		return "1"
	case "boolean":
		return "false"
	}
	return "null"
}
