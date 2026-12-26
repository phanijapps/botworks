package wardtools

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"zbot/zh/domain"
)

func TestTurnShellPhases(t *testing.T) {
	host, _ := newTestHost(t)
	dir := t.TempDir()
	host.SetRunDir(func(string) string { return dir })
	var r domain.TurnReport
	ctx, owner := domain.BeginTurn(domain.WithTurnObserver(t.Context(), func(report domain.TurnReport) { r = report }), domain.AgentSession)
	ctx = domain.WithRunScope(ctx, domain.RunScope{SessionID: "fixture"})
	result := (ShellTool{Host: host}).Exec(domain.NextTool(domain.NextRound(ctx, false)), `{"command":"echo fixture"}`)
	owner.Finish(domain.Classify(result.Err))
	if result.Err != nil || result.Failed {
		t.Fatal(result)
	}
	for _, p := range []domain.Phase{domain.ToolPreparation, domain.ProcessStart, domain.ProcessWait, domain.OutputHandling} {
		if r.Phases[p].Calls != 1 {
			t.Fatal(r)
		}
	}
}

// BenchmarkShellLaunch compares invocation modes only. The product keeps
// the login profile because it can establish the user's intended PATH.
func BenchmarkShellLaunch(b *testing.B) {
	if runtime.GOOS != "linux" {
		b.Skip("Linux Bash fixture")
	}
	dir := b.TempDir()
	for _, mode := range []string{"-lc", "-c"} {
		b.Run(mode, func(b *testing.B) {
			var samples []int64
			b.ResetTimer()
			for i := -1; i < b.N; i++ {
				if i < 0 {
					b.StopTimer()
				}
				cmd := exec.CommandContext(b.Context(), "bash", mode, "true")
				cmd.Dir = dir
				cmd.Env = []string{"HOME=" + dir, "PATH=/usr/bin:/bin"}
				start := time.Now()
				if err := cmd.Run(); err != nil {
					b.Fatal(err)
				}
				if i < 0 {
					b.StartTimer()
					continue
				}
				samples = append(samples, time.Since(start).Microseconds())
			}
			b.StopTimer()
			slices.Sort(samples)
			b.ReportMetric(float64(samples[(len(samples)-1)/2]), "wall_p50_us")
			b.ReportMetric(float64(samples[(len(samples)*95-1)/100]), "wall_p95_us")
		})
	}
}

func BenchmarkShellOutput(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"small", "ok\n"}, {"lines", strings.Repeat("abcdefgh\n", 6000)}, {"one-line", strings.Repeat("x", 100000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			want, notice := summarizeShellOutput(tc.text)
			b.ResetTimer()
			for range b.N {
				got, n := summarizeShellOutput(tc.text)
				if got != want || n != notice {
					b.Fatal("inconsistent presentation")
				}
			}
		})
	}
}

// BenchmarkTurnShell isolates real process costs from the scripted daemon fixture.
func BenchmarkTurnShell(b *testing.B) {
	if runtime.GOOS != "linux" {
		b.Skip("Linux Bash fixture")
	}
	home := b.TempDir()
	b.Setenv("HOME", home)
	if err := os.WriteFile(filepath.Join(home, "input"), []byte("fixture"), 0o600); err != nil {
		b.Fatal(err)
	}
	host := NewHost(nil)
	host.SetRunDir(func(string) string { return home })
	shell := ShellTool{Host: host}
	for _, tc := range []struct{ name, command string }{
		{"noop", "true"}, {"short", "printf ok"}, {"read", "cat input"}, {"large", "printf '%08d\\n' {1..6000}"}, {"slow", "sleep 0.02"}, {"bridge", "true"},
	} {
		name, command := tc.name, tc.command
		b.Run(name, func(b *testing.B) {
			var r domain.TurnReport
			ctx := domain.WithRunScope(b.Context(), domain.RunScope{SessionID: "fixture"})
			if name == "bridge" {
				ctx = domain.WithRunBridge(ctx, domain.RunBridge{Socket: filepath.Join(home, "bridge.sock"), StepID: "test"})
			}
			ctx = domain.WithTurnObserver(ctx, func(report domain.TurnReport) { r = report })
			samples := make([]domain.TurnReport, 0, b.N)
			b.ResetTimer()
			for i := -1; i < b.N; i++ {
				if i < 0 {
					b.StopTimer()
				}
				turn, owner := domain.BeginTurn(ctx, domain.AgentSession)
				result := shell.Exec(domain.NextTool(domain.NextRound(turn, false)), fmt.Sprintf(`{"command":%q}`, command))
				owner.Finish(domain.Classify(result.Err))
				if result.Err != nil || result.Failed {
					b.Fatal(result)
				}
				if i < 0 {
					b.StartTimer()
					continue
				}
				samples = append(samples, r)
			}
			b.StopTimer()
			for _, phase := range []struct {
				name string
				kind domain.Phase
			}{
				{"setup", domain.ToolPreparation}, {"start", domain.ProcessStart}, {"wait", domain.ProcessWait}, {"output", domain.OutputHandling}, {"wall", domain.ToolCall},
				{"parse", domain.ShellArguments}, {"route", domain.ToolRouting}, {"workspace", domain.ShellWorkspace}, {"environment", domain.ShellEnvironment}, {"shim", domain.ShellShim}, {"summary", domain.ShellSummary}, {"save", domain.ShellPersistence},
			} {
				if phase.name != "wall" && samples[0].Phases[phase.kind].Calls == 0 {
					continue
				}
				var values []int64
				for _, report := range samples {
					elapsed := report.Phases[phase.kind].Duration
					if phase.name == "wall" {
						elapsed = report.Elapsed
					}
					values = append(values, elapsed.Microseconds())
				}
				slices.Sort(values)
				b.ReportMetric(float64(values[(len(values)-1)/2]), phase.name+"_p50_us")
				b.ReportMetric(float64(values[(len(values)*95-1)/100]), phase.name+"_p95_us")
			}
		})
	}
}
