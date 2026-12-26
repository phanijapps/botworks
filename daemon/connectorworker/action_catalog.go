package connectorworker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"

	"github.com/santhosh-tekuri/jsonschema/v6"

	api "zbot/daemon/server/apigen/worker"
)

const (
	maxActions     = 32
	maxActionBytes = 4096
)

type actionDefinition struct {
	Operation   api.ConnectorWorkerActionVersion `json:"operation"`
	Effect      string                           `json:"effect"`
	Input       json.RawMessage                  `json:"input_schema"`
	Result      json.RawMessage                  `json:"result_schema"`
	InputBytes  int                              `json:"input_bytes"`
	ResultBytes int                              `json:"result_bytes"`
}

type actionGrant struct {
	Operation api.ConnectorWorkerActionVersion `json:"operation"`
	Agent     string                           `json:"agent"`
	Scope     string                           `json:"scope"`
	Revision  int                              `json:"revision"`
}

type localSchemaLoader struct{}

func (localSchemaLoader) Load(string) (any, error) {
	return nil, errors.New("external connector schemas are unavailable")
}

func compileActionSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	if len(raw) > 8192 || !actionObject(raw) {
		return nil, errInvalidJSON
	}
	body, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(localSchemaLoader{})
	compiler.AssertFormat()
	const location = "https://karta.invalid/connector-action.json"
	if err := compiler.AddResource(location, body); err != nil {
		return nil, err
	}
	return compiler.Compile(location)
}

func actionObject(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && raw[0] == '{' && checkDocument(raw, true) == nil && validUnicodeEscapes(raw)
}

func canonicalActionData(raw json.RawMessage, schema json.RawMessage, limit int) (json.RawMessage, bool) {
	if len(raw) > limit || !actionObject(raw) {
		return nil, false
	}
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	validator, err := compileActionSchema(schema)
	if err != nil || validator.Validate(value) != nil {
		return nil, false
	}
	canonical, err := json.Marshal(value)
	return canonical, err == nil && len(canonical) <= limit
}

func validActionVersion(v api.ConnectorWorkerActionVersion) bool {
	return identifier.MatchString(v.Name) && positive(v.Version)
}

func validActionDefinitions(actions []actionDefinition) bool {
	if len(actions) > maxActions {
		return false
	}
	versions := make(map[api.ConnectorWorkerActionVersion]bool, len(actions))
	for i, action := range actions {
		if !validActionVersion(action.Operation) || versions[action.Operation] ||
			(action.Effect != "read" && action.Effect != "write") ||
			action.InputBytes < 1 || action.InputBytes > maxActionBytes ||
			action.ResultBytes < 1 || action.ResultBytes > maxActionBytes {
			return false
		}
		input, inputOK := canonicalSchema(action.Input)
		result, resultOK := canonicalSchema(action.Result)
		if !inputOK || !resultOK {
			return false
		}
		actions[i].Input, actions[i].Result = input, result
		versions[action.Operation] = true
	}
	return true
}

func validActionGrants(conn connection, def definition) bool {
	if conn.Grants.Actions != nil || len(conn.ActionGrants) > 128 ||
		slices.Contains(conn.Grants.JobKinds, api.Action) != (len(conn.ActionGrants) > 0) {
		return false
	}
	type identity struct {
		operation    api.ConnectorWorkerActionVersion
		agent, scope string
	}
	seen := make(map[identity]bool)
	for _, grant := range conn.ActionGrants {
		key := identity{grant.Operation, grant.Agent, grant.Scope}
		if !identifier.MatchString(grant.Agent) || !identifier.MatchString(grant.Scope) || !positive(grant.Revision) ||
			seen[key] || !slices.ContainsFunc(def.Actions, func(a actionDefinition) bool { return a.Operation == grant.Operation }) {
			return false
		}
		seen[key] = true
	}
	return true
}

func connectionCapabilities(current *snapshot, id string) api.ConnectorWorkerCapabilities {
	record := current.Connections[id]
	grants := record.Grants
	if !slices.Contains(grants.JobKinds, api.Action) {
		return grants
	}
	var allowed []api.ConnectorWorkerActionVersion
	for _, def := range current.Definitions[current.Apps[record.App].Definition].Actions {
		if def.Effect == "read" && slices.ContainsFunc(record.ActionGrants, func(g actionGrant) bool { return g.Operation == def.Operation }) {
			allowed = append(allowed, def.Operation)
		}
	}
	if len(allowed) > 0 {
		grants.Actions = &allowed
	}
	return grants
}

func hasAction(c api.ConnectorWorkerCapabilities, action api.ConnectorWorkerActionVersion) bool {
	return c.Actions != nil && slices.Contains(*c.Actions, action)
}

type registeredActionVersion struct {
	definition, name, digest string
	version                  int
}

func (s *service) pinActionCatalog(ctx context.Context, raw *snapshot) error {
	var versions []registeredActionVersion
	for id, def := range raw.Definitions {
		for _, action := range def.Actions {
			versions = append(versions, registeredActionVersion{id, action.Operation.Name, digestReport(action), action.Operation.Version})
		}
	}
	if len(versions) == 0 {
		return nil
	}
	store, ok := s.intake.ledger.(interface {
		pinActionVersions(context.Context, []registeredActionVersion) error
	})
	if !ok {
		return errRegistration
	}
	return store.pinActionVersions(ctx, versions)
}

func canonicalSchema(raw json.RawMessage) (json.RawMessage, bool) {
	if _, err := compileActionSchema(raw); err != nil {
		return nil, false
	}
	body, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, false
	}
	canonical, err := json.Marshal(body)
	return canonical, err == nil
}
