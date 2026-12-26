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

	handdel "zbot/engine/einohand/delegation"
	handmcp "zbot/engine/einohand/mcp"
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
func helpText(inv []domain.Tool, del *delegator) string {
	lines := verbLines(inv, "", del)
	head := []string{"Karta capabilities are commands whose first word is karta. Use one direct command per call. Quote literal shell punctuation. This run may use:"}
	if len(lines) == 0 {
		head = append(head, "  (no Karta verbs are offered to this run)")
	}
	return strings.Join(append(append(head, lines...), helpFooter), "\n")
}

// verbLines is `karta VERB … — summary` for every offered verb, sorted;
// with a family, only that family's. The delegate verbs are listed when
// the run may delegate (40).
func verbLines(inv []domain.Tool, family string, del *delegator) []string {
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
	if del != nil && inFamily("delegate", family) {
		for _, dl := range delegateLines { // only the verbs this run's inventory offers (an agent's allowlist may exclude one)
			if _, ok := byName[dl.inner]; ok {
				lines = append(lines, dl.line)
			}
		}
	}
	// the MCP verbs are listed when any of a server's tools is offered
	if servers := handmcp.Servers(inv); len(servers) > 0 && inFamily("mcp", family) {
		lines = append(lines, "karta mcp list — list the MCP servers offered to this run")
		for _, s := range servers {
			lines = append(lines, "karta mcp call "+s+" TOOL --json {…} — call a tool of the "+s+" MCP server (`karta mcp tools "+s+"` lists them; `karta mcp describe "+s+" TOOL` shows arguments)")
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
// delegateLines are the delegation verbs as `karta help` lists them (40),
// with the inner name each needs in the inventory.
var delegateLines = []struct{ inner, line string }{
	{DelegationRunName, "karta delegate run --agent NAME -- TASK — start a specialist agent on a self-contained task (a child run in this session with its own context); returns its id"},
	{DelegationStatusName, "karta delegate status ID — a child's state: running (its step) or how it ended"},
	{DelegationWaitName, "karta delegate wait ID [--timeout SECONDS] — wait for a child this run started; returns its answer"},
	{DelegationCancelName, "karta delegate cancel ID — end a child this run started (idempotent)"},
	{DelegationReadName, "karta delegate read ID [--offset BYTES] — read a child's answer in pages (4 KiB each), of this run or of an earlier one in this session"},
}

// delegateHelp is one delegate verb's own help (`karta help delegate run`).
var delegateHelp = map[string]string{
	DelegationRunName:    "karta delegate run --agent NAME -- TASK\nStart a specialist agent on a self-contained task: a child run in this session with its own context (its agent's body and the task), which answers when done.\n— NAME: a described agent of the roster (`karta help delegate` lists them)\n— TASK: the brief the child sees, after `--` — self-contained: it reads nothing else of this run\nThe result names the child's id: `karta delegate wait ID` returns its answer, `status ID` its state, `cancel ID` ends it.",
	DelegationStatusName: "karta delegate status ID\nA child's state: running (its step and model calls so far) or how it ended, with its answer when it completed.",
	DelegationCancelName: "karta delegate cancel ID\nEnd a child this run started (idempotent): its completion is on the Timeline; a cancelled child has no answer.",
	DelegationReadName:   "karta delegate read ID [--offset BYTES]\nRead a child's answer in pages of 4 KiB — a child this run started, or one an earlier run of this session started (a long answer: `wait` returns its first bytes and says where to read on). The header names the bytes shown and the next page's offset; a page never splits a character.",
}

func init() { // the wait's bounds are variables (tests tune them): the help reads them
	delegateHelp[DelegationWaitName] = fmt.Sprintf("karta delegate wait ID [--timeout SECONDS]\nWait for a child this run started; returns its answer when it completed, or says it is still running (the child keeps running — wait again). Without --timeout: %d seconds; the most: %d.", handdel.WaitDefaultSecs, handdel.WaitMaxSecs)
}

func helpForVerb(inv []domain.Tool, del *delegator, verb string) toolResult {
	if verb == "" {
		return toolResult{inner: ToolName, output: helpText(inv, del), started: time.Now()}
	}
	// one normalised verb for the lookups and the text: `karta help ' memory'`
	// is `karta help memory`
	verb = strings.Join(strings.Fields(printable(verb, 60)), " ")
	shown := verb
	if verb == "mcp list" {
		return toolResult{inner: ToolName, output: "karta mcp list — list the MCP servers offered to this run", started: time.Now()}
	}
	if verb == "mcp tools" {
		return toolResult{inner: ToolName, output: "karta mcp tools SERVER — list a server's tools this run may use, with their descriptions (the servers: " + strings.Join(handmcp.Servers(inv), ", ") + ")", started: time.Now()}
	}
	if verb == "mcp describe" {
		return toolResult{inner: ToolName, output: "karta mcp describe SERVER TOOL — inspect a tool's parameter schema without executing it (the servers: " + strings.Join(handmcp.Servers(inv), ", ") + ")", started: time.Now()}
	}
	if handdel.KnownVerb(verb) { // a delegate verb's own help (40)
		if del == nil {
			return refusalResult(ToolName, CodeNotAvailable, "`karta "+shown+"` is not available in this run — a research run may delegate; run `karta help`")
		}
		inner := strings.ReplaceAll(verb, " ", "_")
		if !offered(inv, inner) {
			return refusalResult(ToolName, CodeNotOffered, "`karta "+shown+"` is not offered to this run; run `karta help`")
		}
		return toolResult{inner: ToolName, output: delegateHelp[inner], started: time.Now()}
	}
	if dynamicVerbs[verb] != nil {
		servers := handmcp.Servers(inv)
		lines := []string{"karta mcp call SERVER TOOL --json {…} — call a tool of an MCP server this run offers; `karta mcp tools SERVER` lists a server's tools with their descriptions"}
		for _, s := range servers {
			lines = append(lines, "  "+s+": "+strings.Join(handmcp.ToolNames(inv, s), ", "))
		}
		if len(servers) == 0 {
			lines = append(lines, "  (no MCP server's tools are offered to this run)")
		}
		return toolResult{inner: ToolName, output: strings.Join(lines, "\n"), started: time.Now()}
	}
	// a family this build does not offer says so — unless the verb is one
	// of its real verbs (ward and mcp are verbs now), or the family has
	// some (skill: list is 34's) and was asked for as a family
	_, inTable := verbTable[verb]
	_, dynamic := dynamicVerbs[verb]
	family := verb == firstWord(shown) && len(verbLines(inv, verb, del)) > 0
	if _, later := laterVerbs[firstWord(shown)]; later && !inTable && !dynamic && !family {
		return refusalResult(ToolName, CodeNotAvailable, fmt.Sprintf("`karta %s` is not available in this build; run `karta help`", shown))
	}
	if verbFamilies[verb] {
		lines := verbLines(inv, verb, del)
		head := []string{"karta " + verb + " commands this run may use:"}
		if len(lines) == 0 {
			head = append(head, "  (no karta "+verb+" verbs are offered to this run)")
		}
		if verb == "delegate" && del != nil && offered(inv, DelegationRunName) {
			names := del.agentNames()
			head = append(head, "Agents this run may delegate to:")
			for _, name := range names {
				head = append(head, "  "+name+" — "+summary(del.snapshot().Agents[name].Description))
			}
			if len(names) == 0 {
				head = append(head, "  (none — no described agent is configured)")
			}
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
		output := verbHelp(verb, t, usage, jsonVerb)
		if inner == managedJobName {
			output, _, _ = strings.Cut(output, "\nExample:")
			output += "\nExample: " + jobExample
		}
		if inner == surfaceToolName {
			output, _, _ = strings.Cut(output, "\nExample:")
			output += "\nExample: " + surfaceExample + "\nImage comparisons: use one publication command, with up to four Image blocks. Use verified PNG or JPEG attachments, up to 4096 pixels per side and 8 MiB each, 16 MiB total. Replace the example filenames.\n" + surfaceImageExample
		}
		return toolResult{inner: ToolName, output: output, started: time.Now()}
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
		words := strings.Fields(usage)
		args = "Arguments — each word may be quoted. Alternatively use `karta " + verb + " --json {…}`:"
		if len(words) == 1 {
			args = "Arguments — " + usage + " is one word or a quoted string, sent as {\"" + strings.ToLower(usage) + "\": " + usage + "}. Alternatively use `karta " + verb + " --json {…}`:"
		}
		if verbTable[verb].mergeField != "" {
			args = "Arguments — supply the JSON object after --json. " + usage + " may precede --json to set the " + verbTable[verb].mergeField + " field:"
		}
		example = "Example: karta " + verb + strings.Repeat(` "…"`, len(words))
		if verbTable[verb].mergeField != "" {
			example += " --json '" + exampleText(schemaOf(def)) + "'"
		}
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
