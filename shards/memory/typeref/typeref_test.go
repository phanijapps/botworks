package typeref

import "testing"

// The one rule: blank matches nothing; the key compares verbatim; the
// name and aliases compare normalized and case-folded (Unicode simple
// folding — σ/ς — and whitespace collapse), never by lower-casing alone.
func TestMatches(t *testing.T) {
	aliases := []string{"Text  Editor", "editor"}
	if Matches("", "tool", "Tool", aliases) {
		t.Fatal("a blank reference matches nothing")
	}
	if !Matches("tool", "tool", "Something Else", nil) {
		t.Fatal("the stored key compares verbatim")
	}
	if Matches("Tool", "tool", "x", nil) || Matches("tool", "Tool", "x", nil) {
		t.Fatal("the stored key compares verbatim — a mixed-case stored key is not matched")
	}
	for _, ref := range []string{"text editor", "editor"} {
		if !Matches(ref, "unrelated", "x", aliases) {
			t.Fatalf("alias %q matches through normalization", ref)
		}
	}
	if !Matches("text editor", "k", "Text  Editor", nil) || Matches("text  editor", "k", "Text Editor", nil) {
		t.Fatal("names compare normalized (the reference must be normalized too)")
	}
	// Unicode simple folding: final sigma folds to sigma; lower-casing ς gives ς
	if !Matches(Normalize("ος"), "k", "οσ", nil) { // the reference keeps ς under lower-casing; the fold matches it to σ
		t.Fatal("ς and σ are one letter under case folding")
	}
	if Matches("editors", "k", "editor", []string{"editor"}) {
		t.Fatal("no prefix or substring matching")
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{"  Text\n Editor ": "text editor", "IDE": "ide", "": ""} {
		if got := Normalize(in); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}
