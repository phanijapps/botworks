package compaction

import "fmt"

const requestHeadroom = 32

// CheckRequest checks a serialized approximation of the prepared request.
// Byte/3 with framing headroom is intentionally more conservative than
// the byte/4 compaction trigger, not an exact provider tokenizer.
// CheckRequest refuses a model input whose estimated token count
// exceeds the model's limit.
// CheckRequest refuses a model input whose estimated token count
// exceeds the model's limit.
func CheckRequest(model string, limit, inputBytes int) error {
	if limit <= 0 {
		return nil
	}
	estimate := (inputBytes+2)/3 + requestHeadroom
	if estimate > limit {
		return fmt.Errorf("model input budget exceeded for %s: estimated %d tokens, limit %d", model, estimate, limit)
	}
	return nil
}
