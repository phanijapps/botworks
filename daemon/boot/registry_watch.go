package boot

// watchRegistry keeps two things current with the registry — the resource
// index and the MCP executor's live tools. The index is fed by a coalescing
// worker: every change SIGNALS it, because the watcher callback must not
// block (sync does alaya I/O; the worker takes the latest snapshot), and it
// is signalled once before return so the boot sync has no gap at the seam.
// The returned func stops the worker and waits; the index uses Alaya, whose
// shutdown must run after the caller's deferred stop.

import (
	"context"
	"log"

	"zbot/engine/einohand/lib/registry"
	"zbot/shard/tools/mcp"

	"zbot/engine/einohand/lib/resourceindex"
)

func watchRegistry(ctx context.Context, reg *registry.Registry, resIndex *resourceindex.Indexer, mcpExec *mcp.Executor, name string) (stop func()) {
	//
	// Resource index follows the registry: every change SIGNALS a
	// coalescing worker (the watcher callback must not block — sync
	// does alaya I/O; the worker takes the latest snapshot).
	dirty := make(chan struct{}, 1)
	dirty <- struct{}{} // register before startup sync: no gap at the seam
	indexCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-indexCtx.Done():
				return
			case <-dirty:
				if indexCtx.Err() != nil {
					return
				}
				if err := resIndex.Sync(indexCtx, reg.Snapshot()); err != nil && indexCtx.Err() == nil {
					log.Printf("%s: resource index sync failed: %v", name, err)
				}
			}
		}
	}()
	reg.Subscribe(func(registry.Change) {
		mcpExec.Refresh(context.WithoutCancel(ctx)) // live tools follow the registry
		select {                                    // coalesce: one pending signal is enough
		case dirty <- struct{}{}:
		default:
		}
	})
	return func() {
		cancel()
		<-done
	}
}
