package wardtools

import (
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zbot/zh/domain"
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
		if len(lines) <= shellShowLines {
			if joined := strings.Join(lines, "\n"); len(joined) <= shellShowBytes {
				return joined, "output summarized; some lines cut at " + fmt.Sprint(shellShowLine) + " chars"
			}
		}
	}
	// Walk from both ends until the byte and line budgets are both spent.
	headBytes := int(float64(shellShowBytes) * shellHeadShare)
	tailBytes := shellShowBytes - headBytes
	maxTail := shellShowLines * 6 / 10
	maxHead := shellShowLines - maxTail
	hb, tb := 0, 0
	headEnd, tailStart := 0, len(lines)
	for i := 0; i < len(lines) && i < maxHead; i++ {
		if hb+len(lines[i])+1 > headBytes {
			break
		}
		headEnd++
		hb += len(lines[i]) + 1
	}
	for j := len(lines) - 1; j >= headEnd && j >= len(lines)-maxTail; j-- {
		if tb+len(lines[j])+1 > tailBytes {
			break
		}
		tailStart--
		tb += len(lines[j]) + 1
	}
	head, tail := lines[:headEnd], lines[tailStart:]
	shownLines := len(head) + len(tail)
	omitted := len(lines) - shownLines
	var b strings.Builder
	b.Grow(hb + tb + 128)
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

// shellRecovery is minted only for a file this host just saved. It is
// request-local and must still match the original ward and file identity.
func (h *Host) shellRecovery(identity domain.WardSourceIdentity, root, relative, full string) func() string {
	digest := sha256.Sum256([]byte(full))
	path := filepath.Join(root, filepath.FromSlash(relative))
	original, err := os.Lstat(path)
	if err != nil || !original.Mode().IsRegular() {
		return nil
	}
	return func() string {
		err := h.WithSourceIdentity(identity, true, func() error {
			dir, err := os.OpenRoot(root)
			if err != nil {
				return err
			}
			defer dir.Close()
			current, err := dir.Lstat(filepath.FromSlash(relative))
			if err != nil {
				return err
			}
			if !current.Mode().IsRegular() || !os.SameFile(original, current) || current.Size() != original.Size() || current.Mode().Perm()&0444 == 0 {
				return fmt.Errorf("saved output changed")
			}
			file, err := dir.Open(filepath.FromSlash(relative))
			if err != nil {
				return err
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil || !os.SameFile(info, original) {
				return fmt.Errorf("saved output changed")
			}
			hash := sha256.New()
			if _, err := io.Copy(hash, io.LimitReader(file, original.Size()+1)); err != nil {
				return err
			}
			if !slices.Equal(hash.Sum(nil), digest[:]) {
				return fmt.Errorf("saved output changed")
			}
			return nil
		})
		if err != nil {
			return ""
		}
		return relative
	}
}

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
