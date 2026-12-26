# Botworks

A local-first agent workspace. A daemon owns `~/.zbot/` (SQLite sessions
with the Timeline Tree, the LadybugDB memory + knowledge graph, the config
tree) and exposes one HTTP/SSE contract. The embedded web UI, terminal
client and desktop window use generated bindings. See [Security](docs/architecture/security.md)
for how configured providers and tools interact with local data.
Botworks is available under the [MIT license](LICENSE). Third-party
components retain their respective licenses. See the [privacy policy](docs/product/privacy.md).

## The tree

See [Architecture](docs/architecture/technical.md) for the current runtime map and
[Repository layout](docs/architecture/design/repository-layout.md) for the
original boundary decisions.

| path | module | what it is |
|---|---|---|
| `zh/` | `zbot/zh` | the harness: `compose` (the plate), `domain` (pure contracts), `eventbus`, `progress`. Stdlib-only by constitution. |
| `shards/tools`, `shards/memory` | `zbot/shard/*` | Built-in tools and MCP execution, plus Alaya memory, knowledge graph and distillation. Each shard is its own module. |
| `engines/einohand` | `zbot/engine/einohand` | Eino-backed engine and framework-free runtime libraries for storage, configuration, registry and model routing. |
| `daemon/` | `zbot/daemon` | the composer above zh + shards + engines: the contract's handlers (`server/`), chat, scheduler, skill hub, UI preferences, ward deletion, the generated client (`apiclient/`), the conformance suite, and `boot/` — the one recipe both binaries run. |
| `agent-jk/` | `zbot/agent-jk` | the product: wards (documented knowledge the user owns, in `~/Documents/wards`), ward tools, the Svelte 5 web UI (`ui/`, embedded), the terminal client (`cmd/zbot`). Nothing imports it. |
| `desktop/` | `zbot/desktop` | Wails window that launches the product and displays its embedded UI. |
| `contracts/openapi.yaml` | — | the single source of truth for the HTTP/SSE API; `task codegen` regenerates the Go server types and every client from it. |

## Install the desktop app

Windows installs from a published release. macOS currently builds from a
source checkout. Both installers verify native dependencies and install the
desktop app per user. An internet connection is required during setup.

### macOS (Apple Silicon or Intel, macOS 13.3+)

Open Terminal in the checkout and run:

```sh
./scripts/install-macos.sh
open "$HOME/Applications/Botworks.app"
```

