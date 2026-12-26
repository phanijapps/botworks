package progress

import (
	"strings"
	"testing"
)

func TestLoopDecisions(t *testing.T) {
	for _, tc := range []struct {
		name, tool, fail string
		varied           bool
		stop             bool
	}{
		{"failure", "shell", "error", false, true},
		{"invalid", "bash", "invalid_input", false, true},
		{"alternating", "shell", "failed", true, true},
		{"poll", "delegate_wait", "", false, false},
		{"read", "read", "", false, false},
		{"write", "write", "", false, false},
		{"success", "shell", "", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var loop Loop
			notes := 0
			for i := range 12 {
				var r Round
				args := "secret A"
				if tc.varied && i%2 == 1 {
					args = "secret B"
				}
				r.Observe(tc.tool, args, tc.fail, "private evidence", false)
				d := loop.Finish(r)
				if strings.Contains(d.Note, "secret") || strings.Contains(d.Note, "private") {
					t.Fatal("raw data in recovery")
				}
				if d.Note != "" {
					notes++
				}
				if d.Stop != (tc.stop && i == 4) {
					t.Fatalf("round %d, %+v", i, d)
				}
				if d.Stop {
					break
				}
			}
			if (tc.stop || tc.tool == "read") != (notes > 0) {
				t.Fatal("missing or spurious recovery", notes)
			}
		})
	}
}

func TestLoopDoesNotStopOnPartialOrAlternatingRead(t *testing.T) {
	for _, kind := range []string{"read", "partial", "clipped"} {
		var loop Loop
		for i := range 10 {
			var r Round
			if kind == "read" && i%2 == 1 {
				r.Observe("read", "x", "", "ready", false)
			} else {
				evidence := "failure"
				if kind == "clipped" {
					evidence += " [100 bytes truncated]"
				}
				r.Observe("shell", "x", "error", evidence, kind == "partial")
			}
			if loop.Finish(r).Stop {
				t.Fatal(kind, i)
			}
		}
	}
}

func TestLoopResetsOnProgress(t *testing.T) {
	var loop Loop
	for i := range 24 {
		var r Round
		r.Observe("shell", "same", "error", "failure", false)
		if i%4 == 3 {
			r.Observe("write", "same", "", "saved", false)
		}
		if loop.Finish(r).Stop {
			t.Fatal("mixed batch stalled")
		}
	}
	for _, change := range []string{"evidence", "category", "args", "success"} {
		loop = Loop{}
		for i := range 12 {
			var r Round
			args, category, output := "same", "error", "failed"
			if i%5 == 4 {
				switch change {
				case "evidence":
					output = "changed"
				case "category":
					category = "invalid_input"
				case "args":
					args = "retry"
				case "success":
					category = ""
				}
			}
			r.Observe("read", args, category, output, false)
			if loop.Finish(r).Stop {
				t.Fatal("change ignored", change)
			}
		}
	}
}
