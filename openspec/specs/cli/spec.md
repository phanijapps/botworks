# cli Specification

## Purpose

The terminal client `zbot`: a contract-only view of the daemon — observe sessions and their live events, manage the daemon process — that behaves exactly like the web and desktop clients because it passes the same conformance scenarios through the same generated client.

## Requirements

### Requirement: The CLI is contract-only
`zbot` SHALL reach the daemon only through the generated client and the daemon's HTTP/SSE contract, never by opening the daemon's state under its home (the one exception: the daemon log `daemon start` itself redirects, read only to report a failed start), and SHALL take the daemon's address from `--address`, else `ZBOT_ADDRESS`, else the daemon's documented default bind. Commands that ask the daemon print the contract's answers — no derivation.

#### Scenario: Address resolution
- **WHEN** `zbot health` is run with `--address http://127.0.0.1:9000`, or with `ZBOT_ADDRESS` set and no flag, or with neither
- **THEN** the daemon at that address is asked, in that precedence, and the answer is printed as the contract reports it (the fallback is a constant in `zbot`, never read from the contract or the daemon's configuration)

#### Scenario: A bypass cannot land
- **WHEN** a change makes `cmd/zbot` import a package of the daemon other than the generated client (its subtree) or the conformance suite (tests only)
- **THEN** `task gates` fails under rule 5.5b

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
- **WHEN** `ZBOT_CONFORMANCE=1 go test ./apiconformance/` runs in `daemon/` (`task test:conformance`)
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

### Requirement: Daemon setup runs the daemon binary

`zbot daemon setup [--home <dir>]` SHALL run `zbotd --setup` as an attached child with `daemon start`'s spec — `--home`, `ZBOT_HOME`, `GO_TOKENIZER` under that home — stream its output, and exit with its status. The CLI itself SHALL NOT perform the setup (it stays contract-only: no model, no runtime, no home-derived file is touched by the CLI process).

#### Scenario: Setup runs the daemon binary
- **WHEN** `zbot daemon setup --home <dir>` runs
- **THEN** `zbotd --setup --home <dir>` runs attached with `ZBOT_HOME`/`GO_TOKENIZER` set under that home, its output streams through, and the command exits with the child's status

### Requirement: Daemon setup provisions semantic recall once

`zbotd --setup [--home <dir>]` SHALL fetch, once under the home, the ONNX Runtime library and the configured embedding model from digest-pinned sources (removing an incomplete artifact first), verify every digest, smoke-embed through the staged copy, and print the paths and sizes; it exits 1 with the cause on failure. The running daemon SHALL never perform these downloads.

#### Scenario: Setup once
- **WHEN** `zbot daemon setup` runs on a machine with network
- **THEN** the runtime and a complete model artifact are under the home, the command prints their paths and sizes, and a following daemon start reports the producer on

#### Scenario: A tampered download is refused
- **WHEN** a fetched file's digest does not match its pin
- **THEN** nothing lands in place, the command exits 1 naming the file, and the daemon keeps reporting the producer off

#### Scenario: Setup with a home
- **WHEN** `zbot daemon setup --home <dir>` runs
- **THEN** the artifact lands under `<dir>` and nowhere else

### Requirement: Daemon status reports the memory producer

`zbot daemon status` SHALL report the memory embeddings producer's state from health — on or off, the reason, and the pending count — and, when off, the command to run.

#### Scenario: Off
- **WHEN** the daemon's health reports the producer off
- **THEN** the status line names the reason and `zbot daemon setup`
