package domain

// Operator forget (knowledge-graph R4): a memory that cannot forget is a
// hoarder. An operator may forget a record, an entity (with its edges), an
// edge, or a whole realm; an agent never may. A forget is a HARD delete — a
// tombstone would retain the content — and it cleans up every reference to
// what it removes: contributions, edge ledger rows, entity lists, Mentions,
// the supersede links of neighbours. An edge left with no evidence reads as
// `unrecorded` from then on (visible, flagged, never silently rewritten).
// One `alaya_tool_invoked` event per forget carries ids, never content.

// ForgetCounts is what one forget removed.
type ForgetCounts struct {
	Records       int
	Relationships int
	Entities      int
	Contributions int // record contributions and edge ledger rows
	Mentions      int
}
