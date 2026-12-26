package eino

// SetParallelLimit sets the maximum simultaneous sibling delegations.
// A limit of one is the rollback switch for sequential execution.
func (a *Adapter) SetParallelLimit(limit int) {
	if limit >= 1 && limit <= 16 {
		a.parallelLimit = limit
	}
}
