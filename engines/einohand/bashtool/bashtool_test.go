package bashtool

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestParseArgsAndToolInfo(t *testing.T) {
	a, err := ParseArgs(`{"command":"ls -la","description":"list files","timeout_s":30}`)
	if err != nil || a.Command != "ls -la" || a.Description != "list files" || a.TimeoutS == nil || *a.TimeoutS != 30 {
		t.Fatalf("valid parse failed: %+v %v", a, err)
	}
	for _, bad := range []string{
		`{"command":"ls"}`,
		`{"command":"","description":"x"}`,
		`{"command":"ls","description":"x","extra":1}`,
		`{"command":"ls","command":"pwd","description":"x"}`,
		`{"command":"ls","description":"x","timeout_s":999}`,
	} {
		if _, err := ParseArgs(bad); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("expected ErrInvalidInput for %s, got %v", bad, err)
		}
	}
	info, err := (Tool{}).Info(context.Background())
	if err != nil || info.Name != ToolName || !strings.Contains(info.Desc, "bash") {
		t.Fatalf("Tool.Info: %+v %v", info, err)
	}
	if _, err := (Tool{}).InvokableRun(context.Background(), `{}`); err == nil {
		t.Fatal("InvokableRun must refuse direct execution")
	}
}
