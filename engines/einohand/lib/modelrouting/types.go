package modelrouting

import (
	"context"

	"zbot/engine/einohand/lib/providers"
)

// Admission is the engine's per-call locality barrier: snapshot policy
// briefly before inference and again before accepting its result, so a
// model call never holds a policy lock. It is the same func type as the
// engine's RestrictedModelAdmission — the root passes it through
// unchanged — declared here so routing policy stays engine-agnostic.
type Admission func(ctx context.Context, expected providers.Provider, model string, allowUnknown bool, invoke func(providers.Provider, string) error) error

// Fallback selects and admits a local model when the chosen one is not
// admissible. Same func type as the engine's LocalModelFallback.
type Fallback func(ctx context.Context, root, assigned, agent, selected, expectedFingerprint string, requireTools bool, invoke func(providers.Provider, string, string, int) error) error

// InputBudget resolves a model's input token budget; an error fails the
// run up front rather than clamping silently.
type InputBudget func(provider, model string) (int, error)
