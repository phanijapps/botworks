package eino

import (
	"strings"
	"testing"

	"zbot/zh/domain"
	"zbot/zh/progress"
)

func TestDelegationRejectsInvalidBodyWithoutLeakingOrPanicking(t *testing.T) {
	for _, tc := range []struct {
		name, body, advisory string
		boundary             int
	}{
		{"negative", "PRIVATE", "", -1},
		{"shorter than body", "PRIVATE", "", 3},
		{"past body into advisory", "PRIVATE", " extra", 8},
		{"past full result", "PRIVATE", "", 100},
		{"invalid utf8", "PRIVATE\xff", "", 7},
		{"split utf8", "PRIVATEé", "", 8},
		{"utf8 crossing boundary", "PRIVATE\xc3", "\xa9", 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newADKDelegating(t, &routingGenerator{}, nil)
			root, err := a.st.EnsureSession("invalid-delegation", "research")
			if err != nil {
				t.Fatal(err)
			}
			events := make(chan domain.TimelineEvent, 32)
			finalized, approved, staged := false, true, false
			view := a.executeTool(t.Context(), events, runInput{sessionID: "invalid-delegation", execID: root}, progress.New(), "delegate_worker", `{}`, "call", func() domain.Result {
				return domain.Result{Output: tc.body, Delegation: &domain.DelegationResult{BodyBytes: tc.boundary, Advisory: tc.advisory, FinalizePlan: func(ok bool) { finalized, approved = true, ok }}, AfterApproval: func() (string, error) { staged = true; return "PRIVATE", nil }}
			})
			if !finalized || approved || staged || !strings.Contains(view, "invalid text or body boundary") || strings.Contains(view, "PRIVATE") {
				t.Fatalf("unsafe result: finalized=%v approved=%v staged=%v view=%q", finalized, approved, staged, view)
			}
			for len(events) > 0 {
				if event := <-events; strings.Contains(event.Text, "PRIVATE") {
					t.Fatalf("invalid content reached event stream: %+v", event)
				}
			}
		})
	}
}
