package boot

import (
	"context"
	"sync"
	"time"

	"zbot/daemon/server"
	"zbot/shard/memory/alaya"
)

// memoryStatusProvider feeds /healthz: the producer's state and the
// pending count, memoized for 5 s (a Cypher count per probe would be
// waste; the last value survives a transient error).
func memoryStatusProvider(sys *alaya.System, status alaya.EmbeddingStatus) func() server.MemoryStatus {
	cache := struct {
		sync.Mutex
		value   int
		fetched time.Time
	}{}
	return func() server.MemoryStatus {
		pending := 0
		if status.Producer == alaya.EmbeddingsOn {
			cache.Lock()
			if time.Since(cache.fetched) > 5*time.Second {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second) // ctx-ok: health probe root
				if n, err := sys.PendingEmbeddings(ctx); err == nil {
					cache.value, cache.fetched = n, time.Now()
				}
				cancel()
			}
			pending = cache.value
			cache.Unlock()
		}
		return server.MemoryStatus{Producer: status.Producer, Reason: status.Reason, Model: status.Model, Pending: pending}
	}
}
