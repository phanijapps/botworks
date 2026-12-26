package ladybug

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// The entity-id formula pinned by the same vector as alaya's
// EntityIDForName (the batch overlay names the id the driver assigns).
func TestHashHexMatchesTheServiceFormula(t *testing.T) {
	sum := sha256.Sum256([]byte("neovim"))
	want := hex.EncodeToString(sum[:])[:20]
	if hashHex("neovim", 20) != want {
		t.Fatalf("hashHex = %s (want %s)", hashHex("neovim", 20), want)
	}
}
