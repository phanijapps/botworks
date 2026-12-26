package wardtools

import (
	"context"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"

	"zbot/engine/einohand/lib/shellroute"
	"zbot/zh/domain"
)

func BenchmarkShellNotice(b *testing.B) {
	ctx := domain.WithShellProgress(b.Context(), func(context.Context, time.Duration) { b.Fatal("unexpected short wait notice") })
	b.ResetTimer()
	for range b.N {
		stop := shellWaitNotice(ctx)
		stop()
	}
}

func TestShellWaitNotice(t *testing.T) {
	for _, tc := range []struct {
		wait   time.Duration
		cancel bool
		count  int
	}{
		{time.Second, false, 0}, {time.Minute, false, 1}, {time.Minute, true, 0},
	} {
		synctest.Test(t, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var elapsed []time.Duration
			stop := shellWaitNotice(domain.WithShellProgress(ctx, func(_ context.Context, d time.Duration) { elapsed = append(elapsed, d) }))
			if tc.cancel {
				cancel()
			}
			time.Sleep(tc.wait)
			stop()
			time.Sleep(time.Minute)
			if len(elapsed) != tc.count || len(elapsed) > 0 && elapsed[0] != 10*time.Second {
				t.Fatal(elapsed)
			}
		})
	}
}

func TestShellWaitBackpressure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered := make(chan struct{})
		stop := shellWaitNotice(domain.WithShellProgress(t.Context(), func(ctx context.Context, _ time.Duration) {
			close(entered)
			<-ctx.Done()
		}))
		<-entered
		stop()
	})
}

func TestShellSummaryBounded(t *testing.T) {
	for _, body := range []string{strings.Repeat("x\n", 6000), strings.Repeat("€", 3000), strings.Repeat("a\n", 1500) + strings.Repeat("z", 60000)} {
		shown, note := summarizeShellOutput(body)
		if note == "" || !utf8.ValidString(shown) || strings.Count(shown, "\n") > shellShowLines || strings.Contains(shown, "-1 of") {
			t.Fatal("invalid summary")
		}
	}
}

func TestShellPowerShellScript(t *testing.T) {
	dir := t.TempDir()
	cmd, cleanup, err := shellCommand(t.Context(), shellroute.Route{Name: shellroute.PowerShell, Executable: "pwsh.exe"}, "Start-Sleep -Seconds 1", dir, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	file := cmd.Args[len(cmd.Args)-1]
	body, err := os.ReadFile(file)
	cleanup()
	if err != nil || !strings.Contains(string(body), powershellKarta) || !strings.Contains(string(body), "Start-Sleep -Seconds 1") || !strings.Contains(strings.Join(cmd.Args, " "), "-NoProfile") {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("script not removed")
	}
}

func TestShellWSLScript(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	dir := t.TempDir()
	cmd, cleanup, err := shellCommand(ctx, shellroute.Route{Name: shellroute.Bash, Executable: "wsl.exe", WSL: true, Distribution: "fixture"}, "sleep 1; printf 'done'", dir, dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if !strings.Contains(strings.Join(cmd.Args, " "), "timeout -k 2s") || strings.Contains(strings.Join(cmd.Args, " "), "sleep 1") {
		t.Fatal(cmd.Args)
	}
	data, err := os.ReadFile(cmd.Args[len(cmd.Args)-3])
	if err != nil || !strings.HasSuffix(string(data), "sleep 1; printf 'done'\n") {
		t.Fatal(err)
	}
}
