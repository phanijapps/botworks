# cli

## MODIFIED Requirements

### Requirement: Daemon lifecycle
`zbot daemon start` SHALL run `zbotd` as a separate process — detached by default on POSIX, attached with `--foreground` — reading none of its state. With `--home`, every home-derived path the daemon uses SHALL resolve under that directory; without it nothing is set. It SHALL refuse an address that already answers, report readiness by polling health there, print the pid, and leave a slow daemon running on timeout. `zbot daemon stop` SHALL stop it through the contract, bounded by `--timeout`.

#### Scenario: Start detached, then status
- **WHEN** `zbot daemon start` runs with a home whose configuration binds a free loopback address, and no daemon is listening there
- **THEN** the command returns once the daemon answers its health, prints the pid and the address, and a following `zbot daemon status --address <that address>` reports it healthy

#### Scenario: Start foreground
- **WHEN** `zbot daemon start --foreground` runs
- **THEN** the daemon runs attached to the terminal until it is interrupted, and the interruption is the daemon's graceful shutdown signal

#### Scenario: A fresh home starts
- **WHEN** `zbot daemon start --home <an empty directory>` runs on a machine where the daemon's setup step has been done
- **THEN** the daemon bootstraps its own configuration there and listens on its documented default bind

#### Scenario: The home reaches every file
- **WHEN** `zbot daemon start --home <dir>` runs and the daemon later writes a file under its home
- **THEN** every such file lands under `<dir>` — preferences and distillation included — and none lands under the home the daemon would have resolved on its own

#### Scenario: Stop
- **WHEN** `zbot daemon stop` runs against a daemon that answers its health
- **THEN** the daemon acknowledges, stops answering within the timeout, and the command exits 0 saying it is no longer answering

#### Scenario: The token guards the stop
- **WHEN** the daemon sets an API token and the stop arrives without it, or with a wrong one
- **THEN** the command exits 1 with the token hint

#### Scenario: A daemon already answers at the address
- **WHEN** `zbot daemon start` runs and something already answers health at the expected address
- **THEN** the command refuses to start a second daemon, says so, and exits 1

#### Scenario: The daemon exits before it answers
- **WHEN** the started daemon exits before answering health
- **THEN** the command reports that it exited and with which status, shows what it appended to the log, and exits 1

#### Scenario: The daemon does not answer in time
- **WHEN** the daemon has not answered its health within the timeout and is still running
- **THEN** the command prints what the daemon appended to the log, says that the process is still running with its pid, and exits 1 without killing it
