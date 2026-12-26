package providers

import (
	"crypto/sha256"
	"encoding/hex"
)

// Fingerprint binds discovered metadata to the exact configured endpoint.
// It contains no credential and changes when a provider's endpoint changes.
func Fingerprint(p Provider) string {
	binding := p.Type + "\x00" + p.BaseURL
	if p.IsAccountBacked() {
		binding += "\x00" + p.accountFingerprint()
	}
	hash := sha256.Sum256([]byte(binding))
	return hex.EncodeToString(hash[:])
}

// RoutingFingerprint also binds an operator's locality declaration.
func RoutingFingerprint(p Provider) string {
	binding := p.Type + "\x00" + p.BaseURL + "\x00" + p.Locality
	if p.IsAccountBacked() {
		binding += "\x00" + p.accountFingerprint()
	}
	hash := sha256.Sum256([]byte(binding))
	return hex.EncodeToString(hash[:])
}
