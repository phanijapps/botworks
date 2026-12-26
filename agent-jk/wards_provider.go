package main

import (
	"context"
	"fmt"
	"path/filepath"

	"zbot/agent-jk/wards"
	"zbot/agent-jk/wardtools"
	"zbot/engine/einohand/lib/config"
	"zbot/engine/einohand/lib/noclobber"
	"zbot/zh/domain"
)

// openWards is the product's ward factory, called by the recipe once the
// home is resolved and the config loaded: resolve the vault root (rule 1:
// user-owned knowledge OUTSIDE ~/.zbot, default ~/Documents/wards), seed
// its archetype templates write-once, run the additive v2 migration, open
// it — under the recipe's context, so a cancelled boot cancels here too.
// The staged-deletion recovery needs the session store and runs in the
// recipe.
func openWards(ctx context.Context, home string, cfg config.Config) (domain.WardProvider, error) {
	root, err := wards.ResolveVaultRoot(cfg.Wards.VaultRoot, home)
	if err != nil {
		return nil, err // names config.yaml: wards.vault_root and the reason
	}
	if err := wards.Bootstrap(ctx, root); err != nil {
		return nil, fmt.Errorf("ward vault bootstrap: %w", err)
	}
	if err := wards.MigrateV2(ctx, root); err != nil {
		return nil, fmt.Errorf("ward vault v2 migration: %w", err)
	}
	vault, err := wards.OpenManaged(ctx, root, home, noclobber.Move)
	if err != nil {
		return nil, fmt.Errorf("ward vault open: %w", err)
	}
	return wardProvider{vault: vault, home: home, skillsDir: filepath.Join(home, "skills")}, nil
}

// wardProvider is the seam's provider: the vault for the policy surfaces,
// a fresh sticky host per session built over it (the product's host and
// tools — agent-jk/wardtools, which satisfy domain.WardHost).
type wardProvider struct {
	vault     *wards.Vault
	home      string
	skillsDir string // the home's top-level skills (34): what a user skill shadows
}

var _ domain.WardProvider = wardProvider{}

func (p wardProvider) Vault() domain.WardVault { return p.vault }
func (p wardProvider) NewHost() domain.WardHost {
	h := wardtools.NewHost(p.vault)
	h.SetHomeDir(p.home)
	h.SetUserSkillsDir(p.skillsDir) // 34: the ward packet drops the skills a user skill shadows
	return h
}

// WardDir is the locator seam (34): a ward's directory for reading.
func (p wardProvider) WardDir(name string) (string, bool) { return p.vault.WardDir(name) }

// Capabilities is the product's own account of the ward tools for the
// planes (15): the capability is written where the tools are. The names
// and descriptions are the same for every host; a host binds the paths —
// so the capability is PlaneOwned: its Provider is the declaration, and
// each plane offers the tools bound to the host it owns. The composition
// root relays this into the registry — it never writes it.
func (p wardProvider) Capabilities() []domain.Capability {
	tools := wardtools.NewHost(p.vault).Tools()
	return []domain.Capability{{
		Name: "ward", Provider: tools.Provider(),
		Planes:     []string{domain.PlaneResearch, domain.PlaneChat},
		PlaneOwned: true, // a declaration: a plane binds the tools to ITS host (the engine per run, the chat plane to its sticky host)
	}}
}
