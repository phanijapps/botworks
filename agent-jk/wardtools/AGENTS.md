> 08: the host IS the seam's `domain.WardHost` (`seam.go`): `Active()`
> returns the name-only view the engine reads; the rich read (dir, conf,
> constitution, digest) is the host's own `state()`, which the tools,
> `Packet` and the prompt section use. `Transition` is
> `domain.WardTransition`. `Tools()` is the plane by kind. The engine's
> `wardtest` reference host was modelled on this one; the source guards
> here are the security boundary the engine's re-authorization depends on.

# agent-jk/wardtools

Ward hosting for root goal runs (slice 3, the mini-bot model): the
ward_use / ward_create tools, the per-session hosting state they
mutate, and the Active Ward packet every entry returns — a hosted run
executes as the ward's own agent, under its constitution (AGENTS.md) +
layout template + digest.

## Responsibility

- `ShellTool.Exec` uses the existing workspace, environment, timeout and
  process controls for supervised jobs. It binds process creation under
  the engine's pinned identity, confirms launch and joins the child even
  when confirmation fails.

- `Host` — the session's sticky-ward state (thread-safe; read by the
  engine for children and for the ## Active Ward section on hosted
  runs). `Active()` returns a read-only `WardView`;
  `RefreshDigest()` detects concurrent ward edits (warn-only).
  `SetOnEnter` wires the post-enter observer (the engine adapter binds
  it to the session-row ward binding — add-chat-modes); `Reenter` is
  the wiring-side enter (daemon restart recovery from the binding).
- `SourceIdentity` pins the active directory with an `os.Root`, assigns a
  process-local token, and hashes bounded ward policy without `last_used`.
  `WithSourceIdentity` checks before and after a short commit or request bind;
  `WithSourceCommitSameEpoch` holds that identity through staged commit and
  rejects a re-entry since the read began.
  it never holds the host lock over network IO. Direct external edits are
  prospective, not serialized by the host lock. Leave closes the pinned root;
  restart or leaving and re-entering yields a new token and requires source
  reauthorization. It never writes an identity file to the vault.
- `UseTool` / `CreateTool` — root-only structural tools. ward_use:
  exact index match (typed unknown error with the roster); the RESULT
  carries the Active Ward packet (mid-run entry can't retro-edit the
  system prompt — the packet IS the injection). ward_create:
  instantiate from `.templates/<archetype>/` (canonical starter
  renamed to `<name>.md`, write-if-absent copies, post-create lint
  must be clean), then enter.
- `Packet(view)` — the packet renderer (constitution + layout +
  digest, untrusted-data framing).

## Boundaries

- Imports wards, domain, tools, and engine-free runtime libraries including
  shellroute for interpreter selection; never server or client code. The VAULT stays read-only except
  ward_create's one-time instantiation.
- File tools (ward_read/write/list) extend this package over the same
  hosting state (task 2.2).

## Key entrypoints

`NewHost`, `(*Host).Active`, `(*Host).RefreshDigest`, `UseTool`,
`CreateTool`, `Packet`.

- `Host.Leave` clears the active ward (leave-ward): `Active()` is nil
  and the file tools refuse until re-entered. The binding
  observer is the daemon's to update (it wires Leave on the endpoint).
- **The shell without a ward (20):** `SetRunDir` gives the host the
  product's run-directory policy; `ShellTool` then works in
  `<rundir>/<session>` when no ward is entered (no policy, or no run on
  the context — the first engine's rule: refuse). With a run bridge on
  the context (`zh/domain.RunBridge`) it writes a `karta` shim under
  `<dir>/.karta/bin` first on `PATH` (`exec "$KARTA_BIN" __karta "$@"`)
  and sets `KARTA_SOCKET`/`KARTA_BIN`. Select the dedicated `karta-bridge`
  executable if present, or the product's `__karta` mode: a script can call Karta's own
  capabilities, and nothing is a CLI process.

## Containment + digest (add-ward-hosting close-out)

- `nofollow_unix.go` / `nofollow_other.go`: `readNoFollow` /
  `writeNoFollow` open with `O_NOFOLLOW` (unix) — a FINAL-component
  symlink is refused at open time (no Lstat-then-open window); any
  symlink is refused (the layout is a tree of real files). An outside
  file can never be read or overwritten through the ward tools.
- The hosting digest fingerprints the RAW bytes of ward-conf.yaml
  (`wards.Conf.Raw`) + AGENTS.md — any external edit changes it; every
  ward tool (read/write/list) reports a mismatch as a warning.
- `Host.enterKind(…, created)` reports a typed `Transition` (previous
  ward captured under the lock) → the adapter emits `ward_entered` /
  `ward_created` (persist then publish).

**Entering or creating a ward tells its skills (34).** `ward_use`'s and `ward_create`'s packets gain `## Ward skills` when the ward keeps `.zbot/skills` or legacy `.agents/skills` — the FreeHand rows (`registry.ScanSkillDir` + `registry.ListRows` (every skill, uncapped — 35)), the person-only flag honoured, a link-named skill directory skipped, less the ones a user skill of the same name shadows (the product gives every host the home's skills root with `SetUserSkillsDir`; scan errors are logged); a ward without none gains no section. The host's `WardView.Dir` names the ward's directory for reading; `Active()` returns `{Name, Dir}`.

`ReadWardAttachment` reads a regular file from the pinned active ward for result
images. It uses the same source identity guard as ward reads.

ShellTool selects the boot-detected interpreter from the run context. Native
PowerShell and WSL use disposable scripts and the existing run-local bridge.
The validated working directory and existing timeout/output bounds still apply.
A long shell wait can emit one elapsed-time notice through the calling run.
The notice stops with the process and never carries command text.
