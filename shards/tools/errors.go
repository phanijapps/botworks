package tools

import "errors"

// errNotConfigured is returned by On when Slot, Registry or Log was not
// supplied — a misconfigured mount, reported, never activated against.
var errNotConfigured = errors.New("tools: Slot, Registry and Log are required")
