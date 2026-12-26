package wardtools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// summarizeShellOutput returns what the MODEL sees and a notice describing
// what was omitted ("" when nothing was). Three independent limits, first
// one hit wins — Pi's bytes+lines pair plus Hermes's per-line cap, because
// minified JSON and extracted PDF text are one enormous line that a byte
// cap alone would hand over whole. When the budget is exceeded the kept
// text is 40% head (what the command was) + 60% tail (what it produced,
// where results and errors live); the notice states exactly how much was
// omitted. Cuts land on line boundaries and never split a UTF-8 rune.
func summarizeShellOutput(full string) (shown, notice string) {
	lines := strings.Split(full, "\n")
	lineCut := false
	for i, l := range lines {
		if len(l) > shellShowLine {
			lines[i] = clipLine(l, shellShowLine)
			lineCut = true
		}
	}
	if !lineCut && len(full) <= shellShowBytes && len(lines) <= shellShowLines {
		return full, ""
	}
	// A line cut means the model is NOT seeing the whole text, so the
	// full output must be persisted. If the (now-cut) text also fits the
	// byte and line budgets, it is the answer as-is: no head+tail pass on
	// top, which would re-split the cut line at its marker.
	if lineCut {
		if cutTotal := len(strings.Join(lines, "\n")); cutTotal <= shellShowBytes && len(lines) <= shellShowLines {
			return strings.Join(lines, "\n"), "output summarized; some lines cut at " + fmt.Sprint(shellShowLine) + " chars"
		}
	}
	// Walk from both ends until the byte and line budgets are both spent.
	headBytes := int(float64(shellShowBytes) * shellHeadShare)
	tailBytes := shellShowBytes - headBytes
	maxEach := shellShowLines * 6 / 10 // head+tail lines together stay under the line cap
	var head, tail []string
	hb, tb := 0, 0
	for i := 0; i < len(lines) && i < maxEach; i++ {
		if hb+len(lines[i])+1 > headBytes {
			break
		}
		head = append(head, lines[i])
		hb += len(lines[i]) + 1
	}
	for j := len(lines) - 1; j >= 0 && j >= len(lines)-maxEach; j-- {
		if tb+len(lines[j])+1 > tailBytes {
			break
		}
		tail = append([]string{lines[j]}, tail...)
		tb += len(lines[j]) + 1
	}
	shownLines := len(head) + len(tail)
	omitted := len(lines) - shownLines
	var b strings.Builder
	b.WriteString(strings.Join(head, "\n"))
	if len(head) > 0 {
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "... [%s: %d of %d lines omitted; kept first %d and last %d] ...\\n",
		shellOmissionLabel(lineCut), omitted, len(lines), len(head), len(tail))
	b.WriteString(strings.Join(tail, "\n"))
	notice = "output summarized"
	if lineCut {
		notice += "; some lines cut at " + fmt.Sprint(shellShowLine) + " chars"
	}
	return b.String(), notice
}

func shellOmissionLabel(lineCut bool) string {
	if lineCut {
		return "OUTPUT SUMMARIZED"
	}
	return "OUTPUT TRUNCATED"
}

// clipLine shortens one over-long line, on a rune boundary, with a marker
// so the model knows the line continues in the saved file.
func clipLine(l string, max int) string {
	if max <= 0 || len(l) <= max {
		return l
	}
	cut := max
	for cut > 0 && !utf8RuneStart(l[cut]) {
		cut--
	}
	return l[:cut] + " …[line cut; full text in the saved output]"
}

// utf8RuneStart reports whether b begins a UTF-8 sequence (continuation
// bytes are 0b10xxxxxx). Kept local to avoid importing unicode/utf8 for
// one predicate.
func utf8RuneStart(b byte) bool { return b&0xC0 != 0x80 }

// persistShellOutput writes the full command output under the ward's
// data/shell/ directory and returns the ward-relative path. It never
// overwrites: the name carries a timestamp and a process-unique suffix.
func persistShellOutput(wardDir, full string) (string, error) {
	dir := filepath.Join(wardDir, shellLogDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("mkdir %s: %w", shellLogDir, err)
	}
	name := fmt.Sprintf("shell-%s-%d.log", time.Now().UTC().Format("20060102T150405.000000000"), os.Getpid())
	rel := filepath.ToSlash(filepath.Join(shellLogDir, name))
	if err := os.WriteFile(filepath.Join(dir, name), []byte(full), 0o644); err != nil {
		return "", fmt.Errorf("write %s: %w", rel, err)
	}
	return rel, nil
}
