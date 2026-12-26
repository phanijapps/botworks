# Spec Delta

## MODIFIED Requirements

### Requirement: Live provider list and connection test

Providers SHALL load the configured provider list from the daemon's provider endpoint and display each provider's name, connection type, base URL, credential status, and source (daemon-managed or `config.yaml`). Daemon-managed providers SHALL offer edit and delete (delete with confirmation); config.yaml providers SHALL be read-only with a hint to edit the file. The connection test SHALL request the provider's models through the daemon and display the discovered identifiers or the typed failure with recoverable guidance. Each model a connection test or refresh lists SHALL be labelled with its effective window and its source (`reported by Ollama`, `your model_limits.yaml`, `models.dev`, `limits table`, `the smallest the catalog publishes — pin it in model_limits.yaml`, or `128k fallback`), taken from the per-provider list. The section SHALL show the model-metadata snapshot's provenance and staleness, and offer Refresh catalog only when a catalog URL is configured, reporting the outcome; opening the section SHALL never request a refresh. When the daemon is unreachable, it SHALL show an explicit daemon-connection state, not fixture data.

#### Scenario: Inspect a configured provider
- **WHEN** the user opens Providers with the daemon running and providers configured
- **THEN** each provider's name, type, base URL, credential status, and source are displayed from daemon data
- **AND** no secret value is shown or requested

#### Scenario: Test connection lists models
- **WHEN** the user runs the connection test for a reachable provider
- **THEN** the discovered model identifiers are displayed

#### Scenario: Test connection reports a typed failure
- **WHEN** the tested provider is unreachable, rejects credentials, returns a malformed response, or its keyring credential cannot be resolved
- **THEN** the matching failure is displayed with guidance that does not suggest a secret was wrong when it was not

#### Scenario: Daemon unreachable
- **WHEN** Settings opens with no daemon reachable
- **THEN** the Providers section shows a daemon-connection state and no fixture providers

#### Scenario: Snapshot provenance is shown
- **WHEN** the user opens Providers
- **THEN** the model-metadata snapshot's source, fetch time, counts and origin are displayed, with a stale marker when its last check is older than thirty days

#### Scenario: Refresh is a click, never automatic
- **WHEN** the user opens Providers, leaves it open, or runs a connection test
- **THEN** no snapshot refresh is requested; when the user activates Refresh catalog, exactly one request is made and its outcome is displayed

#### Scenario: A conservative window is labelled as such
- **WHEN** a listed model's window source is `catalog-min`, `file`, or `fallback`
- **THEN** its label reads as the smallest the catalog publishes for the model with a hint to pin it in `model_limits.yaml`, as the operator's `model_limits.yaml`, or as the 128k fallback — never "32k"

#### Scenario: Refresh is absent when disabled
- **WHEN** no catalog URL is configured
- **THEN** no refresh control is shown and the bundled snapshot's provenance is displayed
