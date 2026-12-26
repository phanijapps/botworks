# Spec Delta

## MODIFIED Requirements

### Requirement: Providers resolve from configuration by unique name

The system SHALL resolve the provider list from `config.yaml` at daemon startup. Each provider SHALL carry a unique non-empty `name`, a supported `type`, and an OpenAI-compatible API-root `base_url`. A configured provider MAY declare `catalog`: the catalog vendor (in the model-metadata snapshot) its models qualify against first; the field SHALL be visible and editable through the provider API. A value the snapshot lacks SHALL be ignored with a warning — the provider loads unchanged, and its models qualify by address as if the declaration were absent. Providers SHALL be addressable by that name, and a name that is not configured SHALL be reported as a distinct unknown-provider error rather than a connection failure.

#### Scenario: Resolve a configured provider
- **WHEN** `config.yaml` declares a provider and the system looks it up by name
- **THEN** the provider's type and base URL resolve for use in discovery

#### Scenario: Unknown provider name
- **WHEN** a caller references a provider name that is not configured
- **THEN** the system reports an unknown-provider error distinct from any network or authentication failure

#### Scenario: An explicit catalog binding
- **WHEN** a configured provider declares `catalog` naming a catalog vendor the snapshot holds
- **THEN** its discovered models qualify against that vendor before any address-based match

#### Scenario: An unknown catalog binding is a warning
- **WHEN** a configured provider declares `catalog` naming a vendor the snapshot does not hold
- **THEN** the provider loads, its models qualify by address as if the declaration were absent, and the warning is reported
