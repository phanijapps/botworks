# cli

## MODIFIED Requirements

### Requirement: Client conformance is a test, not a hope
A conformance manifest beside the contract SHALL list every cross-client behavior with an id and the clients that exercise it. The Go conformance suite SHALL run every scenario through the generated client against a real daemon in a throwaway home when `ZBOT_CONFORMANCE=1` is set, and `task verify` SHALL run it. Known parity gaps SHALL be listed in the manifest with the proposed contract fix.

#### Scenario: Every scenario passes through the Go client
- **WHEN** `ZBOT_CONFORMANCE=1 go test ./apiconformance/` runs in `daemon/` (`task test:conformance`)
- **THEN** a fresh daemon is built and started in a temporary home with a temporary ward vault, a temporary cache and a free loopback port, every scenario passes against it, and the daemon is stopped afterwards
- **AND** when the run is not requested the suite skips before building anything

#### Scenario: A gap is recorded, not hidden
- **WHEN** the web client derives something a second client would have to copy
- **THEN** the manifest's `gaps` list names it with the proposed contract fix, and no client copies it silently

#### Scenario: The suite never touches the operator's home
- **WHEN** the suite runs on a developer's machine
- **THEN** nothing under the operator's `~/.zbot` or Documents is written, and the daemon's default vault root is not created when it did not exist

### Requirement: The CLI is contract-only
`zbot` SHALL reach the daemon only through the generated client and the daemon's HTTP/SSE contract, never by opening the daemon's state under its home (the one exception: the daemon log `daemon start` itself redirects, read only to report a failed start), and SHALL take the daemon's address from `--address`, else `ZBOT_ADDRESS`, else the daemon's documented default bind. Commands that ask the daemon print the contract's answers — no derivation.

#### Scenario: Address resolution
- **WHEN** `zbot health` is run with `--address http://127.0.0.1:9000`, or with `ZBOT_ADDRESS` set and no flag, or with neither
- **THEN** the daemon at that address is asked, in that precedence, and the answer is printed as the contract reports it (the fallback is a constant in `zbot`, never read from the contract or the daemon's configuration)

#### Scenario: A bypass cannot land
- **WHEN** a change makes `cmd/zbot` import a package of the daemon other than the generated client (its subtree) or the conformance suite (tests only)
- **THEN** `task gates` fails under rule 5.5b

### Requirement: The TUI observes and steers
`zbot tui` SHALL be an interactive terminal program over the same contract as the other clients: a session list, the selected session's live thread, and a composer. It SHALL be operable with the keyboard alone and SHALL quit cleanly.

#### Scenario: List and select
- **WHEN** `zbot tui` starts against a daemon
- **THEN** it lists the sessions grouped as the web sidebar groups them, and selecting one opens its thread

#### Scenario: The thread replays, then goes live
- **WHEN** a session with history is selected
- **THEN** its recorded events render first, the replay boundary is marked once, and live events render as they arrive — a frame that arrives twice around the boundary renders once

#### Scenario: The composer streams the answer
- **WHEN** the user types a message and presses Enter in the composer
- **THEN** the message is sent through the streaming endpoint, the assistant's answer streams into the thread, and a typed failure renders inline

#### Scenario: Keyboard only
- **WHEN** the program is used without a mouse
- **THEN** every action is reachable by key, the focused pane is visible, and `q` quits cleanly

#### Scenario: The contract-only rule holds
- **WHEN** a change makes the TUI import a package of the daemon other than the generated client (its subtree)
- **THEN** `task gates` fails under rule 5.5b
