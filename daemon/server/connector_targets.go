package server

import (
	"context"
	"slices"

	"zbot/daemon/connectorworker"
	"zbot/zh/domain"
)

// ConnectorTargets adapts normal research session authority for connector intake.
func (s *Server) ConnectorTargets() connectorworker.TargetPolicy {
	return connectorworker.TargetPolicy{
		ResolveResume: func(ctx context.Context, ref string) (string, string, bool) {
			if s.reg == nil || s.wards == nil {
				return "", "", false
			}
			agent, err := s.reg.Snapshot().RootAgent(ref, "")
			if err != nil || agent.RegistrationID == "" || agent.Ward == "" ||
				(agent.Tools != nil && !slices.Contains(agent.Tools, "karta_connector_action")) {
				return "", "", false
			}
			var location *domain.WardLocation
			if registry, ok := s.wards.(interface {
				RegisteredWardLocation(string) *domain.WardLocation
			}); ok {
				location = registry.RegisteredWardLocation(agent.Ward)
			} else if ward, err := s.wards.Detail(ctx, agent.Ward); err == nil {
				location = ward.Info.Location
			}
			if location == nil || location.Orphaned || location.ID == "" {
				return "", "", false
			}
			local, err := s.wards.LocalOnlyWard(agent.Ward)
			return agent.RegistrationID, location.ID, err == nil && !local
		},
		Resolve: func(ctx context.Context, ref string) (string, string, bool) {
			if s.reg == nil {
				return "", "", false
			}
			agent, err := s.reg.Snapshot().RootAgent(ref, "")
			if err != nil || s.checkWardAssignment(ctx, agent.Ward) != nil {
				return "", "", false
			}
			return agent.Name, agent.Ward, true
		},
		CheckSession: func(_ context.Context, id, agent, ward string) (bool, error) {
			sess, err := s.db.Session(id)
			if err != nil || sess == nil {
				return err == nil, err
			}
			return matchesConnectorSession(sess, agent, ward), nil
		},
	}
}
