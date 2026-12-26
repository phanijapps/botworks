package mcp

// Close terminates every managed server's session — and with it the stdio
// child process the SDK spawned — and forgets them. It is the executor's
// Off: a tool plane that is unmounted must not leave servers running.
// Idempotent; safe to call with no servers.
func (e *Executor) Close() {
	e.mu.Lock()
	servers := e.servers
	e.servers = map[string]*managedServer{}
	e.mu.Unlock()
	for _, srv := range servers {
		if srv != nil && srv.session != nil {
			_ = srv.session.Close()
		}
	}
}
