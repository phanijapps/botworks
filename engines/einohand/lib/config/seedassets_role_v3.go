package config

// The role seed's third version (40c): the shipped role named the retired
// engines' tools (`delegate_to_agent`, `respond`); the one engine's role
// names `karta delegate`. A home whose copy is still the earlier (v2)
// seed byte-for-byte gets the new one ONCE, behind its own marker; a
// user-edited copy is never touched, a deleted one stays deleted, and a
// fresh install seeds the new role directly and carries the marker.

import (
	"context"
	_ "embed"
	"os"
	"path/filepath"
)

// roleSeedV3Marker gates the one-time role re-seed (40c). Its PRESENCE
// means done (this package's markers are written, not removed).
const roleSeedV3Marker = ".role-seeded-v3"

// personaV2RoleBody is the role as the v2 operator set shipped it — the
// body the upgrade replaces only when byte-identical.
//
//go:embed seedassets/persona_v2/role.md
var personaV2RoleBody string

// roleSeedV3Body is the shipped role (the one-engine wording): what the
// upgrade writes and what a fresh install seeds.
//
//go:embed seedassets/prompts/role.md
var roleSeedV3Body string

// upgradeRoleSeedV3 replaces an unmodified v2 role seed with the current
// one, crash-atomically, once per home: the marker is written only once
// the file was read (an unreadable one is retried on the next boot) — and
// skipped altogether when it is already there.
func upgradeRoleSeedV3(_ context.Context, paths Paths) error {
	if markerExists(paths.Home, roleSeedV3Marker) {
		return nil
	}
	dst := filepath.Join(paths.ConfigDir("prompts"), "role.md")
	raw, err := os.ReadFile(dst)
	switch {
	case os.IsNotExist(err): // deleted: stays deleted
	case err != nil:
		return err // unreadable: neither touch it nor mark it done
	case string(raw) == personaV2RoleBody:
		if err := replaceFileAtomically(dst, []byte(roleSeedV3Body)); err != nil {
			return err
		}
	}
	return dropMarker(filepath.Join(paths.Home, roleSeedV3Marker))
}
