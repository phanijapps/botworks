# dev-workspace

## MODIFIED Requirements

### Requirement: One-tree buildable workspace

The repository SHALL provide a `go.work` workspace (Go 1.26+ toolchain) linking the `zh/`, `shards/*`, `daemon/` and `agent-jk/` modules (and the vendored `third_party/go-ladybug` once `task setup:alaya` has run), and `go build ./...` SHALL succeed from every module directory with no donor module present. The window (`desktop/`) SHALL build standalone like every binary and SHALL NOT be a workspace member: its Wails v3.1.0 dependency graph, merged into the workspace, selects a `charmbracelet/x/ansi` → `clipperhouse/displaywidth` pair that does not type-check on the project toolchain, and that broke the cross-module deadcode run for every other module the day it joined (11, measured). `go.work` records the reason beside its `use` list.

#### Scenario: Clean checkout builds

- **WHEN** a clean checkout is opened, `task setup:alaya` has vendored the driver, and `go build ./...` runs from `zh/`, each `shards/*`, `daemon/`, `agent-jk/`, and from `desktop/` with `GOWORK=off` (the go command refuses a module outside the workspace otherwise)
- **THEN** every build succeeds; `zh/` resolves only stdlib; `desktop/` resolves its replaces standalone (`GOWORK=off`, `-tags gtk3` on Linux)

#### Scenario: Every module is a workspace member, and no donor is

- **WHEN** the workspace is inspected
- **THEN** `go.work` lists each of them as a `use` directive except the window (the recorded exception above), no nonexistent module directories, and no `backend/`
