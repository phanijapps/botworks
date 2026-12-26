package mcp

import "time"

// The executor's tuning knobs — the shard's own, not contract.
const (
	toolListCap     = 256
	DefaultDeadline = 10 * time.Second
)
