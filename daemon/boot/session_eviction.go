//go:build !einohand

package boot

import (
	"context"
	"errors"
	"fmt"

	einoengine "zbot/engine/eino"
	"zbot/shard/engine/modelrouting"
	"zbot/shard/engine/providers"
	"zbot/shard/engine/recoverypiece"
	"zbot/shard/engine/registry"
	"zbot/shard/engine/store"
	"zbot/shard/engine/synthesis"
)

// recoveryRecipe is the recovery piece's Configure: it applies the engine's
// recovery-facing setters — history admission, the independent evidence
// reviewer, local-model fallback, restricted admission (the last three are
// the engine's post-publication setters; applying them here, inside a
// piece that Needs the engine, is exactly the ordered wiring the engine
// piece's forward condition asked for) — and builds the synthesis service.
// Wiring, so it lives in the composition root; recoverypiece owns the
// lifecycle and the service's Shutdown. The server is wired by the root
// AFTER mount from the returned engine handle.
func recoveryRecipe(live recoverypiece.Live, d recoveryDeps) (*synthesis.Service, error) {
	reg := live.Registry
	// The slot carries the seam; the concrete engine is the composition
	// root's business, asserted here once (18).
	engine, ok := live.Engine.(*einoengine.Adapter)
	if !ok {
		return nil, fmt.Errorf("recovery recipe: the engine slot holds %T, not the eino adapter", live.Engine)
	}
	localPolicy := modelrouting.WardLocalOnly(d.vault, d.db, engine.ActiveWardName)
	engine.SetHistoryAdmission(reg.WithSnapshot)
	engine.SetEvidenceReviewer(independentEvidenceReviewer(d.catalog, d.providerStore, reg, d.budget, localPolicy, evidenceReviewSourceGuard(engine, d.db)))
	// Routing policy is engine-agnostic (modelrouting); the adapter's named
	// func types have identical signatures, and this is the one place that
	// knows both — so the conversion lives here, not in either package.
	engine.SetLocalModelFallback(einoengine.LocalModelFallback(modelrouting.LocalModelFallback(d.catalog, d.providerStore, d.budget)))
	engine.SetRestrictedModelAdmission(einoengine.RestrictedModelAdmission(modelrouting.RestrictedModelAdmission(d.catalog, d.providerStore)))
	return &synthesis.Service{Store: d.db, Providers: d.providerStore, Completer: providers.NewChatClient(), Bus: d.bus, SlowObservationMS: d.slowObservationMS,
		LocalPolicy: localPolicy, ResolvedLocal: modelrouting.ResolvedLocalModel(d.catalog), InputBudget: d.budget, AuthorizeReuse: synthesis.ReusePolicy(reg.Snapshot),
		DispatchModel:  boundSynthesisModel(d.catalog, d.providerStore, reg, localPolicy, synthesisSourceGuard(engine, d.db)),
		CommitEvidence: synthesisCommitGuard(engine, d.db)}, nil
}

// boundSynthesisModel admits an immutable binding and reauthorizes its result.
func boundSynthesisModel(catalog *providers.Catalog, providerStore *providers.Store, reg *registry.Registry, localPolicy func(string) (bool, error), guard func(context.Context, string, []store.SynthesisEvidence, bool, func() error) error) func(context.Context, string, string, []store.SynthesisEvidence, providers.Provider, string, bool, func(providers.Provider, string) error, func() error) error {
	return func(ctx context.Context, sessionID, agent string, evidence []store.SynthesisEvidence, expected providers.Provider, model string, local bool, invoke func(providers.Provider, string) error, commit func() error) error {
		if catalog == nil || providerStore == nil || reg == nil || guard == nil {
			return errors.New("synthesis: model policy unavailable")
		}
		admit := func(checkStore bool, action func(providers.Provider, string) error) error {
			return reg.WithSnapshot(func(snap registry.Snapshot) error {
				if err := synthesis.CheckRecoveryProvenance(snap, agent, evidence); err != nil {
					return err
				}
				requireLocal := local
				if localPolicy != nil {
					current, err := localPolicy(sessionID)
					if err != nil {
						return err
					}
					requireLocal = requireLocal || current
				}
				return providerStore.WithResolvedProvider(ctx, expected.Name, func(current providers.Provider, token string) error {
					if providers.RoutingFingerprint(current) != providers.RoutingFingerprint(expected) {
						return errors.New("synthesis: provider changed")
					}
					return catalog.WithSnapshot(func(snapshot providers.CatalogSnapshot) error {
						if requireLocal {
							tier := current.Locality
							for _, entry := range snapshot.Models {
								if entry.Provider == current.Name && entry.ID == model && entry.ProviderFingerprint == providers.Fingerprint(current) && (entry.Tier == "local" || entry.Tier == "cloud") {
									tier = entry.Tier
									break
								}
							}
							if tier != "local" {
								return errors.New("synthesis: model locality changed")
							}
						}
						if err := synthesis.CheckRecoveryProvenance(snap, agent, evidence); err != nil {
							return err
						}
						if err := ctx.Err(); err != nil {
							return err
						}
						return guard(ctx, sessionID, evidence, checkStore, func() error { return action(current, token) })
					})
				})
			})
		}
		var bound providers.Provider
		var boundToken string
		if err := admit(true, func(p providers.Provider, token string) error { bound, boundToken = p, token; return nil }); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := invoke(bound, boundToken); err != nil {
			return err
		}
		return admit(false, func(_ providers.Provider, token string) error {
			if token != boundToken {
				return errors.New("synthesis: credentials changed")
			}
			return commit()
		})
	}
}

