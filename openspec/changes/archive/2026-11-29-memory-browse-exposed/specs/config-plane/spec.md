## MODIFIED Requirements

### Requirement: Server address is loopback only

The daemon SHALL default `server.address` to the loopback and SHALL treat a wider bind — a wildcard (`0.0.0.0`, `::`, `:port`'s empty host) or a non-loopback IP — as an explicit operator opt-in, logged with the file and the address; a hostname other than `localhost` is a startup error (memory-browse-exposed: the code always accepted the opt-in; the spec claimed otherwise).

#### Scenario: Wildcard address rejected

- **WHEN** `config.yaml` sets `server.address` to `0.0.0.0:8787` or a non-loopback host
- **THEN** loading fails with an error naming the file and the address

#### Scenario: Loopback addresses accepted

- **WHEN** `server.address` is `127.0.0.1:8787`, `[::1]:8787`, or `localhost:8787`
- **THEN** loading succeeds
