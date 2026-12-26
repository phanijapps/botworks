package connectorworker

import (
	"crypto/ed25519"
	"encoding/base64"
	"strconv"
)

func providerEvidenceKey(encoded string) ed25519.PublicKey {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(raw)
}

func evidenceValid(job replyJob, disposition, receipt, evidence string) bool {
	key := providerEvidenceKey(job.evidenceKey)
	if key == nil {
		return false
	}
	signature, err := base64.RawURLEncoding.Strict().DecodeString(evidence)
	if err != nil {
		return false
	}
	// This binds evidence to the original execution attempt. A reconciliation
	// lease has a distinct number and can never authorize another send.
	message := []byte("karta-synthetic-reply-v1\n" + job.ID + "\n" + strconv.Itoa(job.executionAttempt) + "\n" + disposition + "\n" + receipt)
	return ed25519.Verify(key, message, signature)
}
