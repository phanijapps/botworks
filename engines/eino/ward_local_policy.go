package eino

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"zbot/zh/domain"
)

// A run may not enter a local-only ward after its model and compactor were
// resolved. It must start in that ward so the policy applies before analysis.
type guardWardPolicy struct {
	inner  domain.Tool
	in     runInput
	create bool
}

func (g guardWardPolicy) Def() domain.Def { return g.inner.Def() }

func (g guardWardPolicy) Exec(ctx context.Context, args string) domain.Result {
	if g.in.localOnly {
		return g.inner.Exec(ctx, args)
	}
	var input struct {
		Name      string `json:"name"`
		Archetype string `json:"archetype"`
	}
	if json.Unmarshal([]byte(args), &input) != nil {
		return g.inner.Exec(ctx, args)
	}
	// Ask the HOST by name — the vault's layout is the product's (P2-9).
	var local bool
	var err error
	if g.create {
		local, err = g.in.wardHost.LocalOnlyTemplate(strings.TrimSpace(input.Archetype))
	} else {
		name := strings.TrimSpace(input.Name)
		if !domain.ValidWardName(name) {
			return g.inner.Exec(ctx, args) // let ward_create/ward_use produce the refusal
		}
		local, err = g.in.wardHost.LocalOnlyWard(name)
	}
	if errors.Is(err, domain.ErrUnknownWardArchetype) {
		return g.inner.Exec(ctx, args)
	}
	if err != nil {
		return domain.Result{Err: err}
	}
	if local {
		return domain.Result{Err: fmt.Errorf("local-only ward must be selected before starting the run")}
	}
	return g.inner.Exec(ctx, args)
}
