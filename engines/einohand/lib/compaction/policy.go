package compaction

import (
	"sort"

	"zbot/engine/einohand/lib/config"
)

// The context-policy seam (37). Before every send the hand loop asks the
// run's context policy — since 39 `One`, the input guard plus the clearing
// of junk; the owner's further policies, chosen per model at runtime, join
// `KnownPolicies`; `compaction.freehand_models`
// already names a policy per model and is read now, used when one exists.

// Request is what the engine asks about: the model and the request as the
// guard measures it — the serialized messages plus the tool definitions.
type Request struct {
	Model string
	Limit int // the model's input ceiling; 0 = unknown
	Bytes int
}

// ContextPolicy is consulted before every send: `Check` refuses an oversized
// request; a policy that clears also implements `Cleaner` (`clearing.go`),
// which the send asks first.
type ContextPolicy interface {
	Check(Request) error
}

// InputGuard is the refusal alone — the guard that was, CheckRequest
// unchanged; `One` adds the clearing (39).
type InputGuard struct{}

// Check refuses a request whose estimate exceeds a known limit.
func (InputGuard) Check(r Request) error { return CheckRequest(r.Model, r.Limit, r.Bytes) }

// InputGuardName is the input guard's name in `KnownPolicies`.
const InputGuardName = "input-guard"

// NoopPolicy disables both clearing and the input guard (used when an agent
// definition explicitly declares `compaction: none`).
type NoopPolicy struct{}

// Check always allows.
func (NoopPolicy) Check(Request) error { return nil }

// ResolveMode resolves a declarative compaction mode name ("none",
// "input-guard", "clear", or "" / "default") over fallback.
func ResolveMode(mode string, fallback ContextPolicy) ContextPolicy {
	switch mode {
	case "none":
		return NoopPolicy{}
	case InputGuardName:
		return InputGuard{}
	case "clear":
		return One{}
	default:
		if fallback != nil {
			return fallback
		}
		return One{}
	}
}

// KnownPolicies are the policies `compaction.freehand_models` may name —
// a fresh map each call, so a caller may add its own. `input-guard` is the
// refusal alone; `clear` (the default, `One`) also clears the junk (39);
// `none` disables clearing and guard checks.
func KnownPolicies() map[string]ContextPolicy {
	return map[string]ContextPolicy{InputGuardName: InputGuard{}, "clear": One{}, "none": NoopPolicy{}}
}

// Policies maps a model ("provider/model-id") to its policy; a model with
// none gets the default. A nil registry is `One`.
type Policies struct {
	def     ContextPolicy
	byModel map[string]ContextPolicy
}

// NewPolicies returns a registry over the default policy.
func NewPolicies(def ContextPolicy) *Policies {
	if def == nil {
		def = One{} // the input guard and the clearing (39)
	}
	return &Policies{def: def, byModel: map[string]ContextPolicy{}}
}

// Set maps a model to a policy.
func (p *Policies) Set(model string, pol ContextPolicy) {
	if pol != nil {
		p.byModel[model] = pol
	}
}

// For is the policy a send consults.
func (p *Policies) For(provider, modelID string) ContextPolicy {
	if p == nil {
		return One{}
	}
	if pol, ok := p.byModel[provider+"/"+modelID]; ok {
		return pol
	}
	return p.def
}

// PoliciesFromConfig reads `compaction.freehand_models`: each model gets
// the policy named for it when that policy exists; a name that is no
// policy yet is said once (the default policy applies).
func PoliciesFromConfig(cfg config.CompactionConfig, known map[string]ContextPolicy, logf func(string, ...any)) *Policies {
	p := NewPolicies(One{})
	names := make([]string, 0, len(cfg.FreehandModels))
	for model := range cfg.FreehandModels {
		names = append(names, model)
	}
	sort.Strings(names)
	for _, model := range names {
		name := cfg.FreehandModels[model]
		if pol := known[name]; pol != nil { // a nil under a name is no policy
			p.Set(model, pol)
			continue
		}
		if logf != nil {
			logf("compaction.freehand_models: %s names policy %q: no such policy yet — the default policy applies", model, name)
		}
	}
	return p
}

// Working targets are input tokens. The model resolver has already
// reserved output capacity. A mapped policy can request a larger target.
const (
	ChatWorkingTokens  = 16 * 1024
	AgentWorkingTokens = 32 * 1024
)

// WithWorkingTarget applies the plane's default only to the standard
// clearing policy. Model-specific targets and guard-only modes win.
func WithWorkingTarget(policy ContextPolicy, tokens int) ContextPolicy {
	if p, ok := policy.(One); ok && p.WorkingTokens == 0 {
		p.WorkingTokens = tokens
		return p
	}
	return policy
}

// One is today's policy behind the seam: the input guard's refusal and
// the clearing's plan (39) — one policy for both planes.
type One struct{ Clearing }

// Check is the input guard's.
func (One) Check(r Request) error { return InputGuard{}.Check(r) }
