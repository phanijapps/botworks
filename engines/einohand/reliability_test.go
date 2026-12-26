package einohand

import (
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"

	"zbot/engine/einohand/lib/registry"
	"zbot/zh/domain"
)

const validCard = `karta ui publish --json '{"blocks":[{"component":"Summary","title":"Result","text":"A > B; C & D"}]}'`
const invalidCard = `karta ui publish --json '{"blocks":[{"component":"Summary","title":"Result","text":"A > B; C & D","color":"blue"}]}'`

func TestManagedValidation(t *testing.T) {
	shell := &fakeTool{name: ShellInner}
	card := &stagedSurface{}
	hooks := &fakeHooks{}
	e := New(Deps{})
	rc := runScope{sessionID: "fixture", losses: &lossLog{}}
	invoke := func(line string) toolResult {
		return e.resolveBash(t.Context(), rc, []domain.Tool{shell, card}, hooks, toolArgs(line))
	}
	for _, line := range []string{`karta help > file`, `karta help && echo x`, `karta help ; echo x`, `karta help | cat`, invalidCard} {
		got := invoke(line)
		t.Logf("refused %q", got.output)
		if line == invalidCard {
			if !strings.Contains(got.output, "color") || !strings.Contains(got.output, "Summary") {
				t.Fatal(got)
			}
		} else if !strings.Contains(got.output, "one karta command") || !strings.Contains(got.output, strings.Fields(line)[2]) {
			t.Fatal(got)
		}
		if got.code != CodeInvalidInput || len(shell.calls()) != 0 || card.snapshot != nil {
			t.Fatal(got)
		}
	}
	for _, line := range []string{validCard + " > log", validCard + " -- extra", validCard + " extra", validCard + " && echo done", "karta\r\necho never", "karta ward write note --json {} -- extra", "karta ui publish --json ''", strings.Replace(validCard, "--json", "--json '' --json", 1)} {
		if got := invoke(line); got.code != CodeInvalidInput || card.snapshot != nil || len(shell.calls()) != 0 {
			t.Fatal(got)
		}
	}
	if got := e.resolveBash(t.Context(), rc, []domain.Tool{shell}, hooks, toolArgs(invalidCard)); got.code != CodeNotOffered || strings.Contains(got.output, "Summary") {
		t.Fatal(got)
	}
	quoted, err := Parse(`karta memory recall 'A > B; C && D'`)
	if err != nil || len(quoted.Args) != 1 || quoted.Args[0] != "A > B; C && D" {
		t.Fatal(quoted, err)
	}
	hooks.decisions = map[string]domain.HookDecision{surfaceToolName: {Action: domain.HookBlock}}
	denied := invoke(invalidCard)
	if denied.code != CodeDenied || strings.Contains(denied.output, "color") || card.snapshot != nil {
		t.Fatal(denied)
	}
	hooks.decisions = nil
	if got := invoke(`printf 'hello' | cat > file && echo done`); got.err != "" || len(shell.calls()) != 1 {
		t.Fatal(got)
	}
	if got := invoke(validCard); got.err != "" || card.snapshot == nil {
		t.Fatal(got)
	}
	if got := invoke(validCard); got.code != CodeNotOffered {
		t.Fatal(got)
	}
}

// This provider tries a malformed card, then needs either a concrete
// correction or one help lookup before it can stage the same finding.
func cardTurn(t *testing.T, malformed bool) domain.TurnReport {
	t.Helper()
	first := validCard
	if malformed {
		first = invalidCard
	}
	next := func(msgs []*schema.Message) *schema.Message {
		last := msgs[len(msgs)-1].Content
		switch {
		case strings.Contains(last, "Result card staged"):
			return &schema.Message{Role: schema.Assistant, Content: "A > B; C & D"}
		case strings.Contains(last, "color") && strings.Contains(last, "Summary"), strings.Contains(last, "karta ui publish --json") && strings.Contains(last, "Image"):
			return &schema.Message{Role: schema.Assistant, ToolCalls: toolStep("fixed", validCard).calls}
		case strings.Contains(last, "color"):
			return &schema.Message{Role: schema.Assistant, ToolCalls: toolStep("help", "karta help ui publish").calls}
		default:
			return &schema.Message{Role: schema.Assistant, Content: "cannot complete"}
		}
	}
	step := scriptStep{react: next}
	h := newHarness(t, toolStep("start", first), step, step, step)
	h.agent = &registry.AgentSpec{Name: "observer", Type: registry.AgentWard, Ward: "fixture", GenerativeUI: true}
	if err := h.st.CreateResearchSession("s-"+t.Name(), "Fixture", h.agent.Name, h.agent.Ward); err != nil {
		t.Fatal(err)
	}
	var report domain.TurnReport
	ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
	ch, err := h.run(ctx, "Show the result")
	if err != nil {
		t.Fatal(err)
	}
	drain(t, ch)
	events, err := h.st.Events("s-"+t.Name(), "", 100)
	if err != nil {
		t.Fatal(err)
	}
	published := 0
	for _, event := range events {
		if event.Kind == string(domain.EventSurfacePublished) {
			published++
		}
	}
	if published != 1 || report.Outcome != domain.Success {
		t.Fatal("publication", published, report)
	}
	rows, err := h.st.Replay("s-"+t.Name(), 0, 100)
	if err != nil || rows[len(rows)-1].Content != "A > B; C & D" || rows[len(rows)-1].Surface == "" {
		t.Fatal("missing published answer", err)
	}
	return report
}

