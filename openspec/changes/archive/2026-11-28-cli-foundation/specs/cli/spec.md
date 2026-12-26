# cli

## Purpose

The terminal client `zbot`: a contract-only view of the daemon — observe sessions and their live events, manage the daemon process — that behaves exactly like the web and desktop clients because it passes the same conformance scenarios through the same generated client.

## ADDED Requirements

### Requirement: The CLI is contract-only
`zbot` SHALL reach the daemon only through the generated client and the daemon's HTTP/SSE contract, never by opening a file under the daemon's home, and SHALL take the daemon's address from `--address`, else `ZBOT_ADDRESS`, else the daemon's documented default bind. Output SHALL be formatting of the contract's answers — no client-side derivation.

#### Scenario: Address resolution
- **WHEN** `zbot health` is run with `--address http://127.0.0.1:9000`, or with `ZBOT_ADDRESS` set and no flag, or with neither
- **THEN** the daemon at that address is asked, in that precedence, and the answer is printed as the contract reports it (the fallback is a constant in `zbot`, never read from the contract or the daemon's configuration)

#### Scenario: A bypass cannot land
- **WHEN** a change makes `cmd/zbot` import a package of the backend module other than the generated client (its subtree) or the conformance suite (tests only)
- **THEN** `task gates:backend` fails under rule 5.5b

### Requirement: Observe commands
`zbot health`, `zbot sessions list`, `zbot sessions show <id>`, `zbot wards list` and `zbot prefs get` SHALL print the contract's answers for those endpoints; `zbot sessions show` SHALL print the session state and the transcript's last page. `zbot sessions watch <id>` SHALL print one line per streamed event in arrival order — the replayed events first, then the live ones — until the stream ends or the user interrupts.

#### Scenario: Health
- **WHEN** the daemon is running
- **THEN** `zbot health` prints its service, status and version and exits 0

#### Scenario: Sessions list and show
- **WHEN** `zbot sessions list` runs
- **THEN** one line per session shows id, type, ward, status and title as the daemon reports them
- **AND** `zbot sessions show <id>` prints that session's state (status, executions, intent analysis when present) and its last transcript page

#### Scenario: Watch replays then live
- **WHEN** `zbot sessions watch <id>` runs for a session with a recorded history and a live run
- **THEN** the recorded events print first, then each live event as it arrives, and the command keeps running until the stream ends or it is interrupted

#### Scenario: Preferences print the stored document
- **WHEN** `zbot prefs get` runs
- **THEN** it prints the stored layout and appearance and the reserved epoch as the contract returns them, and saves nothing

#### Scenario: A daemon error is the command's error
- **WHEN** an endpoint answers a contract `Error`
- **THEN** the command prints its code and message and exits 1

### Requirement: Client conformance is a test, not a hope
A conformance manifest beside the contract SHALL list every cross-client behavior with an id and the clients that exercise it. The Go conformance suite SHALL run every scenario through the generated client against a real daemon in a throwaway home when `ZBOT_CONFORMANCE=1` is set, and `task verify` SHALL run it. Known parity gaps SHALL be listed in the manifest with the proposed contract fix.

#### Scenario: Every scenario passes through the Go client
- **WHEN** `ZBOT_CONFORMANCE=1 go test ./internal/apiconformance/` runs
- **THEN** a fresh daemon is built and started in a temporary home with a temporary ward vault, a temporary cache and a free loopback port, every scenario passes against it, and the daemon is stopped afterwards
- **AND** when the run is not requested the suite skips before building anything

#### Scenario: A gap is recorded, not hidden
- **WHEN** the web client derives something a second client would have to copy
- **THEN** the manifest's `gaps` list names it with the proposed contract fix, and no client copies it silently

#### Scenario: The suite never touches the operator's home
- **WHEN** the suite runs on a developer's machine
- **THEN** nothing under the operator's `~/.zbot` or Documents is written, and the daemon's default vault root is not created when it did not exist

### Requirement: Coverage is two-sided
Every manifest id SHALL have a Go scenario; every id that lists the web client SHALL be tagged `@scenario:<id>` in at least one Playwright test title, and every such tag SHALL name a manifest id — enforced by tests on both sides.

#### Scenario: An id without coverage fails the build
- **WHEN** an id is added to the manifest without a Go scenario, or a web id without a `@scenario:` tag in any Playwright title, or a tag names no manifest id
- **THEN** the Go suite or the frontend unit tests fail, naming the id
