package providers

// Usage as the providers report it: the request's tokens, the completion's,
// and the input a provider served from its prompt cache — read in whichever
// spelling the endpoint uses, with its presence kept, and summed over the
// rounds of an exchange (S0).

import (
	"encoding/json"

	"zbot/zh/domain"
)

// ChatUsage is REQUEST usage from the response (not content size). The
// cached input is read in whichever spelling the provider uses, and whether
// it was reported at all is kept: a reported zero is a report (S0).
type ChatUsage struct {
	PromptTokens                       int64 `json:"prompt_tokens"`
	CompletionTokens                   int64 `json:"completion_tokens"`
	CachedTokens                       int64 `json:"cached_tokens,omitempty"`
	PromptReported, CompletionReported bool  `json:"-"`
	CachedTokensReported               bool  `json:"-"`
}

// UnmarshalJSON reads the two counts and the cached input, in any of three
// spellings — Chat Completions' prompt_tokens_details.cached_tokens and
// prompt_cache_hit_tokens, the Responses API's input_tokens_details.cached_tokens
// — the first present winning.
func (u *ChatUsage) UnmarshalJSON(b []byte) error {
	var raw struct {
		PromptTokens     *int64 `json:"prompt_tokens"`
		CompletionTokens *int64 `json:"completion_tokens"`
		Details          *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
		CacheHit *int64 `json:"prompt_cache_hit_tokens"`
		Input    *struct {
			CachedTokens *int64 `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*u = ChatUsage{}
	if raw.PromptTokens != nil {
		u.PromptReported = true
		u.PromptTokens = *raw.PromptTokens
	}
	if raw.CompletionTokens != nil {
		u.CompletionReported = true
		u.CompletionTokens = *raw.CompletionTokens
	}
	switch {
	case raw.Details != nil && raw.Details.CachedTokens != nil:
		u.CachedTokens, u.CachedTokensReported = *raw.Details.CachedTokens, true
	case raw.CacheHit != nil:
		u.CachedTokens, u.CachedTokensReported = *raw.CacheHit, true
	case raw.Input != nil && raw.Input.CachedTokens != nil:
		u.CachedTokens, u.CachedTokensReported = *raw.Input.CachedTokens, true
	}
	return nil
}

// Add sums another round's usage into this one — an exchange's total — and
// keeps the cached count's presence: a round that reported it reports it.
func (u *ChatUsage) Add(other ChatUsage) {
	u.PromptReported = u.PromptReported || other.PromptReported
	u.CompletionReported = u.CompletionReported || other.CompletionReported
	u.PromptTokens += other.PromptTokens
	u.CompletionTokens += other.CompletionTokens
	if other.CachedTokensReported {
		u.CachedTokens += other.CachedTokens
		u.CachedTokensReported = true
	}
}

// ObservedUsage retains explicit zeros and accepts nonzero counts from
// adapters that construct ChatUsage directly.
func (u ChatUsage) ObservedUsage() domain.Usage {
	return domain.Usage{
		Input:  domain.Count(u.PromptTokens, u.PromptReported || u.PromptTokens != 0),
		Output: domain.Count(u.CompletionTokens, u.CompletionReported || u.CompletionTokens != 0),
		Cached: domain.Count(u.CachedTokens, u.CachedTokensReported),
	}
}
