package alaya

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/sugarme/tokenizer"
	"github.com/sugarme/tokenizer/pretrained"
)

// TestTokenizerTruncatesSingleLongSequence pins the 2026-12-01 daemon crash.
//
// fastembed loads the BGE tokenizer with WithTruncation(512, LongestFirst)
// and tokenizes each passage through EncodeBatch (one goroutine per input).
// The sugarme pseudo-version it pins (v0.2.3-0.20230829…) dereferenced a
// NIL pairEncoding in TruncateEncodings whenever a SINGLE sequence crossed
// the max length — so any passage of >= 512 tokens (a whole document handed
// to the distiller) crashed zbotd with SIGSEGV on the tokenizer's goroutine,
// beyond any recover() in Karta. go.mod pins tokenizer v0.3.0, which guards
// the nil; TestGoModPinsFixedTokenizer enforces that pin stays.
//
// This runs the REAL BGE tokenizer (no ONNX needed) when the fastembed cache
// exists, which is every developer and daemon machine.
func TestTokenizerTruncatesSingleLongSequence(t *testing.T) {
	path := filepath.Join(EmbedModelDir(daemonHome(t)), "fast-bge-small-en-v1.5", "tokenizer.json")
	tk, err := pretrained.FromFile(path)
	if err != nil {
		t.Skipf("BGE tokenizer not cached at %s: %v", path, err)
	}
	tk.WithTruncation(&tokenizer.TruncationParams{MaxLength: 512, Strategy: tokenizer.LongestFirst, Stride: 0})

	// 26 repeats of this sentence = 522 tokens: the smallest input that
	// crashed (25 = 502 tokens was fine). The crash fired on EncodeBatch's
	// worker goroutine, so reaching the assertions IS the test.
	long := strings.Repeat("Morgan Stanley Global Currency Research Currencies FX Pulse August 2013 Fragile Five Brazil India Indonesia South Africa Turkey ", 26)
	encs, err := tk.EncodeBatch([]tokenizer.EncodeInput{
		tokenizer.NewSingleEncodeInput(tokenizer.NewInputSequence(long)),
		tokenizer.NewSingleEncodeInput(tokenizer.NewInputSequence("fragile five")),
	}, true)
	if err != nil {
		t.Fatalf("EncodeBatch: %v", err)
	}
	if len(encs) != 2 {
		t.Fatalf("got %d encodings, want 2", len(encs))
	}
	if n := len(encs[0].GetIds()); n != 512 {
		t.Fatalf("long sequence should truncate to exactly the max, got %d ids", n)
	}
	if n := len(encs[1].GetIds()); n == 0 || n > 512 {
		t.Fatalf("short sequence: %d ids", n)
	}
}
