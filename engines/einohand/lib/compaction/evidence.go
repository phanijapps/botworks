package compaction

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
)

// EvidenceKey is local to one planning pass. Equality includes the full
// body, not just its preview, and never depends on tool arguments.
type EvidenceKey struct {
	Capability, Body string
}

// RepeatableEvidence excludes independently authorized locations and any
// result with a capture claim, including a withheld one.
func RepeatableEvidence(capability, body, ref string) EvidenceKey {
	if ref != "" || strings.Contains(body, "full output saved to ") || strings.Contains(body, "[saved output location unavailable]") ||
		strings.Contains(body, "bytes truncated]") || strings.Contains(body, "[capture stopped at ") || strings.Contains(body, "[output summarized") {
		return EvidenceKey{}
	}
	return EvidenceKey{Capability: capability, Body: body}
}

// foldRepeatedEvidence replaces only previews already eligible for S04.
// The latest identical result remains in the same request. The notice is
// rebuilt each time, so no cross-request pointer or stale reference survives.
func (p ClearingPlan) foldRepeatedEvidence(msgs []Message, tools []int) int {
	if len(p.Excerpts) == 0 {
		return 0
	}
	latest := make(map[EvidenceKey]int)
	saved := 0
	for j := len(tools) - 1; j >= 0; j-- {
		i := tools[j]
		key := msgs[i].Evidence
		if key.Body == "" || strings.HasPrefix(p.Excerpts[i], focusedPrefix) {
			continue
		}
		anchor, found := latest[key]
		if !found {
			latest[key] = j + 1
			continue
		}
		if preview := p.Excerpts[i]; preview != "" {
			note := fmt.Sprintf("%sidentical evidence to tool result %d in this request; original retained in history]", EvidencePrefix, anchor)
			if len(preview) > len(note) {
				p.Excerpts[i] = note
				// Both provider shapes JSON-encode the body. The notice is
				// ASCII, while the preview may contain escaped control bytes.
				encoded, _ := json.Marshal(preview)
				saved += len(encoded) - 2 - len(note)
			}
		}
	}
	return saved
}

// EvidencePrefix marks a request-only projection, distinct from an execution
// result. It carries no authority to open a file or repeat a command.
const EvidencePrefix = "[historical result: "

func isLogNotice(line string) bool {
	return strings.HasPrefix(line, "[full output saved to ") || strings.HasPrefix(line, "[output summarized") && strings.Contains(line, "; full output saved to ")
}

func hasLogNotice(body string) bool {
	if !strings.Contains(body, "full output saved to ") {
		return false
	}
	for line := range strings.SplitSeq(body, "\n") {
		if isLogNotice(line) {
			return true
		}
	}
	return false
}

// AuthorizeLocations checks host log claims even on short, unread, picked
// or guard-only requests. Each saved location must match this result's
// live authorization. An unverified location never enters a request.
func AuthorizeLocations(capability, body, ref string) string {
	if capability != "shell" || !hasLogNotice(body) {
		return body
	}
	var out strings.Builder
	for _, line := range strings.SplitAfter(body, "\n") {
		_, raw, found := strings.Cut(line, "full output saved to ")
		if !found || !isLogNotice(line) {
			out.WriteString(line)
			continue
		}
		if ref != "" && strings.TrimSpace(raw) == ref+"]" {
			out.WriteString(line)
			continue
		}
		out.WriteString("[saved output location unavailable]")
		if strings.HasSuffix(line, "\n") {
			out.WriteByte('\n')
		}
	}
	return out.String()
}

// EvidenceExcerpt returns a bounded diagnostic preview for eligible reads.
// The reference is supplied by the host after authorization, never inferred
// from output. The byte count describes the retained result, not raw capture.
func EvidenceExcerpt(capability, body, reference string) string {
	if capability != "shell" && capability != "read" {
		return ""
	}
	if strings.HasPrefix(body, EvidencePrefix) || strings.HasPrefix(body, ClearedPrefix) {
		return ""
	}
	// The shell's own status and log notice are near the end. Drop location
	// claims from output, including counterfeit ones, unless independently proven.
	if len(body) <= 8192 {
		return ""
	}
	head, tail := 1024, 2048
	for head > 0 && !utf8.RuneStart(body[head]) {
		head--
	}
	start := len(body) - tail
	for start < len(body) && !utf8.RuneStart(body[start]) {
		start++
	}
	prefix, suffix := body[:head], body[start:]
	omitted := start - head
	hasLocation := capability == "shell" && hasLogNotice(body)
	if hasLocation {
		// A cut can bisect a location claim. Drop the entire affected line
		// from each retained edge, even when the marker falls in the gap.
		prefix, omitted = withoutLogLocations(prefix, omitted)
		suffix, omitted = withoutLogLocations(suffix, omitted)
		if start > 0 && isLogNotice(body[strings.LastIndex(body[:start], "\n")+1:start]) {
			if i := strings.IndexByte(suffix, '\n'); i >= 0 {
				omitted += i + 1
				suffix = suffix[i+1:]
			} else {
				omitted += len(suffix)
				suffix = ""
			}
		}
	}
	if omitted == 0 {
		return ""
	}
	notice := fmt.Sprintf("%s%d bytes omitted from the saved tool result", EvidencePrefix, omitted)
	if reference != "" {
		notice += "; saved capture available at " + reference
	} else if hasLocation || strings.Contains(body, "[saved output location unavailable]") {
		notice += "; saved capture location unavailable"
	}
	if strings.Contains(body, "[capture stopped at 8MB;") {
		notice += "; capture truncated at 8MB"
	}
	return notice + "]\n" + strings.ToValidUTF8(prefix, "�") + "\n…\n" + strings.ToValidUTF8(suffix, "�")
}

func withoutLogLocations(text string, omitted int) (string, int) {
	if !strings.Contains(text, "full output saved to ") {
		return text, omitted
	}
	var kept strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		if isLogNotice(line) {
			omitted += len(line)
			continue
		}
		kept.WriteString(line)
	}
	return kept.String(), omitted
}
