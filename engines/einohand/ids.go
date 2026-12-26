package einohand

import "sync/atomic"

// atomicAdd is the one counter every row and event ID draws from.
func atomicAdd(c *int64) int64 { return atomic.AddInt64(c, 1) }
