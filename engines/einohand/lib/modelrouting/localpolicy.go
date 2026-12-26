package modelrouting

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"zbot/zh/domain"

	"zbot/engine/einohand/lib/providers"
	"zbot/engine/einohand/lib/store"
)

// Local-only policy, the session/ward half of model routing: a session
// marked local-only (or bound to a local-only ward) may only run a KNOWN
// local model, and may not write shared memory. This file is the
// enforcement; catalog_policy.go is the tier resolution it leans on.
// Moved verbatim from the old composition root (chat_local_policy.go and wardLocalOnly
// in researchpath.go), where it lived behind main's package boundary.

// WardLocalOnly reports whether a session is bound to a local-only ward (or
// already tainted local-only), marking it so when it is; an active ward
// that disagrees with the session binding is an error, never a silent pass.
func WardLocalOnly(vault domain.WardVault, db *store.Store, activeWard func(string) string) func(string) (bool, error) {
	return func(sessionID string) (bool, error) {
		if vault == nil || db == nil || sessionID == "" {
			return false, nil
		}
		sess, err := db.Session(sessionID)
		if err != nil {
			return false, err
		}
		actual := ""
		if activeWard != nil {
			actual = activeWard(sessionID)
		}
		if actual != "" && (sess == nil || sess.Ward != actual) {
			return false, fmt.Errorf("active ward does not match session binding")
		}
		if sess == nil {
			return false, nil
		}
		tainted, err := db.SessionLocalOnly(sessionID)
		if err != nil {
			return false, err
		}
		if sess.Ward == "" {
			return tainted, nil
		}
		local, err := vault.LocalOnlyWard(sess.Ward)
		if err != nil {
			return false, err
		}
		if local {
			if err := db.MarkSessionLocalOnly(sessionID); err != nil {
				return false, err
			}
		}
		return local || tainted, nil
	}
}

// ChatLocalModelPolicy is the chat plane's model gate: a local-only
// session — or one that enters a local-only ward — may only use a KNOWN
// local model. Entering such a ward taints the session.
func ChatLocalModelPolicy(host domain.WardHost, db *store.Store, catalog *providers.Catalog) func(string, providers.Provider, string) error {
	return func(sessionID string, provider providers.Provider, model string) error {
		local, err := db.SessionLocalOnly(sessionID)
		if err != nil {
			return err
		}
		// No ward host bound (a wards-less product): nothing to check — the
		// session-taint half below still applies. 07, reviewer P0: an
		// unguarded call here panicked the quick chat on every send.
		if host != nil {
			if active := host.Active(); active != nil {
				wardLocal, err := host.LocalOnlyWard(active.Name)
				if err != nil {
					return err
				}
				if wardLocal {
					if err := db.MarkSessionLocalOnly(sessionID); err != nil {
						return err
					}
					local = true
				}
			}
		}
		if local && !ResolvedLocalModel(catalog)(provider, model) {
			return fmt.Errorf("local-only session requires a known local model; clear the session before using a cloud model")
		}
		return nil
	}
}

// NewWardGuard wraps a ward tool so that entering or creating a local-only
// ward requires a known local chat model, and taints the session local-only.
// create selects the ward_create path (archetype templates) over ward_use.
func NewWardGuard(inner domain.Tool, host domain.WardHost, db *store.Store, sessionID string, local, create bool) domain.Tool {
	return wardGuard{inner: inner, host: host, db: db, sessionID: sessionID, local: local, create: create}
}

// NewMemoryGuard wraps a memory-writing tool so a local-only session
// cannot write shared memory.
func NewMemoryGuard(inner domain.Tool, db *store.Store, sessionID string) domain.Tool {
	return memoryGuard{inner: inner, db: db, sessionID: sessionID}
}

// wardGuard wraps a ward tool (ward_use / ward_create) with the local-only
// policy; the root constructs it with NewWardGuard.
type wardGuard struct {
	inner         domain.Tool
	host          domain.WardHost
	db            *store.Store
	sessionID     string
	local, create bool
}

// memoryGuard wraps a memory-writing tool with the local-only policy; the
// root constructs it with NewMemoryGuard.
type memoryGuard struct {
	inner     domain.Tool
	db        *store.Store
	sessionID string
}

func (g memoryGuard) Def() domain.Def { return g.inner.Def() }

func (g memoryGuard) Exec(ctx context.Context, args string) domain.Result {
	local, err := g.db.SessionLocalOnly(g.sessionID)
	if err != nil {
		return domain.Result{Err: err}
	}
	if local {
		return domain.Result{Err: fmt.Errorf("local-only sessions cannot write shared memory")}
	}
	return g.inner.Exec(ctx, args)
}

func (g wardGuard) Def() domain.Def { return g.inner.Def() }

func (g wardGuard) Exec(ctx context.Context, args string) domain.Result {
	var input struct {
		Name      string `json:"name"`
		Archetype string `json:"archetype"`
	}
	if json.Unmarshal([]byte(args), &input) != nil {
		return g.inner.Exec(ctx, args)
	}
	// Ask the HOST by name — the vault's layout (where a ward or a
	// template lives) is the product's, not the engine's (reviewer P2-9).
	var restricted bool
	var err error
	if g.create {
		restricted, err = g.host.LocalOnlyTemplate(strings.TrimSpace(input.Archetype))
	} else {
		name := strings.TrimSpace(input.Name)
		if !domain.ValidWardName(name) {
			return g.inner.Exec(ctx, args) // let ward_use produce the refusal
		}
		restricted, err = g.host.LocalOnlyWard(name)
	}
	if errors.Is(err, domain.ErrUnknownWardArchetype) {
		return g.inner.Exec(ctx, args) // let ward_create produce the refusal
	}
	if err != nil {
		return domain.Result{Err: err}
	}
	if restricted {
		if !g.local {
			return domain.Result{Err: fmt.Errorf("local-only ward requires a known local chat model")}
		}
		if err := g.db.MarkSessionLocalOnly(g.sessionID); err != nil {
			return domain.Result{Err: err}
		}
	}
	return g.inner.Exec(ctx, args)
}

// WardOrchestratorModel resolves a session's orchestrator model from its
// bound ward's zbot.yaml (empty when the session has no ward or the ward
// names none) — ward-level model policy, beside the session/ward half.
func WardOrchestratorModel(vault domain.WardVault, db *store.Store) func(sessionID string) string {
	return func(sessionID string) string {
		if vault == nil || db == nil {
			return "" // no vault bound: no ward pins a model (a shared home may still carry ward-bound rows)
		}
		sess, err := db.Session(sessionID)
		if err != nil || sess == nil || sess.Ward == "" {
			return ""
		}
		return vault.OrchestratorModel(sess.Ward)
	}
}
