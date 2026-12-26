package eino

import "github.com/cloudwego/eino/components/model"

// The agent opts in only when its provider honors the standard output cap.
// This is not a separate reasoning-token budget.
func withOutputLimit(opts []model.Option, limit int) []model.Option {
	if limit <= 0 {
		return opts
	}
	return append(opts, model.WithMaxTokens(limit))
}
