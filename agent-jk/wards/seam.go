package wards

import (
	"os"
	"path/filepath"

	"zbot/zh/domain"
)

// The vault IS the product's WardVault (the seam 05/06 built): the
// engine's local-only and orchestrator-model rules and the daemon's ward
// handlers read it through these. Index, Detail and Root are the vault's
// own (wards.go); the two name-based policy reads and the template read
// are added here.
var _ domain.WardVault = (*Vault)(nil)

// LocalOnlyWard reports whether the named ward requires local models.
func (v *Vault) LocalOnlyWard(name string) (bool, error) {
	if loc := v.location(name); loc != nil && loc.Orphaned {
		return false, domain.ErrWardOrphaned
	}
	dir, ok := v.WardDir(name)
	if !ok {
		return ReadLocalOnly(filepath.Join(v.root, name))
	}
	return ReadLocalOnly(dir)
}

// OrchestratorModel is the named ward's "provider/model" override ("" =
// inherit), from its hashed config.
func (v *Vault) OrchestratorModel(name string) string {
	dir, ok := v.WardDir(name)
	if !ok {
		return ""
	}
	return ReadZbotConfig(dir).OrchestratorModel()
}

// LocalOnlyTemplate is LocalOnlyWard for a ward about to be created from
// the archetype: the template's own hashed config decides. An archetype
// the vault has no template for is ErrUnknownWardArchetype — the daemon's
// ward_create then lets the real tool refuse it.
func (v *Vault) LocalOnlyTemplate(archetype string) (bool, error) {
	if archetype == "" {
		archetype = "generic"
	}
	dir := filepath.Join(v.root, templatesDir, archetype)
	if _, err := os.Stat(dir); err != nil {
		return false, domain.ErrUnknownWardArchetype
	}
	return ReadLocalOnly(dir)
}
