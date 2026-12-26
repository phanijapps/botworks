package registry

import (
	"errors"
	"fmt"
)

// ErrAgentAssignment identifies an ineligible conversation owner.
var ErrAgentAssignment = errors.New("invalid agent assignment")

// AgentType distinguishes conversation owners from delegated workers.
type AgentType string

// User-configurable agent types.
const (
	AgentWard      AgentType = "ward"
	AgentCompanion AgentType = "companion"
)

// EffectiveType gives older definitions their delegation-only role.
func (a AgentSpec) EffectiveType() AgentType {
	if a.Type == "" {
		return AgentCompanion
	}
	return a.Type
}

// RootAgent checks an explicit assignment without changing the session's ward.
func (s Snapshot) RootAgent(name, ward string) (AgentSpec, error) {
	a, ok := s.Agents[name]
	if !ok || IsSystemAgent(name) || a.EffectiveType() != AgentWard {
		return AgentSpec{}, fmt.Errorf("%w: %q cannot lead a session; choose a ward agent", ErrAgentAssignment, name)
	}
	if ward != "" && a.Ward != ward {
		return AgentSpec{}, fmt.Errorf("%w: agent %q belongs to ward %q, not %q", ErrAgentAssignment, name, a.Ward, ward)
	}
	return a, nil
}

// DefaultWardAgent resolves a configured default or returns an empty spec.
func (s Snapshot) DefaultWardAgent(ward string) (AgentSpec, error) {
	var found AgentSpec
	for _, a := range s.Agents {
		if a.Ward != ward || !a.WardDefault || a.EffectiveType() != AgentWard || IsSystemAgent(a.Name) {
			continue
		}
		if found.Name != "" {
			return AgentSpec{}, fmt.Errorf("%w: ward %q has multiple default agents", ErrAgentAssignment, ward)
		}
		found = a
	}
	return found, nil
}

func (s Snapshot) checkAgentDefault(next AgentSpec) error {
	if next.WardDefault {
		for _, a := range s.Agents {
			if a.Name != next.Name && a.Ward == next.Ward && a.WardDefault && !IsSystemAgent(a.Name) {
				return mutationErr(ErrInvalidManifest, "ward %q already has a default agent", next.Ward)
			}
		}
	}
	return nil
}
