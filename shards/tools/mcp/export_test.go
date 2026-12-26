package mcp

// Test seams (41), in the package so the production API carries none:
// the redactor on its own, and a URL server's network waits.

import (
	"time"

	"zbot/zh/domain"
)

func ScrubEndpoint(spec domain.MCPSpec, err error) error { return scrubEndpoint(spec, err) }

// SetURLTimeouts bounds the dial/handshake and the first-byte waits of
// every URL server dialed afterwards, and returns the restore to
// register with t.Cleanup (the production bounds put back).
func SetURLTimeouts(dial, header time.Duration) func() {
	urlClientMu.Lock()
	prevDial, prevHead := urlDialTimeout, urlHeadTimeout
	urlDialTimeout, urlHeadTimeout = dial, header
	urlClientInst = nil // rebuilt on the next dial
	urlClientMu.Unlock()
	return func() { SetURLTimeouts(prevDial, prevHead) }
}
