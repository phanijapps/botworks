package domain

import (
	"regexp"
)

// WardSourceIdentity identifies the ward a source read ran inside: the
// ward's name plus the token/policy a live host pins to its directory.
// Unhosted reads carry the unhosted token (see IsUnhosted).
type WardSourceIdentity struct {
	Ward, Token, Policy string
	Epoch               uint64
}

// IsUnhosted reports an identity minted outside any ward. Epoch is
// deliberately ignored: a live host stamps its epoch on unhosted
// identities too (a fetch after a ward was left), and the store's own
// classifier ignores it — comparing the whole struct would refuse a
// legitimate unhosted history once that epoch is non-zero (reviewer P1-2).
func (id WardSourceIdentity) IsUnhosted() bool {
	return id.Ward == "" && id.Token == unhostedToken && id.Policy == unhostedPolicy
}

const unhostedToken, unhostedPolicy = "unhosted-v1", "unhosted-v1"

// UnhostedWardSourceIdentity is the identity of a source read with no
// ward bound.
func UnhostedWardSourceIdentity() WardSourceIdentity {
	return WardSourceIdentity{Token: unhostedToken, Policy: unhostedPolicy}
}

// WardRecommendation is the ward part of the contract. The name must
// be a reusable domain category (never task-specific), and
// use_existing must name a ward from the vault index EXACTLY.
type WardRecommendation struct {
	Action    WardAction `json:"action"`
	WardName  string     `json:"ward_name"`
	Archetype string     `json:"archetype,omitempty"`
	Reason    string     `json:"reason"`
}

const (
	// WardUseExisting enters a ward from the vault index by its exact name.
	WardUseExisting WardAction = "use_existing"
	// WardCreateNew instantiates a ward from an archetype.
	WardCreateNew WardAction = "create_new"
)

// ValidWardName reports whether a ward name has the reusable-domain
// shape.
func ValidWardName(name string) bool { return wardNamePattern.MatchString(name) }

// wardNamePattern enforces the reusable-domain shape (the semantic
// rule — never a task/ticker name — rides in the prompt; the pattern
// enforces the syntax).
var wardNamePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,63}$`)
