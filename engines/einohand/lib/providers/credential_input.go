// The API's credential input (create and edit): what each kind may
// carry, and how it lands on a provider. Split from store.go for the
// 500-LOC budget; behaviour unchanged.

package providers

import (
	"errors"
	"fmt"
)

// On create, keyring requires a one-shot key; on edit, a keyless keyring
// object means "retain the stored key".
func validateCredentialInput(c *CredentialInput, isCreate bool) error {
	if c == nil {
		return nil
	}
	switch c.Kind {
	case CredentialNone:
		if c.EnvName != "" || c.Key != "" {
			return errors.New("providers: credential kind none takes no fields")
		}
	case CredentialEnv:
		if c.EnvName == "" || c.Key != "" {
			return errors.New("providers: credential kind env requires env_name only")
		}
		if !validEnvName(c.EnvName) {
			return fmt.Errorf("providers: credential env_name %q must be an environment variable name (letters, digits, underscores; at most 128 characters)", c.EnvName)
		}
	case CredentialKeyring:
		if c.Key == "" && isCreate {
			return errors.New("providers: credential kind keyring requires the one-shot key on create (on edit it retains the stored key)")
		}
		if c.EnvName != "" {
			return errors.New("providers: credential kind keyring takes no env_name")
		}
	default:
		return fmt.Errorf("providers: unknown credential kind %q", c.Kind)
	}
	return nil
}

// applyCredential mutates entry per the input; nil input keeps everything.
func applyCredential(entry *Provider, c *CredentialInput) {
	if c == nil {
		return
	}
	entry.APIKeyEnv = ""
	entry.UseKeyring = false
	switch c.Kind {
	case CredentialEnv:
		entry.APIKeyEnv = c.EnvName
	case CredentialKeyring:
		entry.UseKeyring = true
	}
}
