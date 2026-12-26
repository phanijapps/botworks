# Proposal

## Why

The new tree boots, serves the contract, and binds wards — and has no
face. Karta's two clients, the terminal CLI and the web UI, still live in
the donor: `backend/cmd/zbot` (2.4k LOC, a contract-only Bubbletea/cobra
client) and `frontend/` (69 source files, Svelte 5, with its own
toolchain). This change moves both into the product and gives the
product binary its UI — the goal doc's "the full product, one binary, UI
inside." It is the last unit: after it, nothing the donor ships is
missing from the new tree except the donor itself.

## What Changes

- **`agent-jk/ui/`** — the Svelte project moved whole (`git mv frontend
  agent-jk/ui`: src, public, index.html, package.json, pnpm-lock, the
  vite/svelte/tsconfig/playwright configs, tests). `node_modules`/`dist`
  stay ignored, at the new path. The generated TS schema
  (`src/shared/api/schema.d.ts`) regenerates there; the drift gate
  hashes the new paths. `task check:frontend` and a new `task build:ui`
  run there.
- **The product serves the UI.** The daemon server gains `MountUI(fs.FS)`:
  a static handler for the SPA — `/assets/*` immutable-cached,
  `index.html` never cached, client-side routes falling back to it —
  mounted AFTER the API routes so any `/api/*` miss stays the API's JSON
  404 and never becomes `index.html`. `boot.Config.UI` carries it.
  Nothing in the donor served a UI (no embed, no static handler — the SPA
  ran on vite's dev server), so this is new behaviour, not a move.
- **The embed is behind a build tag.** `agent-jk/ui_embed.go`
  (`//go:build embedui`) holds `//go:embed all:ui/dist`; without the tag
  `embeddedUI()` is nil. A fresh checkout's `go test ./...` must compile
  without a UI build; the shipped binary is `task build:agent-jk` = build
  the UI, then `go build -tags embedui`. The conformance suite's product
  target builds untagged (no UI) — it tests the API, not the SPA.
- **`agent-jk/cmd/zbot/`** — the CLI moved whole (`git mv backend/cmd/zbot
  agent-jk/cmd/zbot`), its imports re-pointed at `daemon/apiclient` (+
  `sse`) and `daemon/apiconformance` (its conformance-driven tests). It
  is the product's client and stays **contract-only**: the generated
  client and nothing else under `zbot/`. The binary keeps its name
  (`zbot` — the constitution keeps the CLI name). `task build:cli`.
- **`frontend/` is removed from the top level** — the goal doc's "no
  top-level `frontend/`; it retires into `agent-jk/ui/`."

### Decision — API precedence over the SPA fallback

The SPA owns every path the API does not: `/`, `/sessions/…`,
`/settings/…` all serve `index.html`. But `/api/*` is the contract's:
an unknown API path answers the API's typed 404, never the app shell —
the CLI and the conformance suite read those statuses. The UI mount is
server code outside the generated glue, mounted last.

### Decision — the desktop shell is not in this change

`desktop/` (the Wails v3 wrapper) never landed in the donor; the goal doc
lists it as a future thin shell. With the UI embedded in the daemon, a
desktop shell is a webview pointed at it — a later, small change if
wanted at all.

### Decision — the clients MOVE out of the donor (recorded, 2026-12-05, reviewer P1)

The constitution calls the donor "reference only; copy from it, never
into it." A `git mv` out is a write — and this change made two: the
donor's CLI (`backend/cmd/zbot`) and its `frontend/` task targets are gone
from it. The alternative — copying and leaving a dead duplicate for 10 to
delete — would keep the letter of the rule and break its point (two CLIs
drifting for one change). The move was deliberate; its consequences were
re-pointed in the same change: `setup:alaya`'s `daemon setup` step runs
the product's CLI; `test:conformance:donor` runs only the donor's
apiconformance; `dev`, `dev:all`, `check:frontend` point at
`agent-jk/ui/`. The donor's `tools/lbug-setup` (which vendors the
LadybugDB extensions under `backend/third_party/`) is still the one-time
machine setup and still the donor's — **10's input**: four `go.mod`s
replace `go-ladybug` into `backend/third_party/`, and the CLI's lifecycle
tests copy the extensions from there (`apiconformance.VendoredExtensionsDir`).
10 must move the vendored driver and extensions before deleting `backend/`.

### NOT in this change

`desktop/`. Deleting the donor — but after this, the ONLY thing the
donor uniquely holds is its own copies and its shipping binary. The
retirement change can be measured: the product binary and the CLI have
passed the conformance suite for a release cycle.

## Impact

- New: `agent-jk/ui/` (moved), `agent-jk/cmd/zbot/` (moved),
  `daemon/server`'s `MountUI`, `agent-jk/ui_embed.go` + the tag.
- Removed: top-level `frontend/`.
- Taskfile: `check:frontend`/`build:ui` at the new path; `build:agent-jk`
  builds the UI and embeds it; `build:cli`; codegen's TS output path;
  the drift gate's frontend hashes. `verify` gains `check:frontend`,
  `build:ui`, `build:cli`.
- Docs: the goal doc's `agent-jk` row is now true whole; root `AGENTS.md`
  and `README.md` (how to build and run the product with its UI, the
  CLI); the sequencing README (09 done → the donor's retirement is the
  next measurable step).
- Risk: medium — two moves and one new server handler; the SPA's own
  gates (`svelte-check`, the build) are the UI oracle, the conformance
  suite the API's.
