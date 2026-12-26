package sysprompt

import (
	"slices"
	"strings"

	"zbot/zh/domain"
)

// PreparedRecall is a request-only excerpt. Omitted is independent of fact
// counts so an oversized-only result can be disclosed without inventing a hit.
type PreparedRecall struct {
	Facts   []RecallFact
	Omitted bool
}

// RecallFact pairs the statement used for topic matching with its dated
// display line. Graph marks a hit supplied by the knowledge graph.
type RecallFact struct {
	Content string
	Line    string
	Graph   bool
}

// RecallOmission tells the model that the excerpt is incomplete.
const RecallOmission = "Some saved facts were too large for this excerpt. Check the authorized source if needed."

// AgentContext counts only evidence, never the omission notice.
func (r PreparedRecall) AgentContext() (body string, memoryCount, knowledgeCount int) {
	var memory, knowledge []string
	for _, fact := range r.Facts {
		if fact.Graph {
			knowledge = append(knowledge, fact.Line)
		} else {
			memory = append(memory, fact.Line)
		}
	}
	body = Context(memory, knowledge)
	if r.Omitted {
		body += "- " + RecallOmission + "\n"
	}
	return body, len(memory), len(knowledge)
}

// PrepareRecall uses only the caller's authorized page. Keep rank within each
// priority, combine exact duplicates without losing distinct source dates and
// leave unresolved disagreements visible. The allowance covers escaped bullets
// and the omission notice. Each caller supplies its own fixed framing.
func PrepareRecall(hits []domain.RecallHit, visible domain.ScopeSet, allowance int) PreparedRecall {
	var eligible []domain.RecallHit
	replaced := make(map[string]bool)
	for _, h := range hits {
		r := h.Record
		if !visible.SeesRecord(r.Realm) || r.Kind.IsResourceKind() || r.Status != domain.MemoryStatusActive || r.SupersededBy != "" || r.ValidTo != nil {
			continue
		}
		if r.Supersedes != "" {
			replaced[r.Supersedes] = true
		}
		eligible = append(eligible, h)
	}
	slices.SortStableFunc(eligible, func(a, b domain.RecallHit) int {
		return correctionPriority(b.Record) - correctionPriority(a.Record)
	})
	var result PreparedRecall
	positions := make(map[string]int)
	var sources [][]string
	for _, h := range eligible {
		r := h.Record
		content := strings.TrimSpace(r.Content)
		if content == "" || replaced[r.ID] {
			continue
		}
		if len(content) > allowance {
			result.Omitted = true
			continue
		}
		i, exists := positions[content]
		if !exists {
			i = len(result.Facts)
			positions[content] = i
			result.Facts = append(result.Facts, RecallFact{Content: content})
			sources = append(sources, nil)
		}
		if slices.Contains(h.Lanes, domain.LaneGraph) || slices.Contains(h.Lanes, domain.LaneGraphHop) {
			result.Facts[i].Graph = true
		}
		label := recallSource(r)
		if !slices.Contains(sources[i], label) {
			sources[i] = append(sources[i], label)
		}
	}
	kept := result.Facts[:0]
	remaining := allowance
	for i, fact := range result.Facts {
		label := strings.Join(sources[i], "; ")
		if fact.Graph {
			label += "; graph"
		}
		fact.Line = "[" + label + "] " + fact.Content
		size := len(escapeTags(fact.Line)) + 3
		if size > remaining {
			result.Omitted = true
			continue
		}
		kept = append(kept, fact)
		remaining -= size
	}
	if result.Omitted {
		for len(kept) > 0 && remaining < len(RecallOmission)+3 {
			last := len(kept) - 1
			remaining += len(escapeTags(kept[last].Line)) + 3
			kept = kept[:last]
		}
	}
	result.Facts = kept
	return result
}

func correctionPriority(r domain.MemoryRecord) int {
	if r.Supersedes == "" && r.Kind != domain.MemoryKindCorrection {
		return 0
	}
	if r.Provenance.Source == domain.SourceUser {
		return 2
	}
	return 1
}

func recallSource(r domain.MemoryRecord) string {
	source := "unknown"
	if r.Provenance.Source.Valid() {
		source = string(r.Provenance.Source)
	}
	if correctionPriority(r) != 0 {
		source += " correction"
	}
	date := "date unknown"
	if r.ValidFrom != nil {
		date = "valid from " + r.ValidFrom.Format("2006-01-02")
	} else if !r.CreatedAt.IsZero() {
		date = "saved " + r.CreatedAt.Format("2006-01-02")
	}
	return source + ", " + date
}
