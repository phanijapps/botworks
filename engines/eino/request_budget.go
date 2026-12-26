package eino

import (
	"encoding/json"
	"fmt"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"zbot/shard/engine/compaction"
)

// checkModelRequest runs after ADK has composed messages and tool options.
// The guard covers the logical request; provider serialization/tokenization
// can differ. Never include the request body in a budget failure.
func checkModelRequest(name string, limit int, msgs []*schema.Message, opts []model.Option) error {
	if limit <= 0 {
		return nil
	}
	shapes := make([]schema.Message, len(msgs))
	for i, m := range msgs {
		if m != nil {
			shapes[i] = *m
			shapes[i].ResponseMeta = nil // previous response usage is not input
		}
	}
	o := model.GetCommonOptions(nil, opts...)
	body, err := json.Marshal(struct {
		Messages      []schema.Message   `json:"messages"`
		Tools         []*schema.ToolInfo `json:"tools,omitempty"`
		DeferredTools []*schema.ToolInfo `json:"deferred_tools,omitempty"`
	}{shapes, o.Tools, o.DeferredTools})
	if err != nil {
		return fmt.Errorf("model input budget could not be estimated for %s", name)
	}
	if err := compaction.CheckRequest(name, limit, len(body)); err != nil {
		fixed := make([]schema.Message, 0, len(shapes))
		for _, message := range shapes {
			if message.Role == schema.System {
				fixed = append(fixed, message)
			}
		}
		fixedBody, marshalErr := json.Marshal(struct {
			Messages      []schema.Message   `json:"messages"`
			Tools         []*schema.ToolInfo `json:"tools,omitempty"`
			DeferredTools []*schema.ToolInfo `json:"deferred_tools,omitempty"`
		}{fixed, o.Tools, o.DeferredTools})
		component := "no accepted reclaim candidate or protected context"
		if marshalErr == nil && compaction.CheckRequest(name, limit, len(fixedBody)) != nil {
			component = "fixed instructions and tool schemas"
		}
		return &localContextOverflow{component: component, cause: err}
	}
	return nil
}

// localContextOverflow is a local preflight failure, not a provider response.
type localContextOverflow struct {
	component string
	cause     error
}

func (e *localContextOverflow) Error() string {
	return e.cause.Error() + "; limiting component: " + e.component + "; use a model with a larger context or narrow the task to preserve exact instructions and evidence"
}
func (e *localContextOverflow) Unwrap() error { return e.cause }

func (a *Adapter) inputBudget(in runInput) int {
	b, err := a.resolveInputBudget(in)
	if err != nil {
		return 0 // the run prologue reports it (runsetup.go) before any call
	}
	return b
}

// resolveInputBudget is the one place the budget is asked for; a
// configuration error (a window that cannot fit the reserve) surfaces here
// and fails the run with the model named.
func (a *Adapter) resolveInputBudget(in runInput) (int, error) {
	if a.opts.InputBudget == nil {
		return 0, nil
	}
	return a.opts.InputBudget(in.providerName, in.modelID)
}

// reclaimTarget is the compaction target in the GUARD's units (bytes/3 +
// headroom), derived from the input limit and clamped strictly below it so
// reclaim always runs before the guard would reject. A configured
// SummarizeAt narrows it further; it can never raise it above the limit.
// Reclaim also fires whenever the composed request exceeds the limit even
// if a configuration set the target higher — handled in reclaimMW by the
// `limit` check. 0 when there is no input limit (reclaim disabled).
func (a *Adapter) reclaimTarget(in runInput, limit int) int {
	cfg := a.opts.SummarizeAt
	// SummarizeAt is in the compactor's byte/4 units; the guard measures
	// bytes/3 + headroom. A byte/4 trigger of T corresponds to ~4T bytes,
	// which the guard charges as ~4T/3. Convert so one number drives both.
	cfgGuard := cfg * 4 / 3
	if limit <= 0 {
		// No hard limit: the configured trigger alone drives reclaim.
		if cfg <= 0 {
			return 0
		}
		return cfgGuard
	}
	target := limit * 7 / 10
	if cfg > 0 && cfgGuard < target {
		target = cfgGuard
	}
	if target >= limit {
		target = limit - 1
	}
	return target
}

// summaryCap is the output budget for one summary attempt: a fraction of
// the room left at the target, bounded so a summary can never itself fill
// the window. Providers that cannot enforce it report unsupported and the
// pass declines to summarize.
func (a *Adapter) summaryCap(limit int) int {
	if limit <= 0 {
		return 0
	}
	cap := limit / 8
	if cap > 2000 {
		cap = 2000
	}
	if cap < 256 {
		cap = 256
	}
	return cap
}
