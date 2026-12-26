package einohand

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"zbot/zh/domain"
)

// realRememberSchema and realRecallSchema are alaya's memory_remember and
// memory_recall input schemas, byte for byte as the engine sees them
// through Def().ParamsJSON (json.Marshal of Tools() — keys sorted) — the
// schemas used by the discovery tests.
const realRememberSchema = `{"additionalProperties":false,"description":"Remember a bounded batch of observations about the user or their world; merges exact duplicates, never resurrects corrections.","properties":{"observations":{"description":"batch, all-or-nothing","items":{"additionalProperties":false,"properties":{"confidence":{"description":"suggested confidence, clamped to [0,1]","maximum":1,"minimum":0,"type":"number"},"content":{"description":"the distilled statement","type":"string"},"entities":{"description":"entity references to link","items":{"description":"entity name or id","type":"string"},"type":"array"},"kind":{"enum":["fact","preference","correction","observation","procedure"],"type":"string"},"subject":{"description":"who/what this is about (default: user)","type":"string"},"tags":{"description":"optional tags","items":{"description":"tag","type":"string"},"type":"array"}},"required":["kind","content"],"type":"object"},"type":"array"}},"required":["observations"],"type":"object"}`

const realRecallSchema = `{"additionalProperties":false,"description":"Ranked hybrid retrieval over memory records with lane attribution (keyword/vector/graph).","properties":{"entity_ids":{"description":"entity filter","items":{"description":"id","type":"string"},"type":"array"},"include_superseded":{"type":"boolean"},"kinds":{"description":"kind filter","items":{"enum":["fact","preference","correction","observation","procedure"],"type":"string"},"type":"array"},"limit":{"description":"page size (default 10, max 100)","maximum":100,"minimum":1,"type":"integer"},"query":{"description":"textual query","type":"string"},"since":{"description":"RFC3339 lower bound","type":"string"},"subject":{"description":"subject filter","type":"string"},"tags":{"description":"tag filter","items":{"type":"string","description":"tag"},"type":"array"},"until":{"description":"RFC3339 upper bound","type":"string"}},"required":["query"],"type":"object"}`

// schemaTool is a fakeTool with a real definition.
type schemaTool struct {
	fakeTool
	description string
	schema      string
}

func (t *schemaTool) Def() domain.Def {
	return domain.Def{Name: t.name, Description: t.description, ParamsJSON: t.schema}
}

// alayaLikeRemember validates the way alaya's tool does: the kernel's
// strict decode, then a missing batch is the typed guidance that names the
// key and the array under it.
type alayaLikeRemember struct{ schemaTool }

func (t *alayaLikeRemember) Exec(ctx context.Context, argsJSON string) domain.Result {
	t.fakeTool.Exec(ctx, argsJSON) // every reach is recorded, failed or not
	var in struct {
		Observations json.RawMessage `json:"observations"`
	}
	if err := domain.DecodeAlayaWrite([]byte(argsJSON), &in); err != nil {
		return domain.Result{Err: err}
	}
	if len(in.Observations) == 0 {
		return domain.Result{Err: errors.New("invalid_input: observations: pass {\"observations\":[{\"kind\":\"fact\",\"content\":\"…\"}]} — an array of {kind, content} objects under observations")}
	}
	return domain.Result{Output: `{"results":[{"disposition":"created"}]}`}
}

func rememberTools() (remember *alayaLikeRemember, recall *schemaTool) {
	remember = &alayaLikeRemember{schemaTool{description: "Remember a bounded batch of observations about the user or their world; merges exact duplicates, never resurrects corrections.", schema: realRememberSchema}}
	remember.name = "memory_remember"
	recall = &schemaTool{description: "Ranked hybrid retrieval over memory records with lane attribution (keyword/vector/graph).", schema: realRecallSchema}
	recall.name = "memory_recall"
	return remember, recall
}

