package chat

import (
	"slices"
	"strings"
	"unicode"

	"zbot/engine/einohand/lib/store"
	"zbot/engine/einohand/lib/sysprompt"
	"zbot/zh/domain"
)

// RecallInstructions stays in the stable system prefix. The model sees the whole request,
// including prior turns, and can decide whether the evidence actually suffices.
const RecallInstructions = "Answer from sufficient saved evidence before doing new work. For recall, previous discussions and summaries, give the dated findings and respect later corrections. A request for the latest saved findings does not itself require a new search. Distinguish the date of a fact from the date it was saved. Disclose gaps, contradictions and uncertainty. Offer verification if useful. When asked to check changes or research current sources, use the authorized tools and say what could be checked. Do not claim a live check from saved data. A suggested skill is optional. Load a skill only when its procedure is needed, never just because it was offered. Follow explicit selections. Avoid redundant recall, directory searches and equivalent reports."

const recallBytes = 6000

// CompactRecall keeps Quick Chat's scope and allowance independent of agent policy.
// Incomplete evidence cannot qualify a question for the short recall budget.
func CompactRecall(hits []domain.RecallHit) ([]string, []string) {
	excerpt := sysprompt.PrepareRecall(hits, domain.ResolveScopes(nil), recallBytes)
	var lines, facts []string
	for _, fact := range excerpt.Facts {
		lines = append(lines, fact.Line)
		facts = append(facts, fact.Content)
	}
	if excerpt.Omitted {
		return append(lines, sysprompt.RecallOmission), nil
	}
	return lines, facts
}

// A soft allowance is reserved for short, evidence-backed recall. It never
// changes the tool roster. Use only the user's wording for intent, never a
// model response, tool output, suggested skill or recalled instruction.
func recallAllowance(text string, rows []store.Message, facts []string) bool {
	if len(facts) == 0 || len(text) > 400 {
		return false
	}
	request := strings.ToLower(strings.TrimSpace(text))
	request = strings.TrimSuffix(strings.TrimSuffix(request, "?"), ".")
	if strings.ContainsAny(request, "?!;,.\n\r:") {
		return false
	}
	// Only recognize a single recall question followed by a topic.
	// Mixed instructions and unfamiliar phrasing keep ordinary dispatch.
	var subject string
	for _, prefix := range []string{"what do you know about ", "what did we discuss about ", "what have we learned about ", "what did you find about ", "summarize our previous ", "summarise our previous ", "remind me about ", "recall our ", "what was our last research on "} {
		if rest, ok := strings.CutPrefix(request, prefix); ok {
			subject = rest
			break
		}
	}
	if subject == "" {
		return false
	}
	words := func(s string) []string {
		return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	}
	evidence := words(strings.Join(facts, " "))
	if subject == "that" || subject == "it" || subject == "this" {
		for i := len(rows) - 2; i >= 0; i-- {
			if rows[i].Role != "user" {
				continue
			}
			for _, term := range words(rows[i].Content) {
				if len(term) > 3 && term != "project" && term != "research" && slices.Contains(evidence, term) {
					return true
				}
			}
			return false
		}
		return false
	}
	matched := false
	for _, term := range words(subject) {
		if slices.Contains([]string{"the", "our", "latest", "previous", "project", "research", "findings", "saved", "on", "about", "for", "of", "a", "an"}, term) {
			continue
		}
		if !slices.Contains(evidence, term) {
			return false
		}
		matched = true
	}
	return matched
}
