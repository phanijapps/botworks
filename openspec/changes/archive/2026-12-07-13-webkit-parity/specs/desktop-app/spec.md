# desktop-app

## MODIFIED Requirements

### Requirement: The shell builds with the tree and is checked with the tree

`task build:desktop` SHALL produce `desktop/bin/karta` and the product beside
it (`desktop/bin/agent-jk`); `task test:desktop` SHALL run the sidecar's tests
(`-tags nogui`), the env-gated real-product run, and the parity test against
the real webview engine wherever a display or `Xvfb` exists (saying so where
neither does); `task lint:desktop` SHALL lint the GUI and the parity code
with their tags. `task verify` SHALL run all three.

#### Scenario: Builds and checks

- **WHEN** `task build:desktop && task test:desktop && task lint:desktop` run
- **THEN** `desktop/bin/karta -h` exits 0 and prints the flags, the tests
  pass, the lint reports zero findings

## ADDED Requirements

### Requirement: The window's engine is tested

The tree SHALL hold a parity test that drives the engine the window runs
(WebKitGTK through the system `webkit2gtk-4.1`), not a stand-in: it SHALL open
the real product's UI, trigger the removal dialog and assert the shape and
the focus ring the design intends. The test SHALL be able to fail: a planted
regression SHALL be seen by it. It SHALL run on a machine with a display or
`Xvfb` and skip, saying so, elsewhere; an acceptance that needs it SHALL be
able to insist.

#### Scenario: The real engine, on a framebuffer

- **WHEN** `KARTA_WEBKIT_REQUIRED=1` and `TestWindowParity` runs on a machine
  with `Xvfb`
- **THEN** the real product is started through the sidecar, the UI is opened
  in WebKitGTK, the removal dialog measures under 400 px tall and centered,
  and the default button carries the focus ring

#### Scenario: The check can fail

- **WHEN** `KARTA_PARITY_PLANT=1` runs the same test
- **THEN** the dialog is stretched on purpose and the test asserts it sees a
  tall dialog — failing if the regression would go unnoticed

### Requirement: The window opens maximized

The window SHALL open maximized — the product's layout matches a maximized
browser tab's on first run — with its minimum size staying 1024×700 for
when the operator un-maximizes. Remembering the size across runs is out of
scope (the preferences document's write-order protocol makes it its own
change).

#### Scenario: First run

- **WHEN** `karta` starts and the product comes up
- **THEN** the window is maximized on the screen it opened on, and the
  product's responsive layout is the one a maximized tab shows
