// Package sysprompt composes Karta's system prompts from prompt kinds
// (kinds.go): one YAML array per prompt kind under config/prompts/kinds/,
// every section rendered as a tag. This file holds the dynamic sections'
// bodies — the goal-run wrapper's skills rows, the MCP lines and the
// recall Context — which the kinds list as named inputs (the analyst's
// Task Analysis and Ward step left in 38d). Failures are
// loud and typed (spec: system-prompt).
//
// Boundaries: imports registry + domain (downward, like chat; config
// imports this package for its translator, never the reverse); never
// engine, server, or client code.
package sysprompt

import (
	"fmt"
	"strings"
)

// Context renders the context body from recalled memory and knowledge
// (the kind's tag is the heading). Empty recall renders no body.
func Context(memory, knowledge []string) string {
	if len(memory) == 0 && len(knowledge) == 0 {
		return ""
	}
	var b strings.Builder
	if len(memory) > 0 {
		b.WriteString("\nRecalled memory:\n")
		for _, m := range memory {
			fmt.Fprintf(&b, "- %s\n", m)
		}
	}
	if len(knowledge) > 0 {
		b.WriteString("\nRelated knowledge:\n")
		for _, k := range knowledge {
			fmt.Fprintf(&b, "- %s\n", k)
		}
	}
	return b.String()
}

// RecallBody renders the quick-chat context body from remembered facts
// (the lean exchange's recall); empty when nothing was recalled.
func RecallBody(hits []string) string {
	if len(hits) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Remembered facts relevant to this message:\n")
	for _, h := range hits {
		fmt.Fprintf(&b, "- %s\n", h)
	}
	return b.String()
}
