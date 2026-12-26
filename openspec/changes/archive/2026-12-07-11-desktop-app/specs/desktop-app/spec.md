# desktop-app

## ADDED Requirements

### Requirement: The shell is a client that launches the product

The repository SHALL provide `desktop/` — module `zbot/desktop`, binary
`karta` — a native window whose only job is to run the product binary
(`agent-jk`, resolved beside the shell's own executable, overridable with
`-daemon PATH`) with `-home <home>`, show the UI the product serves, and take
the product down with the window. The shell's production closure under
`zbot/` SHALL name only `zbot/daemon/apiclient` (the generated client) and
itself; nothing in the tree SHALL import `zbot/desktop`.

#### Scenario: The boundary holds both ways

- **WHEN** `task gates` runs
- **THEN** rule 6.5 passes for `desktop/`, a planted `zbot/shard/...` import
  under `desktop/` fails by name, and a planted `zbot/desktop` import
  anywhere else fails by name

#### Scenario: The product is launched, not linked

- **WHEN** `karta` starts and the product is up
- **THEN** exactly one `agent-jk` child process exists for it (none before
  the window is up, none once it has failed or closed), started with the
  shell's `-home`, and the shell's own process imports no package of the
  product

### Requirement: Readiness is the contract's, then the window shows the product

The shell SHALL poll `GET /healthz` through the generated client until the
product answers 200 (default deadline 90 s, `-timeout`), and only then SHALL
the webview navigate to the product's address. Until then the window SHALL
show an inline "Starting Karta" page; on failure it SHALL show an inline page
naming the binary, the deadline and the product's last output lines.

#### Scenario: The real product, headless

- **WHEN** the sidecar starts the real `agent-jk` (built with its UI) in a
  throwaway home (`KARTA_DESKTOP_CONFORMANCE=1`, inside `task test:desktop`)
- **THEN** readiness resolves to the product's address, `GET /` serves the
  embedded shell's HTML, and `Stop` returns only after the product has
  exited and the port is closed

#### Scenario: A product that never becomes ready

- **WHEN** the started binary never answers `/healthz` within the deadline
- **THEN** the sidecar stops it and returns an error naming the binary, the
  deadline and the last output lines

### Requirement: Shutdown is owned

Closing the window, or `SIGINT`/`SIGTERM` to the shell, SHALL stop the
product: `SIGTERM`, a wait of up to 10 s, then `SIGKILL` (on Windows, where
there is no SIGTERM, the product is killed outright). `Stop` SHALL return
after the child has been reaped — or, if a kill fails, with an error naming
the surviving pid rather than hanging.

#### Scenario: Stop reaps

- **WHEN** `sidecar.Stop` is called on a running product
- **THEN** it returns after the child's `Wait`, the child is gone, and a
  second `Stop` is a no-op

### Requirement: The shell builds with the tree and is checked with the tree

`task build:desktop` SHALL produce `desktop/bin/karta` and the product beside
it (`desktop/bin/agent-jk`); `task test:desktop` SHALL run the sidecar's tests
(`-tags nogui`) and the env-gated real-product run; `task lint:desktop` SHALL
lint the GUI code with the Linux tag. `task verify` SHALL run all three.

#### Scenario: Builds and checks

- **WHEN** `task build:desktop && task test:desktop && task lint:desktop` run
- **THEN** `desktop/bin/karta -h` exits 0 and prints the flags, the tests
  pass, the lint reports zero findings

### Requirement: Thin, and recorded as landed

The shell SHALL have no UI of its own beyond the two inline pages, no tray,
no updater, no packaging. The root `AGENTS.md` SHALL mark `desktop/` landed
with its real tasks in Verification; the README SHALL show the window as a way
to run the product.

#### Scenario: No scope creep

- **WHEN** the shell's non-test Go is read
- **THEN** it imports Wails, the generated client and the standard library
  only, and its size stays under the 500-LOC file budget
