package intent

import "strings"

// SlugTitle turns a primary intent into a bounded navigation label.
func SlugTitle(intent string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(intent) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		default:
			space = true
		}
		if b.Len() >= 64 {
			break
		}
	}
	return strings.TrimSpace(b.String())
}
