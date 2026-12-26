package mcp

import "unicode/utf8"

// clampUTF8 truncates s to at most max BYTES without splitting a rune
// (the contract bounds are byte lengths).
func clampUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := s[:max]
	for i := max - 1; i >= 0 && !utf8.RuneStart(cut[i]); i-- {
		cut = cut[:i]
	}
	return cut
}