// synthesisSourceGuard holds ward identity around the short source bind or
// atomic result commit; no ward or SQLite lock spans model inference.
func synthesisSourceGuard(engine *einoengine.Adapter, db *store.Store) func(context.Context, string, []store.SynthesisEvidence, bool, func() error) error {
	return func(ctx context.Context, sessionID string, evidence []store.SynthesisEvidence, checkStore bool, bind func() error) error {
		if engine == nil || db == nil || len(evidence) == 0 || evidence[0].NativeRef == nil {
			return errors.New("synthesis: source ward provenance unavailable")
		}
		ward := evidence[0].NativeRef.Ward
		for _, item := range evidence {
			if item.NativeRef == nil || item.NativeRef.Ward.Ward != ward.Ward || item.NativeRef.Ward.Token != ward.Token || item.NativeRef.Ward.Policy != ward.Policy {
				return errors.New("synthesis: source ward identities differ")
			}
		}
		if !checkStore {
			return bind()
		} // the guarded commit holds ward and SQLite guards
		return engine.WithWardSourceIdentity(sessionID, ward, func() error {
			return db.WithSynthesisSourceAdmission(ctx, sessionID, evidence, bind)
		})
	}
}

func synthesisCommitGuard(engine *einoengine.Adapter, db *store.Store) func(context.Context, store.Message, store.Event, int64, int64, []store.SynthesisEvidence) error {
	return func(ctx context.Context, message store.Message, event store.Event, in, out int64, evidence []store.SynthesisEvidence) error {
		if engine == nil || db == nil || len(evidence) == 0 || evidence[0].NativeRef == nil {
			return errors.New("synthesis: guarded source commit unavailable")
		}
		ward := evidence[0].NativeRef.Ward
		for _, item := range evidence {
			if item.NativeRef == nil || item.NativeRef.Ward.Ward != ward.Ward || item.NativeRef.Ward.Token != ward.Token || item.NativeRef.Ward.Policy != ward.Policy {
				return errors.New("synthesis: source ward identities differ")
			}
		}
		return db.CommitSynthesisWithSources(ctx, message, event, in, out, evidence, func(prepare, commit func() error) error {
			return engine.WithWardSourceCommit(message.SessionID, ward, prepare, commit)
		})
	}
}

// evidenceReviewSourceGuard validates active-attempt sources under the same
// ward and SQLite lease used to bind the independent model.
func evidenceReviewSourceGuard(engine *einoengine.Adapter, db *store.Store) func(context.Context, string, []store.SynthesisEvidence, store.ReviewInstructions, func() error) error {
	return func(ctx context.Context, sessionID string, evidence []store.SynthesisEvidence, instructions store.ReviewInstructions, bind func() error) error {
		if engine == nil || db == nil || len(evidence) == 0 || evidence[0].NativeRef == nil {
			return errors.New("evidence review: source provenance unavailable")
		}
		first := evidence[0].NativeRef
		for _, item := range evidence {
			if item.NativeRef == nil || item.NativeRef.ExecutionID != first.ExecutionID || item.NativeRef.AttemptID != first.AttemptID || item.NativeRef.Ward.Ward != first.Ward.Ward || item.NativeRef.Ward.Token != first.Ward.Token || item.NativeRef.Ward.Policy != first.Ward.Policy {
				return errors.New("evidence review: source identities differ")
			}
		}
		return engine.WithWardSourceIdentity(sessionID, first.Ward, func() error {
			return db.WithEvidenceReviewAdmission(ctx, sessionID, first.ExecutionID, first.AttemptID, evidence, instructions, bind)
		})
	}
}
