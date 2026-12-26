package distiller

import (
	"fmt"
	"strings"

	"zbot/shard/memory/alaya"
	"zbot/zh/domain"
)

// defaultPrompt is the adapted distillation prompt (reviewed from the
// agentzero-lineage distillation-prompt.md): alaya's five kinds,
// tags for dot-keys and epistemic classes, collapsed entity types,
// generalized procedure steps, episode split (learnings only).
// defaultPrompt is the adapted distillation prompt; its source of truth is
// zh/domain (the server exposes it over the API, so the harness owns the
// text). Kept as a local name for the embedded-template machinery below.
const defaultPrompt = domain.DefaultDistillationPrompt

// DefaultPrompt returns the embedded distillation prompt (settings
// surface + seeding use) — the USER's part; the server-owned output
// contract and the registry snapshot are appended by ComposePrompt.
func DefaultPrompt() string { return defaultPrompt }

// outputContract is the server-owned tail of every prompt (knowledge-
// ontology D-O5, G1 P1-3): it supersedes whatever an older override
// says about the output shape ("exactly three fields") and states the
// type rules — reuse an accepted type, or propose at most 3 per session
// and use the proposal as a reference.
const outputContract = `
## OUTPUT CONTRACT (authoritative — it supersedes any earlier wording about the output shape)
Respond with ONLY one valid JSON object with EXACTLY these four top-level fields:
{
  "observations": [ {"kind": "fact|preference|correction|observation|procedure", "subject": "user", "content": "...", "tags": ["dot.key", "epistemic:class"], "confidence": 0.0-1.0, "entities": ["entity name"]} ],
  "entities": [ {"name": "entity name", "type": "<an accepted entity type below, or one of your proposed_types names>", "aliases": ["alt name"]} ],
  "relationships": [ {"from": "entity name", "to": "entity name", "type": "<an accepted relation type below, or one of your proposed_types names>", "evidence_observations": [0], "basis": "stated|implied|inferred"} ],
  "proposed_types": [ {"kind": "entity|relation", "name": "snake_case_name", "definition": "one sentence", "parent": "<the nearest accepted type of the same kind>"} ]
}
Type rules (entities):
- USE an accepted entity type from the ontology below, exactly as written or by a listed alias. Never invent a type that is not listed and not in your own proposed_types.
- PROPOSE a type only when no accepted type fits: at most 3 proposals per session in total, each with a one-sentence definition and an accepted parent (the nearest broader type). Then use the proposed name consistently for the entities it describes.
- Every entity must have a type. "other" is a deliberate choice for a file, event, artifact or role — never a fallback for a type you are unsure about.
Relationship rules:
- USE an accepted relation type (a verb listed below) for "type"; never a verb that is not listed and not in your own proposed_types (a retired verb is refused — the operator can re-accept it). Both endpoints must be entities of THIS extraction's "entities" array (by name).
- "evidence_observations" lists the 0-based positions in THIS output's "observations" array whose statement asserts the relationship — at least one for "stated" or "implied"; a record that merely mentions both endpoints is NOT evidence of the predicate.
- "basis": "stated" (the transcript says it), "implied" (strongly implied), "inferred" (your inference — recorded as a candidate, never written as a fact).

## ONTOLOGY (the registry — accepted entity types with definitions and aliases, then pending proposals)
`

// ComposePrompt builds the full system prompt: the user's part (an
// override or the embedded default), then the authoritative output
// contract and the registry snapshot.
func ComposePrompt(userPrompt string, snap alaya.OntologySnapshot) string {
	if strings.TrimSpace(userPrompt) == "" {
		userPrompt = defaultPrompt
	}
	return userPrompt + outputContract + RenderSnapshot(snap)
}

// RenderSnapshot renders the registry as the prompt's compact, ordered
// text: accepted entity types (key — definition; aliases; parent), then
// accepted relation types WITH their definitions, then pending proposals
// (entities and relations) with their definitions so a later
// session can reuse a pending definition VERBATIM (a matching vote).
func RenderSnapshot(snap alaya.OntologySnapshot) string {
	var b strings.Builder
	b.WriteString("Accepted entity types:\n")
	for _, t := range snap.Accepted {
		if t.Kind != domain.KindEntity {
			continue
		}
		fmt.Fprintf(&b, "- %s — %s", t.Key, t.Definition)
		if t.Parent != "" {
			fmt.Fprintf(&b, " (a kind of %s)", t.Parent)
		}
		if len(t.Aliases) > 0 {
			fmt.Fprintf(&b, "; aliases: %s", strings.Join(t.Aliases, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("Accepted relation types (verbs — reuse one, or propose a new one under the nearest accepted relation type):\n")
	for _, t := range snap.Accepted {
		if t.Kind != domain.KindRelation {
			continue
		}
		fmt.Fprintf(&b, "- %s — %s", t.Key, t.Definition)
		if t.Parent != "" {
			fmt.Fprintf(&b, " (a kind of %s)", t.Parent)
		}
		if len(t.Aliases) > 0 {
			fmt.Fprintf(&b, "; aliases: %s", strings.Join(t.Aliases, ", "))
		}
		b.WriteString("\n")
	}
	if len(snap.Pending) > 0 {
		b.WriteString("Pending proposals, entities and relations alike (reuse the definition EXACTLY when you propose the same type):\n")
		for _, t := range snap.Pending {
			if t.Kind != domain.KindEntity && t.Kind != domain.KindRelation {
				continue
			}
			fmt.Fprintf(&b, "- %s — %s (parent %s; %d supporting session(s))\n", t.Key, t.Definition, t.Parent, t.Support)
		}
	}
	return b.String()
}
