package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"

	"zbot/zh/domain"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// invalidate drops one exact generation. Closing outside the mutex avoids
// holding the registry admission barrier across process or transport I/O.
func (e *Executor) invalidate(name, generation string, invalid *atomic.Bool) {
	e.mu.Lock()
	invalid.Store(true)
	var session *mcp.ClientSession
	if current := e.servers[name]; current != nil && current.generation == generation {
		session = current.session
		delete(e.servers, name)
	}
	e.mu.Unlock()
	if session != nil {
		go func() { _ = session.Close() }()
	}
}

func (e *Executor) matchesLiveTool(server *managedServer, expected *mcpTool) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.servers[expected.server] != server || server.invalid == nil || server.invalid.Load() {
		return false
	}
	for _, candidate := range e.liveToolsLocked() {
		actual := candidate.(*mcpTool)
		if actual.server == expected.server && actual.extName == expected.extName && reflect.DeepEqual(actual.tool, expected.tool) {
			return true
		}
	}
	return false
}

// WithCapabilities holds live process identities stable until bind returns.
// The supplied registry snapshot is already leased by the caller. This method
// performs no process, transport or network operations under either lock.
func (e *Executor) WithCapabilities(specs map[string]domain.MCPSpec, origins []domain.MCPOrigin, bind func() error) error {
	if len(origins) > 128 {
		return errors.New("MCP source dependency limit exceeded")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	live := e.liveToolsLocked()
	for _, origin := range origins {
		current := e.servers[origin.Server]
		spec, found := specs[origin.Server]
		if !found || spec.Disabled || (spec.Command == "" && spec.URL == "") || current == nil || current.session == nil || current.invalid == nil || current.invalid.Load() || origin.Generation == "" || current.generation != origin.Generation || !sameServerSpec(current.spec, ServerSpec{Name: origin.Server, Spec: spec}) {
			return errors.New("MCP source server is unavailable or changed")
		}
		matched := false
		for _, item := range live {
			candidate := item.(*mcpTool)
			if candidate.server == origin.Server && candidate.tool.Name == origin.Tool && candidate.extName == origin.ExternalName {
				matched = true
				break
			}
		}
		if !matched {
			return errors.New("MCP source tool is unavailable or changed")
		}
	}
	return bind()
}

// specGeneration derives a server's generation from its configured spec.
func specGeneration(want ServerSpec) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s\x00%s\x00", want.Name, want.Spec.Command)
	for _, arg := range want.Spec.Args {
		_, _ = fmt.Fprintf(h, "%s\x00", arg)
	}
	for _, key := range envPairs(want.Spec.Env) {
		_, _ = fmt.Fprintf(h, "%s\x00", strings.SplitN(key, "=", 2)[0])
	}
	if want.Spec.Command == "" && want.Spec.URL != "" {
		// a URL server's identity is its endpoint WITHOUT the query (41): a
		// rotated credential re-authorizes the same tools, and a credential
		// never enters a stored digest
		_, _ = fmt.Fprintf(h, "url\x00%s\x00", endpointLabel(want.Spec.URL))
	}
	return hex.EncodeToString(h.Sum(nil))
}