The installer checks Xcode Command Line Tools and Homebrew, and uses
Homebrew to install Go, Node.js, pkg-config and OpenSSL when needed. If
Xcode tools or Homebrew are missing, complete the setup prompt and rerun.
See [Homebrew](https://brew.sh/) and [Wails platform requirements](https://v3.wails.io/getting-started/installation/).

Botworks appears in your user Applications directory as an ad-hoc signed
local application. To choose a different directory, pass
`--install-dir DIRECTORY`. To defer the local embedding download, pass
`--skip-embeddings`.

### Windows (x64, Windows 10/11)

[Download Botworks Setup (.exe)](https://github.com/phanijapps/karta/releases/latest/download/Botworks-windows-x64-setup.exe),
double-click it and follow the setup wizard. Botworks will appear in the
Start menu.

For a PowerShell installation, paste this single command from any directory:

```powershell
& { $installer = Join-Path $env:TEMP 'Botworks-install.ps1'; Invoke-WebRequest -UseBasicParsing -Uri 'https://github.com/phanijapps/karta/releases/latest/download/install-windows.ps1' -OutFile $installer -ErrorAction Stop; powershell.exe -NoProfile -ExecutionPolicy Bypass -File $installer }
```

The installer downloads the latest [GitHub release](https://github.com/phanijapps/karta/releases),
verifies its SHA256 checksum, checks WebView2, the Visual C++ runtime and the
MSYS2 Bash runtime (installing missing prerequisites through winget), and
registers **Botworks** in the Start menu. Go, Node.js and a C compiler are
only required on the build machine. Complete any system installation prompts
and rerun if necessary. Use the same command to update Botworks to the latest
release. The application package is unsigned. See the [code signing policy](docs/architecture/design/windows-code-signing.md). A historical release includes
its matching installer script among the release assets.

Launch **Botworks** from the Start menu, or directly using:

```powershell
& "$env:LOCALAPPDATA\Programs\Botworks\Botworks.cmd"
```

Optional PowerShell installer arguments are `-Version v0.1.0` (select a release tag),
`-InstallDir DIRECTORY`, `-MsysRoot DIRECTORY` (default `C:\msys64`) and
`-SkipEmbeddings`. The shortcut supplies Bash for agent shell tools.
Windows shell timeout currently stops the immediate shell process. Closing
the desktop cleans up its entire child process tree.

To install silently in Windows automation or a GitHub Actions job, download
the setup executable and verify its checksum before running it:

```powershell
$setup = Join-Path $env:TEMP 'Botworks-windows-x64-setup.exe'
$url = 'https://github.com/phanijapps/karta/releases/latest/download/Botworks-windows-x64-setup.exe'
Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $setup
Invoke-WebRequest -UseBasicParsing -Uri "$url.sha256" -OutFile "$setup.sha256"
if ((Get-FileHash $setup -Algorithm SHA256).Hash -ne (Get-Content "$setup.sha256" -Raw).Trim()) { throw 'Checksum mismatch' }
$process = Start-Process -FilePath $setup -ArgumentList '/S /SKIPEMBEDDINGS' -Wait -PassThru
if ($process.ExitCode -ne 0) { throw "Botworks setup failed ($($process.ExitCode))" }
```

`/S` requests silent setup. `/SKIPEMBEDDINGS` defers embedding provisioning;
`/MSYSROOT="C:\msys64"` specifies an existing Bash runtime and
`/D=C:\Path\Botworks` selects an installation directory (the last argument).
Missing system runtimes may require administrator approval. The native
setup executable is unsigned and uses the same per-user PowerShell
installation and update process as the ZIP.

To build a Windows package locally from a source checkout:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows.ps1 -OutputDir dist
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows-setup.ps1 -PackageDir dist -Version 0.1.1
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\install-windows.ps1 -PackageFile .\dist\Botworks-windows-x64.zip
```

The setup builder requires NSIS. The Windows release workflow builds the ZIP
and native setup executable, and tests installation and updates on a Windows
runner before publishing them when a version tag (`v*`) is pushed.
Manual workflow runs produce downloadable build artifacts, or publish a release
when a version tag is provided on the main branch.

### First run and updates

The desktop app starts its bundled daemon and opens the setup wizard on a
fresh Botworks home. You can also open the web workspace at
http://127.0.0.1:8787/ while the app runs. Configuration, skills, credentials
and data remain in the existing local storage locations. Close Botworks
before rerunning the installer to update the installed application. The
installers preserve the daemon home and your ward vault.

The macOS installer and Windows package builder require the matching
platform and architecture. The same [pinned LadybugDB release](https://github.com/LadybugDB/ladybug/releases/tag/v0.22.3)
is used by the existing development setup.

### Uninstall

Close Botworks before removing its application files.

- **Windows:** Delete the installed Botworks directory (default
  `%LOCALAPPDATA%\Programs\Botworks`) in File Explorer. Open
  `shell:programs` from the Run dialog and delete the Botworks shortcut.
- **macOS:** Move `Botworks.app` from your Applications directory to the Trash.

The default local Botworks home, credentials, and external ward files are
independent of the application directory. Check that any custom data paths
are outside the application directory before deleting it. Shared system runtimes installed as prerequisites remain
available to other applications.

## Run from source (Linux / development)

Prerequisites: Go 1.26+, [Task](https://taskfile.dev/installation/),
golangci-lint v2, Node.js 22.12+ and pnpm 9.15.9 for the UI (Vite 8 —
Rolldown — builds it), and, on
Linux, a C compiler and the window's WebKit stack (`libgtk-3-dev`,
`libwebkit2gtk-4.1-dev`). Install `Xvfb` for the WebKit tests in
`task test:desktop`. The engine's hot-reload tests
open a handful of watchers, and a desktop that keeps chrome, an IDE and a
chat app open can leave fewer than that of the kernel's default 128
(`couldn't initialize inotify: too many open files`). The standard fix is
`sudo sysctl fs.inotify.max_user_instances=512` (make it persistent in
`/etc/sysctl.d/` if your desktop needs it daily). Then, once:

```sh
task setup:alaya      # once per machine, needs the network: the LadybugDB driver
                      # (pinned checkout) + its engine library + the fts/vector
                      # extensions into gitignored third_party/ (and ~/.lbdb),
                      # then the ONNX runtime + embedding model under ~/.zbot.
                      # Re-run it after upgrading the memory shard's deps (a new
                      # onnxruntime binding needs a new runtime; a test says so)
task build:agent-jk   # builds the UI and embeds it → agent-jk/bin/agent-jk
./agent-jk/bin/agent-jk -home ~/.zbot
```

Or as a window — the same product, launched for you:

```sh
task build:desktop     # karta (Wails v3.1.0, -tags gtk3 on Linux) beside the product
./desktop/bin/karta    # opens maximized: "Starting Karta" until the product answers, then the UI; closing the window stops the product
```

Open http://127.0.0.1:8787/. The product binds the ward vault
(`wards.vault_root` in `config.yaml`, else `~/Documents/wards`) and serves
its UI from the daemon. Two more binaries come from the same recipe:

- `task build:daemon` → `daemon/bin/zbotd` — the headless daemon, no ward
  vault (ward routes are simply absent, 404).
- `task build:cli` → `agent-jk/bin/zbot` — the terminal client, talking to
  either daemon over the contract (`zbot daemon start --home ~/.zbot --daemon
  <path>`; see [`docs/development/cli.md](docs/development/cli.md)).

All take `-home <dir>`. The first run bootstraps `~/.zbot/` and the vault.

### Install the web app and CLI with Go

Use a local checkout of [Botworks](https://github.com/phanijapps/botworks).
On Linux, install the source prerequisites above, plus `pkg-config` and
the OpenSSL development headers. From the repository root, run

```sh
task setup:alaya
task build:ui
CGO_ENABLED=1 go install -tags embedui ./agent-jk ./agent-jk/cmd/zbot
```

If you already ran `task setup:alaya` for this checkout and home, start
with `task build:ui`. The `embedui` tag includes the built web interface
in `agent-jk`. Go installs `agent-jk` and the `zbot` terminal client in
`GOBIN`, or in `$(go env GOPATH)/bin` when `GOBIN` is unset.

With that directory on your `PATH`, check both binaries with
`agent-jk -help` and `zbot --help`. Start `agent-jk` and open
http://127.0.0.1:8787/ in your browser. For the desktop window, use
`task build:desktop` as shown above.

Direct installation with `go install github.com/phanijapps/botworks/agent-jk@latest`
or a pinned version fails. Go rejects the local `replace` directives in
[`agent-jk/go.mod`](agent-jk/go.mod) for versioned installs. The checkout
provides the sibling modules, and `task setup:alaya` prepares the local
LadybugDB driver. See the [Go install rules](https://pkg.go.dev/cmd/go#hdr-Compile_and_install_packages_and_dependencies).

## Verify the repository

```sh
task verify
task check:frontend
task test:frontend
task test:desktop
```

`task verify` runs the engineering gates, code generation and drift
checks, backend lint, race tests, CLI checks, hygiene and both backend
conformance runs. The frontend and desktop tasks cover the bundle, the
Chromium suite and WebKitGTK. Install Chromium with
`pnpm exec playwright install chromium` from `agent-jk/ui/`.
See [Reliability](docs/testing/reliability.md) for the scope of each check.

## Repository guide

- Current, code-verified guides: [Architecture](docs/architecture/technical.md) · [Design](docs/ux/ux.md) · [Reliability](docs/testing/reliability.md) · [Security](docs/architecture/security.md) · [Frontend](FRONTEND.md) · [Plans](PLANS.md) · [Product sense](docs/product/product-sense.md) · [Quality score](docs/testing/quality-score.md)
- [`docs/`](docs/): [design docs](docs/architecture/design/index.md) (rationale + the founding record), [product specs](docs/reference/contracts.md), the [generated DB schema](docs/reference/db-schema.md), [references](docs/reference/index.md)
- [Engineering rules](docs/rules-index.md) — every gate cites these.
- `AGENTS.md`: repository constitution; each Go package has its own short `AGENTS.md`.

Botworks is the user-facing product name. Internal `zbot` identifiers, daemon
and CLI names, and the `~/.zbot/` storage layout are retained for
compatibility.