// run sends one mediated command the way the driver does, minus the record.
func run(t *testing.T, inv []domain.Tool, command string) toolResult {
	t.Helper()
	// the real path: resolveBash — a plain command is the `shell` capability's
	// call (this run offers none: not_offered naming shell)
	args, _ := json.Marshal(map[string]any{"command": command, "description": "replay"})
	rc := runScope{sessionID: "s", events: make(chan domain.TimelineEvent, 1), rundir: t.TempDir()}
	return (&Engine{}).resolveBash(context.Background(), rc, inv, nil, string(args))
}

// TestHelpCarriesTheArguments (26): discovery reaches a verb's arguments.
func TestHelpCarriesTheArguments(t *testing.T) {
	remember, recall := rememberTools()
	inv := inventory([]domain.Tool{remember, recall, &fakeTool{name: "clock.now"}}, nil, false)
	const footer = "Run `karta help VERB` for a verb's arguments."

	t.Run("help lists a summary per verb and the footer", func(t *testing.T) {
		res := run(t, inv, "karta help")
		if res.code != "" || !strings.HasPrefix(res.output, "Karta capabilities") {
			t.Fatalf("help = %+v", res)
		}
		for _, want := range []string{"karta memory recall QUERY — Ranked hybrid retrieval over memory records with lane attribution (keyword/vector/graph).",
			"karta memory remember --json {…} — Remember a bounded batch of observations about the user or their world; merges exact duplicates, never resurrects corrections.", footer} {
			if !strings.Contains(res.output, want) {
				t.Fatalf("help lacks %q:\n%s", want, res.output)
			}
		}
		for _, no := range []string{"knowledge", "clock"} {
			if strings.Contains(res.output, no) {
				t.Fatalf("help names %q:\n%s", no, res.output)
			}
		}
		if len(remember.calls()) != 0 {
			t.Fatal("help ran a capability")
		}
	})

	t.Run("a verb's help is its schema", func(t *testing.T) {
		hooks := &fakeHooks{}
		for _, command := range []string{"karta help memory remember", "karta memory remember --help"} {
			c, err := Parse(command)
			if err != nil {
				t.Fatalf("%s: %v", command, err)
			}
			res := (&Engine{}).dispatch(context.Background(), runScope{sessionID: "s"}, inv, hooks, c, time.Now())
			if res.code != "" {
				t.Fatalf("%s: %+v", command, res)
			}
			// the schema block parses: no double comma, no trailing comma
			lines := strings.Split(res.output, "\n")
			a, b := -1, -1
			for i, l := range lines {
				if a < 0 && l == "{" {
					a = i
				}
				if strings.HasPrefix(l, "Example:") {
					b = i
				}
			}
			var schema map[string]any
			if a < 0 || b < 0 || json.Unmarshal([]byte(strings.Join(lines[a:b], "\n")), &schema) != nil || schema["properties"] == nil {
				t.Fatalf("%s: the schema block is not one JSON object:\n%s", command, res.output)
			}
			// the description is said once, above the schema — not repeated inside it
			if _, repeated := schema["description"]; repeated || strings.Count(res.output, "Remember a bounded batch") != 1 {
				t.Fatalf("%s: the description is repeated:\n%s", command, res.output)
			}
			for _, want := range []string{"karta memory remember --json {…}", "Remember a bounded batch of observations",
				`"observations": {`, `"kind": {"enum":["fact","preference","correction","observation","procedure"],"type":"string"}`, `"content": {"description":"the distilled statement","type":"string"}`,
				`"required": ["kind","content"]`,
				`Example: karta memory remember --json '{"observations":[{"kind":"fact","content":"…"}]}'`} {
				if !strings.Contains(res.output, want) {
					t.Fatalf("%s: help lacks %q:\n%s", command, want, res.output)
				}
			}
		}
		if len(remember.calls()) != 0 {
			t.Fatal("a verb's help ran the capability")
		}
		if len(hooks.events()) != 0 {
			t.Fatalf("a hook saw a help round: %+v", hooks.events())
		}
	})

	t.Run("help about help is help", func(t *testing.T) {
		for _, command := range []string{"karta help --help", "karta --help"} {
			if res := run(t, inv, command); res.code != "" || !strings.HasPrefix(res.output, "Karta capabilities") {
				t.Fatalf("%s = %+v", command, res)
			}
		}
	})

	t.Run("a positional verb's help states its word", func(t *testing.T) {
		res := run(t, inv, "karta help memory recall")
		if res.code != "" || !strings.Contains(res.output, "QUERY") || !strings.Contains(res.output, `{"query": QUERY}`) ||
			!strings.Contains(res.output, "\nExample: karta memory recall \"…\"") || !strings.Contains(res.output, `"query": {"description":"textual query","type":"string"}`) {
			t.Fatalf("recall help = %+v", res)
		}
	})

	t.Run("a family lists its verbs", func(t *testing.T) {
		if res := run(t, inv, "karta help ' memory'"); res.code != "" || !strings.Contains(res.output, "karta memory commands this run may use:") {
			t.Fatalf("a padded family name = %+v", res)
		}
		for _, command := range []string{"karta help memory", "karta memory --help"} {
			res := run(t, inv, command)
			if res.code != "" || !strings.Contains(res.output, "karta memory recall QUERY —") || !strings.Contains(res.output, "karta memory remember --json {…} —") || !strings.Contains(res.output, footer) {
				t.Fatalf("%s = %+v", command, res)
			}
		}
	})

	t.Run("later, unoffered and unknown verbs answer typed", func(t *testing.T) {
		if res := run(t, inv, "karta help skill"); res.code != CodeNotAvailable || !strings.Contains(res.output, "not available in this build") {
			t.Fatalf("later verb = %+v", res)
		}
		if res := run(t, inv, "karta help memory revise"); res.code != CodeNotOffered || !strings.Contains(res.output, "memory revise") || !strings.Contains(res.output, "karta help") {
			t.Fatalf("unoffered verb = %+v", res)
		}
		if res := run(t, inv, "karta help nosuch"); res.code != CodeNotAvailable || !strings.Contains(res.output, "not a Karta command") {
			t.Fatalf("unknown verb = %+v", res)
		}
		if res := run(t, inv, "karta memory"); res.code != CodeNotAvailable || !strings.Contains(res.output, "`karta help memory`") {
			t.Fatalf("a family alone = %+v", res)
		}
		for _, command := range []string{"karta help ' '", "karta ' ' --help", "karta ' ' x", "karta memory history foo"} {
			if res := run(t, inv, command); res.code != CodeInvalidInput {
				t.Fatalf("%s = %+v, want a typed invalid_input", command, res)
			}
		}
	})

	t.Run("help with anything else is refused", func(t *testing.T) {
		for _, command := range []string{"karta memory remember --help --json {}", "karta memory recall x --help", "karta help memory remember --json {}", "karta help -- x"} {
			if res := run(t, inv, command); res.code != CodeInvalidInput || len(remember.calls()) != 0 {
				t.Fatalf("%s = %+v", command, res)
			}
		}
	})

	t.Run("a refusal says where the arguments are", func(t *testing.T) {
		for _, c := range [][2]string{{"karta memory remember", "karta help memory remember"}, {"karta memory history foo", "karta help memory history"}, {"karta memory recall", "karta help memory recall"}} {
			if res := run(t, inv, c[0]); res.code != CodeInvalidInput || !strings.Contains(res.output, "`"+c[1]+"`") {
				t.Fatalf("%s = %+v, want a refusal naming %s", c[0], res, c[1])
			}
		}
		res := run(t, inv, "karta memory remember --json [1]")
		if res.code != CodeInvalidInput || !strings.Contains(res.output, "not a JSON object") || !strings.Contains(res.output, "`karta help memory remember`") {
			t.Fatalf("an array = %+v", res)
		}
	})

	t.Run("a summary is cut on a rune boundary", func(t *testing.T) {
		got := summary(strings.Repeat("日", 200) + " tail") // 3-byte runes: byte 160 is a continuation byte
		if !utf8.ValidString(got) || !strings.HasSuffix(got, "…") || len(got) > maxSummary+len("…") {
			t.Fatalf("summary = %q (%d bytes)", got, len(got))
		}
		// the bounds the refusals echo through never split a rune either;
		// the offsets are misaligned on purpose (an x on each side), and the
		// count says what was removed
		for b, want := range map[string]string{
			boundTo("x"+strings.Repeat("日", 50), 10):            "…[141 bytes truncated]",
			boundOutput("x" + strings.Repeat("日", 20000) + "x"): "[10854 bytes truncated]",
			boundOutput("x" + strings.Repeat("日", 16385)):       "[6 bytes truncated]",
		} {
			if !utf8.ValidString(b) || !strings.Contains(b, want) {
				t.Fatalf("a bound split a rune or miscounted (want %s): %q", want, b)
			}
		}
		if got := summary("One sentence. Two sentence."); got != "One sentence." {
			t.Fatalf("summary = %q", got)
		}
	})

	t.Run("the bash description says it", func(t *testing.T) {
		if !strings.Contains(toolDescription, "karta help VERB") || !strings.Contains(toolDescription, "--help") {
			t.Fatalf("description = %q", toolDescription)
		}
	})
}

