package oauth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"strings"
	"time"

	"zbot/engine/einohand/lib/modelaccounts"
)

type jwtHeader struct {
	Algorithm string   `json:"alg"`
	KeyID     string   `json:"kid"`
	Critical  []string `json:"crit"`
}
type claims struct {
	Issuer          string          `json:"iss"`
	Subject         string          `json:"sub"`
	Audience        json.RawMessage `json:"aud"`
	AuthorizedParty string          `json:"azp"`
	Expiry          int64           `json:"exp"`
	NotBefore       int64           `json:"nbf"`
	Nonce           string          `json:"nonce"`
	Email           string          `json:"email"`
	EmailVerified   bool            `json:"email_verified"`
}
type jwk struct {
	KeyID     string `json:"kid"`
	Type      string `json:"kty"`
	Algorithm string `json:"alg"`
	Use       string `json:"use"`
	Modulus   string `json:"n"`
	Exponent  string `json:"e"`
}
type keySet struct {
	Keys []jwk `json:"keys"`
}

func decodePart(part string, value any) bool {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	return err == nil && json.Unmarshal(raw, value) == nil
}

func validAudience(raw json.RawMessage, azp, clientID string) bool {
	var audience []string
	var single string
	if json.Unmarshal(raw, &single) == nil {
		audience = []string{single}
	} else if json.Unmarshal(raw, &audience) != nil {
		return false
	}
	if len(audience) == 0 || (len(audience) > 1 && azp != clientID) || (azp != "" && azp != clientID) {
		return false
	}
	for _, a := range audience {
		if a == clientID {
			return true
		}
	}
	return false
}

func publicKey(set keySet, keyID string) *rsa.PublicKey {
	var found *rsa.PublicKey
	for _, key := range set.Keys {
		if key.KeyID != keyID {
			continue
		}
		if found != nil || key.Type != "RSA" || (key.Algorithm != "" && key.Algorithm != "RS256") || (key.Use != "" && key.Use != "sig") {
			return nil
		}
		n, err := base64.RawURLEncoding.DecodeString(key.Modulus)
		if err != nil {
			return nil
		}
		e, err := base64.RawURLEncoding.DecodeString(key.Exponent)
		if err != nil || len(e) == 0 || len(e) > 4 {
			return nil
		}
		modulus := new(big.Int).SetBytes(n)
		exponent := new(big.Int).SetBytes(e).Int64()
		if modulus.BitLen() < 2048 || modulus.BitLen() > 8192 || modulus.Bit(0) == 0 || exponent < 3 || exponent > 2147483647 || exponent%2 == 0 {
			return nil
		}
		found = &rsa.PublicKey{N: modulus, E: int(exponent)}
	}
	return found
}

// verifyIdentity trusts only the fixed official JWKS endpoint and RS256.
// Claims are usable only after the matching published key verifies the signature.
func verifyIdentity(ctx context.Context, client *http.Client, token, clientID, nonce string) (modelaccounts.VerifiedIdentity, error) {
	if len(token) > 64<<10 {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	parts := strings.Split(token, ".")
	var header jwtHeader
	var c claims
	if len(parts) != 3 || !decodePart(parts[0], &header) || header.Algorithm != "RS256" || header.KeyID == "" || len(header.Critical) != 0 || !decodePart(parts[1], &c) {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURL, nil)
	if err != nil {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	var set keySet
	if err := readJSON(client, req, &set); err != nil {
		return modelaccounts.VerifiedIdentity{}, errIdentityUnavailable
	}
	key := publicKey(set, header.KeyID)
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if key == nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	now := time.Now().Unix()
	if c.Issuer != issuer || c.Subject == "" || c.Expiry <= now || c.NotBefore > now || c.Nonce != nonce || !validAudience(c.Audience, c.AuthorizedParty, clientID) {
		return modelaccounts.VerifiedIdentity{}, errIdentity
	}
	id := modelaccounts.VerifiedIdentity{Issuer: c.Issuer, Subject: c.Subject, ClientID: clientID}
	if c.EmailVerified {
		id.Email = c.Email
	}
	return id, nil
}
