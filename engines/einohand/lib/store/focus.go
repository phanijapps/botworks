package store

import (
	"encoding/json"
	"path"
	"strings"
	"unicode"
)

// FocusedReads identifies optional, completed report reads in the authorized
// provider window. Positive values identify the original result by sequence;
// zero pins a required source. Omitted ids remain under the normal policy.
// Only an independently named source can anchor a narrow question. A tool
// body can disqualify a reduction but can never nominate one.
func FocusedReads(goal string, rows []Message) map[string]int64 {
	words := focusWords(goal)
	if len(words) < 2 || len(words) > 24 || !strings.HasSuffix(strings.TrimSpace(goal), "?") || strings.Count(goal, "?") != 1 {
		return nil
	}
	if words[0] != "what" && words[0] != "when" && words[0] != "who" && words[0] != "where" {
		return nil
	}
	// Group by user exchange. Only a completed, single read with a
	// matching user request, tool arguments and result can be optional.
	var sources map[string]string
	var topics map[string]bool
	var referenced map[string]bool
	var seen map[string]bool
	for i, row := range rows {
		if row.Role != "tool" {
			continue
		}
		if row.ToolCallID == "" || seen[row.ToolCallID] {
			return nil
		}
		if seen == nil {
			seen = make(map[string]bool)
		}
		seen[row.ToolCallID] = true
		if i < 2 || i+1 >= len(rows) {
			continue
		}
		if topic := reportTopic(rows[i-2 : i+2]); topic != "" {
			if sources == nil {
				sources = make(map[string]string)
				topics = make(map[string]bool)
				referenced = make(map[string]bool)
			}
			sources[row.ToolCallID] = topic
			topics[topic] = true
		}
	}
	var anchor string
	for _, word := range words {
		if topics[word] {
			if anchor != "" && anchor != word {
				return nil
			}
			anchor = word
		}
	}
	if anchor == "" || len(topics) < 2 || !singleReportQuestion(words, anchor) {
		return nil
	}
	// A later user message or assistant conclusion may make an otherwise
	// unrelated result essential. Only the original read request and a
	// neutral acknowledgement exclude their own topic from this check.
	for i, row := range rows {
		if row.Role != "user" && row.Role != "assistant" {
			continue
		}
		if row.Role == "user" && i+2 < len(rows) && sources[rows[i+2].ToolCallID] != "" {
			continue
		}
		if row.Role == "assistant" && i > 0 && sources[rows[i-1].ToolCallID] != "" {
			topic := sources[rows[i-1].ToolCallID]
			if readAcknowledgement(row.Content, topic) {
				continue
			}
			referenced[topic] = true
		}
		for _, word := range focusWords(row.Content) {
			if topics[word] {
				referenced[word] = true
			}
		}
	}
	selection := make(map[string]int64)
	for _, row := range rows {
		topic := sources[row.ToolCallID]
		if row.Role != "tool" || topic == "" {
			continue
		}
		if topic == anchor || referenced[topic] || strings.Contains(strings.ToLower(row.Content), anchor) {
			selection[row.ToolCallID] = 0
		} else if row.Seq > 0 {
			selection[row.ToolCallID] = row.Seq
		}
	}
	return selection
}

// Admit only direct lookups. A lone report name is insufficient: comparative
// questions can refer to an unnamed second source. Unknown syntax falls back.
func singleReportQuestion(words []string, topic string) bool {
	if len(words) < 3 {
		return false
	}
	switch words[1] {
	case "is", "was", "will", "does", "did", "has":
	default:
		return false
	}
	for _, word := range words[2:] {
		if word == topic {
			continue
		}
		switch word {
		case "the", "a", "an", "for", "in", "on", "of", "about", "to", "its", "s",
			"we", "you", "it", "our", "report", "file", "say", "state", "record", "recorded",
			"decide", "decided", "discuss", "discussed", "corrected", "updated", "current",
			"original", "latest", "planned", "confirmed", "date", "deadline", "due", "launch",
			"launching", "ship", "shipping", "release", "start", "finish", "end", "scheduled",
			"status", "owner", "responsible", "located", "address", "cost", "price", "budget",
			"total", "amount", "number", "name", "value", "version", "result", "decision", "finding":
		default:
			return false
		}
	}
	return true
}

func focusWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func readAcknowledgement(content, topic string) bool {
	text := strings.ToLower(strings.TrimSpace(content))
	return text == "read the report." || text == "read the "+topic+" report." || text == "read the "+topic+" file."
}

// Only a literal single-file read is eligible. A shell command's description
// alone cannot establish that it was a read. Never interpret shell syntax.
func reportTopic(group []Message) string {
	user, intent, result, answer := group[0], group[1], group[2], group[3]
	if user.Role != "user" || intent.Role != "assistant" || result.Role != "tool" || answer.Role != "assistant" ||
		intent.Content != "" || answer.Content == "" || answer.ToolCalls != "" || result.ToolName != "shell" {
		return ""
	}
	for _, row := range group {
		if row.SessionID != user.SessionID || row.ExecutionID != user.ExecutionID || row.Agent != user.Agent || row.ResponseReplay != "" || row.Reasoning != "" || row.Surface != "" || row.Skills != "" || row.SubmissionID != "" || len(row.Attachments) != 0 {
			return ""
		}
	}
	var calls []struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if json.Unmarshal([]byte(intent.ToolCalls), &calls) != nil || len(calls) != 1 ||
		calls[0].ID != result.ToolCallID || calls[0].Function.Name != "bash" || calls[0].Type != "function" {
		return ""
	}
	var args struct {
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(calls[0].Function.Arguments), &args) != nil {
		return ""
	}
	file, ok := strings.CutPrefix(args.Command, "cat ")
	if !ok || strings.HasPrefix(file, "-") || path.Clean(file) != file || strings.HasPrefix(file, "/") || strings.Contains(file, "..") || strings.ContainsAny(file, " \t\r\n") {
		return ""
	}
	for _, r := range file {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune("./_-", r) {
			return ""
		}
	}
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	if len(name) < 3 || len(focusWords(name)) != 1 || strings.ContainsAny(name, "._-") {
		return ""
	}
	topic := strings.ToLower(name)
	words := focusWords(user.Content)
	if len(words) < 2 || (words[0] != "read" && words[0] != "inspect" && words[0] != "open") {
		return ""
	}
	words = words[1:]
	if words[0] == "the" {
		words = words[1:]
	}
	if len(words) == 2 && (words[1] == "report" || words[1] == "file") {
		words = words[:1]
	}
	if len(words) != 1 || words[0] != topic {
		return ""
	}
	return topic
}
