# api-contract

## ADDED Requirements

### Requirement: Shutdown endpoint
The daemon SHALL expose `POST /api/admin/shutdown`, answering `202` with `{"status":"stopping"}` and then stopping the way SIGTERM does (the listener closes at once; in-flight requests drain within the shutdown grace). It SHALL require a JSON content type and refuse a foreign Origin, SHALL require `server.api_token` as a bearer when one is set (401), and on an exposed bind SHALL refuse until a token is set (403 `token_required`) — never an unauthenticated remote stop.

#### Scenario: Stop through the contract
- **WHEN** a client posts the shutdown with a JSON content type to a loopback daemon that sets no token
- **THEN** it receives 202 `stopping`, the stop callback fires, and the daemon's health stops answering

#### Scenario: The token guards it
- **WHEN** the daemon sets `server.api_token` and the shutdown arrives without it, or with a wrong one
- **THEN** the daemon answers 401, the callback does not fire, and the daemon keeps running

#### Scenario: An exposed bind never stops unauthenticated
- **WHEN** the daemon is bound to a non-loopback address with no token set and the shutdown arrives
- **THEN** the daemon answers 403 `token_required`, the callback does not fire, and the daemon keeps running

#### Scenario: A cross-site post cannot stop it
- **WHEN** the shutdown arrives with a foreign `Origin` header, or with a non-JSON content type
- **THEN** the mutation guard answers 403 or 415 before the handler and the stop callback does not fire
