package domain

// MergeOutcome is what one entity merge did (knowledge-graph B1 v3): the
// survivor, the folded row, and what moved.
type MergeOutcome struct {
	// Into is the surviving entity's id; Folded the row that was merged into
	// it and deleted.
	Into   string `json:"into"`
	Folded string `json:"folded"`
	// Records re-pointed (their entities list and derived mention edge).
	Records int `json:"records"`
	// Edges re-pointed through the folded row, and Dropped the edges that
	// joined the two rows — a self-loop on the survivor, kept nowhere.
	Edges   int `json:"edges"`
	Dropped int `json:"dropped_edges"`
	// Aliases the folded row's name and aliases added to the survivor.
	Aliases int `json:"aliases"`
}

// EntityDuplicate is one candidate a merge would fold into the anchor: a row
// that claims the anchor's name or one of its aliases — the shared spellings
// say why.
type EntityDuplicate struct {
	Entity Entity   `json:"entity"`
	Shared []string `json:"shared"`
}