// TestDiscoveryReplayOfTheQuizSession (26): ten example commands in order. "Then" is what the session's
// rows hold; "now" is what the same command reads on this engine.
func TestDiscoveryReplayOfTheQuizSession(t *testing.T) {
	remember, recall := rememberTools()
	inv := inventory([]domain.Tool{remember, recall}, nil, false)
	type step struct {
		command string
		code    string
		has     []string
	}
	steps := []step{
		// then: the eight verbs, no arguments
		{"karta help", "", []string{"karta memory remember --json {…} —", "Run `karta help VERB`"}},
		// then and now: a plain command needs a ward
		{`ls -la "/home/user/Downloads/Project Overview.pptx"`, CodeNotOffered, []string{"shell"}}, // now: this run offers no shell
		// then and now
		{"karta ward use homework", CodeNotOffered, []string{"ward_use", "karta help"}}, // the verb exists now (20); this run offers no ward tools
		// then and now
		{"karta delegate scout -- echo delegate-test", CodeNotAvailable, []string{"not a delegate verb", "karta help delegate"}}, // the family exists since 40; `scout` is not one of its verbs
		// then and now: recall works
		{`karta memory recall "sample study guide"`, "", []string{"ok:memory_recall"}},
		// then and now
		{`python3 -c "print('shell test')"`, CodeNotOffered, []string{"shell"}},
		// then: "unknown field \"kind\"" — now the error names the payload's fields
		{`karta memory remember --json '{"kind":"observation","subject":"user","content":"Build a sample quiz from two guides"}'`,
			"", []string{"[tool_failed] alaya invalid_input", `unknown field "kind"`, "this payload takes: observations"}},
		// then: "[invalid_input] memory remember takes --json {…}" — now the schema
		{"karta memory remember --help", "", []string{`"observations": {`, `Example: karta memory remember --json '{"observations":[{"kind":"fact","content":"…"}]}'`}},
		// then: "[invalid_input] --json payload is not a JSON object" — now it says where the arguments are
		{`karta memory remember --json '[{"kind":"observation","content":"Build a sample quiz from two guides"}]'`,
			CodeInvalidInput, []string{"not a JSON object", "`karta help memory remember`"}},
		// then and now: the documented shape is accepted — now on its first use
		{`karta memory remember --json '{"observations":[{"kind":"observation","content":"Build a sample quiz from two guides"}]}'`,
			"", []string{`"disposition":"created"`}},
	}
	for i, s := range steps {
		res := run(t, inv, s.command)
		if res.code != s.code {
			t.Fatalf("step %d %q: code %q, want %q (%s)", i+1, s.command, res.code, s.code, res.output)
		}
		for _, want := range s.has {
			if !strings.Contains(res.output, want) {
				t.Fatalf("step %d %q: output lacks %q:\n%s", i+1, s.command, want, res.output)
			}
		}
	}
	// the session's seven blind probes have no reason to happen: the first
	// error names the key, and help shows the shape
	calls := remember.calls()
	if len(calls) != 2 || !strings.Contains(calls[1], `"observations":[`) || strings.Contains(calls[1], `"kind":"observation","subject"`) {
		t.Fatalf("the tool ran %d time(s): %v", len(calls), calls)
	}
}
