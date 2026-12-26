package eino

import (
	"context"
	"errors"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"zbot/shard/engine/providers"
)

// RestrictedModelAdmission binds and rechecks a permitted model for one call.
type RestrictedModelAdmission func(context.Context, providers.Provider, string, bool, func(providers.Provider, string) error) error

// SetRestrictedModelAdmission supplies the host's per-call locality barrier.
func (a *Adapter) SetRestrictedModelAdmission(fn RestrictedModelAdmission) {
	a.restrictedAdmission = fn
}

type restrictedGenerator struct {
	a  *Adapter
	in runInput
}

func (g *restrictedGenerator) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	allowUnknown := !g.in.localOnly && g.in.rootTier == "unknown" && g.in.routingRoot == g.in.providerName+"/"+g.in.modelID && g.in.routingRootFingerprint != "" && g.in.routingRootFingerprint == providers.Fingerprint(g.in.prov)
	if g.a.restrictedAdmission == nil {
		return nil, errors.New("local-only policy: per-call admission unavailable")
	}
	var result *schema.Message
	err := g.a.restrictedAdmission(ctx, g.in.prov, g.in.modelID, allowUnknown, func(p providers.Provider, token string) error {
		generator, err := g.a.newModel(ctx, p, token, g.in.modelID)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		invoke, err := g.a.bindHistoryGenerator(ctx, g.in, generator, messages, opts)
		if err != nil {
			return err
		}
		result, err = invoke(ctx)
		return err
	})
	return result, err
}
