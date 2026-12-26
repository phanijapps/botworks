package wardtools

import (
	"zbot/zh/domain"

	"zbot/agent-jk/wards"
)

// The host IS the product's WardHost (the seam 05 built from this
// package's own shape): the engine runs hosted sessions against these —
// the sticky active ward, the tool plane by kind, the prompt section, the
// handoff's existence check, the local-only policy reads, and the source
// guards (source_guard.go). Active/Reenter/Leave/SetOnTransition and the
// guards are the host's own (host.go, source_guard.go); the five the seam
// added over what the engine's old concrete interface had are here.
var _ domain.WardHost = (*Host)(nil)

// Tools is the ward tool plane by kind, built over this host: the engine
// assembles the set a run may be offered; the chat plane offers all.
func (h *Host) Tools() domain.WardTools {
	f := FileTools{Host: h}
	return domain.WardTools{
		Use:    UseTool{Host: h, Vault: h.vault},
		Create: CreateTool{Host: h, Vault: h.vault},
		Index:  WardsTool{Vault: h.vault},
		List:   ListTool{F: f},
		Read:   []domain.Tool{ReadTool{F: f}},
		Write:  WriteTool{F: f},
		Shell:  ShellTool{Host: h},
	}
}

// ActiveSection renders the "## Active Ward" prompt section for the
// hosted ward (constitution + layout packet), "" when unhosted. The
// engine places it; the product writes it.
func (h *Host) ActiveSection() string {
	return Packet(h.state())
}

// Exists reports whether a ward-relative path exists inside the active
// ward — the handoff check that a declared deliverable is a real file
// (containment and symlink rules as the file tools apply them).
func (h *Host) Exists(rel string) (bool, error) {
	return FileTools{Host: h}.Exists(rel)
}

// LocalOnlyWard asks the vault whether entering the named ward makes the
// session local-only.
func (h *Host) LocalOnlyWard(name string) (bool, error) {
	return h.vault.LocalOnlyWard(name)
}

// LocalOnlyTemplate is LocalOnlyWard for a ward about to be created from
// the archetype.
func (h *Host) LocalOnlyTemplate(archetype string) (bool, error) {
	return h.vault.LocalOnlyTemplate(archetype)
}

// Vault is the product's own vault behind this host (not on the seam);
// read under the host's lock, as the donor did.
func (h *Host) Vault() *wards.Vault {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.vault
}
