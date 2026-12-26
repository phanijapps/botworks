# Design

> Planning artifact. Decisions D-N1–D-N5 are RECOMMENDED and TAKEN as
> recommended (operator, 2026-11-29: "go finish the queues"). The
> shutdown's security posture is the conservative default recorded in
> D-N3 — the operator may veto it after the fact.

## Context (measured — file:line)

`ResolveHome` is flag → `ZBOT_HOME` → `~/.zbot` (`config/resolve.go:23–
33`); the two server resolvers read the env then `os.UserHomeDir()`
(`ui_preferences_handlers.go:32–41`, `distillation_handlers.go:17–24`).
`server.New` is called once from `main.go:292` with no home;
`SetV1Token`/`s.apiToken` guard the OpenAI channel (`server.go:76`,
`openai_handlers.go:59`); the mutation guard enforces a trusted Host, a
JSON content type on non-GET and a same-origin Origin
(`guard.go:32–57`) — the shutdown inherits all three. The daemon's stop
path is `ctx.Done()` → `srv.Shutdown(5 s)` (`main.go:376–384`), fed by
`signal.NotifyContext` (`:54–57`). `ladybug.ExtensionDir` wins the
lookup when set (`db.go` `vendoredDirs`); nothing sets it. The config's
`chitta:` section validates provider/dim/recall (`config.go:385–412`).
The caches: `chitta.DefaultEmbedModelDir()` = `$HOME/.cache/fastembed`
(`embed.go:179–184`; `main.go:158`; `tools/embed-setup/main.go:14`, which
takes no home); the tokenizer lib's `CachedDir` is an exported variable
(`sugarme/tokenizer` `file-util.go:45–46`) defaulting to `$HOME/.cache`.
The conformance fixture fakes `HOME` for exactly these two (`daemon.go`)
and `SeedFakeHome` copies `~/.lbdb`.

## Decisions — taken as recommended

- **D-N1 The home reaches every file.** `server.Server` gains a `home`
  field (`SetHome`, called from `main.go` with the resolved home);
  `uiPrefsHome()`/`distillationPath()` use it, falling back to today's
  env chain when unset (the test harness, older wiring). The CLI keeps
  passing `ZBOT_HOME` as belt-and-braces; the lifecycle test gains the
  proof that `--home` alone suffices (the env-less target stays absent).
- **D-N2 `chitta.extension_dir`.** A config key (string; empty = today's
  lookup); absolute required (a load error naming the key); wired to
  `ladybug.ExtensionDir` before `chitta.Open` — the FIRST lookup, above
  the exe-dir and cwd walks. `task setup:chitta` keeps the checkout
  layout; an installed binary names its directory.
- **D-N3 The shutdown endpoint — the conservative default.**
  `POST /api/admin/shutdown`, 202 `{"status":"stopping"}`, then the
  daemon's own stop path (`SetShutdown(func())` wired to the root
  context's cancel in `main.go` — the SIGTERM path, nothing new: the
  listener closes at once; in-flight requests drain within the 5 s grace;
  an open event stream is cut at that grace and the process then exits
  1 — pre-existing). Behind the mutation guard (a JSON POST from another
  origin triggers a preflight the daemon never answers; a form post fails
  the content-type check) AND the bearer when `server.api_token` is set
  (401 otherwise) — the operator's existing token, reused. **On an
  exposed bind the guard skips the Host check (G1 F2)**: the handler
  refuses with 403 `token_required` until a token is set — never an
  unauthenticated remote stop. With no token set on a loopback bind, any
  process of the same user could already `kill` the daemon, so the
  surface does not grow. *Veto point*: a token REQUIRED even on
  loopback is a one-line change in the handler.
- **D-N4 Caches under the home — narrowed after G1 F1.**
  `chitta.EmbedModelDir(home)` → `<home>/data/cache/fastembed` (the
  function takes the home; `main.go` passes it); `tools/embed-setup
  --home` (else `ZBOT_HOME`, else `~/.zbot` — through
  `config.ResolveHome`, never re-implemented) warms the same path and
  prints it. The tokenizer library creates its cache dir at ITS package
  init from `GO_TOKENIZER` (nothing in the daemon reads `CachedDir`;
  fastembed loads from files) — so the daemon cannot move it, a
  LAUNCHER can: `zbot daemon start` and the conformance fixture set
  `GO_TOKENIZER=<home>/data/cache/tokenizer` (`chitta.TokenizerCacheDir`).
  A directly launched `zbotd` leaves the library's default — an EMPTY
  `~/.cache/tokenizer` created at init (a third-party side effect;
  nothing is written there). The real fix — vendoring/patching the
  library's init like `third_party/go-ladybug` — is a follow-up change.
  The fake `HOME` in the fixture stays for `~/.lbdb` only.
- **D-N5 `zbot daemon stop`.** `--address` → `POST /api/admin/shutdown`
  through the generated client with a `RequestEditorFn` (the guard's
  JSON content type on the bodyless POST; the bearer from
  `--token`/`ZBOT_TOKEN` when the daemon sets one) → 202 → poll health
  until it stops answering (bounded by `--timeout`, 15 s) → `zbotd
  stopping (no longer answering)`, exit 0 — the listener closes at once,
  so this can precede the process's exit by the grace; still answering →
  exit 1. 401 → exit 1 with the token hint; 403 `token_required` → the
  hint. `API` gains `Shutdown`; `--timeout`'s help text generalizes
  ("to answer, or to stop answering").

## Risks / Trade-offs

1. **[A loopback shutdown without a token]** → D-N3's reasoning; the
   veto point is recorded.
2. **[Moving the caches]** → the operator's existing `~/.cache/fastembed`
   is not used after this change: `task setup:chitta` must run once more
   (the doc says so; the daemon's log line "embedding producer off"
   already points there).
3. **[`SetHome` after `New`]** → the resolvers read the field per request;
   `main.go` sets it before `ListenAndServe`. Tests set it explicitly.
4. **[The fixture drops the fake HOME]** → `~/.lbdb` still follows `HOME`:
   `SeedFakeHome` keeps copying it; the tokenizer/embedding caches now
   land under the throwaway home by construction — the `TestFixture`
   assertion moves from `<root>/home/.cache/tokenizer` to
   `<root>/zbot/data/cache/…`.
5. **[Scope creep: the web replay gaps]** → `web-replay-parity`.

## Migration Plan

Contract-first for the endpoint; config-first for the key; additive
everywhere. Rollback = revert; a home that used the new cache paths keeps
working with the old ones (the setup tool re-warms).
