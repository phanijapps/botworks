package distiller

import (
	"strings"
	"testing"
)

// A6: the transcript renders [seq] beside each message, and an observation's
// `message` and `valid_from` survive the lenient decode.
func TestTranscriptRendersSeqAndDecodeCarriesTrace(t *testing.T) {
	got := renderTranscript([]SessionMessage{{Role: "user", Content: "hello", Seq: 7}, {Role: "assistant", Content: "hi"}}, 200)
	if !strings.Contains(got, "[7] USER: hello") || !strings.Contains(got, "ASSISTANT: hi") {
		t.Fatalf("the transcript renders [seq] when known: %q", got)
	}
	x := mustDecode(t, `{"observations": [{"kind": "fact", "content": "Uses pnpm", "message": 7, "valid_from": "2024-06-17"}], "entities": [], "relationships": [], "proposed_types": []}`)
	if x.Observations[0].Message != 7 || x.Observations[0].ValidFrom != "2024-06-17" {
		t.Fatalf("message and valid_from decoded: %+v", x.Observations[0])
	}
	x = mustDecode(t, `{"observations": [{"kind": "fact", "content": "Uses pnpm", "message": "seven"}], "entities": [], "relationships": [], "proposed_types": []}`)
	if x.Observations[0].Message != 0 || !strings.Contains(strings.Join(x.notes, "\n"), "message is not a positive integer") {
		t.Fatalf("a non-integer message is ignored and noted: %+v %v", x.Observations[0], x.notes)
	}
}