func TestCardCorrection(t *testing.T) {
	for _, bad := range []bool{false, true} {
		t.Run(map[bool]string{true: "malformed", false: "valid"}[bad], func(t *testing.T) {
			report := cardTurn(t, bad)
			var failed int
			for _, span := range report.Spans {
				if span.Phase == domain.ToolCall && span.Outcome == domain.Failed {
					failed++
				}
			}
			if failed != int(report.Tools)-1 || report.Rounds != report.Tools+1 || report.Tools > 2 {
				t.Fatal("unexpected repair", report)
			}
			t.Logf("malformed=%t calls=%d tools=%d failed=%d estimated=%d", bad, report.Rounds, report.Tools, failed, report.Estimate)
		})
	}
}

func TestManagedCommandRepair(t *testing.T) {
	for _, operator := range []string{">", "&&"} {
		t.Run(operator, func(t *testing.T) {
			read := &fakeTool{name: "memory_recall", out: "Saved finding"}
			shell := &fakeTool{name: ShellInner}
			retry := scriptStep{react: func(msgs []*schema.Message) *schema.Message {
				last := msgs[len(msgs)-1].Content
				cmd := "karta help memory recall"
				if strings.Contains(last, "one karta command") || strings.Contains(last, "Example: karta memory recall") {
					cmd = "karta memory recall Harbor"
				}
				if strings.Contains(last, "Saved finding") {
					return &schema.Message{Role: schema.Assistant, Content: last}
				}
				return &schema.Message{Role: schema.Assistant, ToolCalls: toolStep(cmd, cmd).calls}
			}}
			h := newHarness(t, toolStep("first", "karta memory recall Harbor "+operator+" file"), retry, retry, retry)
			h.tools = []domain.Tool{read, shell}
			var report domain.TurnReport
			ctx := domain.WithTurnObserver(t.Context(), func(r domain.TurnReport) { report = r })
			ch, err := h.run(ctx, "Find the saved finding")
			if err != nil {
				t.Fatal(err)
			}
			drain(t, ch)
			if len(read.calls()) != 1 || len(shell.calls()) != 0 || report.Outcome != domain.Success {
				t.Fatalf("reads=%d shell=%d outcome=%v last=%q", len(read.calls()), len(shell.calls()), report.Outcome, h.model.requestsOf()[h.model.callCount()-1][len(h.model.requestsOf()[h.model.callCount()-1])-1].Content)
			}
			t.Logf("operator=%q rounds=%d tools=%d estimated=%d", operator, report.Rounds, report.Tools, report.Estimate)
		})
	}
}

func TestManagedHelpExamples(t *testing.T) {
	for _, verb := range []string{"skill read", "memory recall", "ui publish"} {
		tool := domain.Tool(&fakeTool{name: verbTable[verb].inner})
		if verb == "ui publish" {
			tool = &stagedSurface{}
		}
		help := helpForVerb([]domain.Tool{tool}, nil, verb)
		_, line, found := strings.Cut(help.output, "Example: ")
		example, _, _ := strings.Cut(line, "\n")
		cmd, err := Parse(example)
		if !found || err != nil || cmd.Verb != verb || strings.Contains(help.output, "QUERY --json") {
			t.Fatal(help.output, err)
		}
	}
}
