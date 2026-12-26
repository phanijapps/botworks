# providers

Resolves configured model providers, performs OpenAI-compatible model
discovery, and — via `Store` — manages the provider lifecycle. Sits beside
`config` in the dependency graph: imports `shards/engine/config` (loaded
entries + paths) plus fsnotify, go-keyring and yaml (which is why it lives
in the engine shard, not stdlib-only zh); never imports the server, clients
code.

- Sources: `config.yaml` entries (origin `config`, read-only via API,
  env-referenced credentials only) merge first, then daemon-managed files
  under `config/providers/<name>.yaml` (origin `file`, CRUD-able, may
  carry `api_key_env` or the `api_key: keyring` marker). Duplicate names,
  malformed files, stem≠name, and combined overflow keep the last good
  set serving (`Store.LastError` + logs).
- An operator may declare a provider's fallback locality in Settings.
  Managed files bind it to the endpoint fingerprint; a changed or unbound
  endpoint is unknown. Known endpoint-bound model metadata takes precedence.
- Optional `catalog:` (`Provider.Catalog`) declares the catalog vendor a
  provider's models qualify against first: carried from `config.yaml`
  entries and provider files, kept through an edit that does not mention
  it, and never part of `Fingerprint`/`RoutingFingerprint`. Whether the
  vendor exists is asked of the active snapshot (daemon/boot warns).
- `Store` serializes mutations and watcher reloads on one mutex;
  committed mutations publish immediately (local merge), external file
  changes land via fsnotify debounce (~150ms). Mutation order is fixed —
  validate → prepare secret → commit file (temp+rename) → publish — with
  compensation (a file failure deletes the just-written secret; a failed
  cleanup leaves a logged orphan, overwritten on name reuse).
- Managed names are portable file stems: lowercase kebab, 1–64 chars,
  Windows-reserved names rejected (`ValidManagedName`).
- Credentials: env-var NAME references or the OS keyring behind the
  `SecretStore` seam (`KeyringStore` over zalando/go-keyring; addresses
  `provider:<name>@<homeHash>` so relocated homes never share secrets;
  every call deadline-bounded ~3s). Values exist only in memory, for
  request or status use — never under `~/.zbot/`, in responses, or logs.
  `ResolveCredential`/`CredentialStatusFor` map outcomes: missing → no
  credential sent; unavailable → typed `ErrKeyringUnavailable` (never a
  silent unauthenticated request).
- Discovery: `Client.ListModels(ctx, provider, token)` calls
  `{base_url}/models` with a ~10s bound; the caller resolves the token.
  Failures are typed (`Failure` reasons) — map reasons, never parse
  error strings (`IsUnknown`/`ReasonOf` helpers).
- Model limits (ollama.go + limits.go): a model's context window is the
  model's own limit. `Client.DiscoverWindows` runs inside every refresh:
  the OpenAI base minus `/v1` is Ollama's native root; `GET
  /api/version` gates one `POST /api/show` per model, whose
  `model_info.*.context_length` (suffix match — every family) fills
  `Model.ContextWindow`; a non-Ollama provider costs one probe and a
  per-model failure leaves the window absent (never fails a refresh).
  `ResolveWindow(model, limits)` is the ONE chain — the operator's file
  → the provider's own report → the bound catalog vendor's declaration
  (`catalog`) → the residual table → the catalog's cross-vendor minimum
  (`catalog-min`) → the 128K default — returning the source alongside.
  The table is `limits.go`: the 9 residual rows for local families and
  embedding models the catalog cannot resolve (every cloud row is the
  catalog's now — `TestResidualTableStaysLocal` keeps it that way) plus
  the user-editable `config/providers/model_limits.yaml`
  (`models: {"glm-5.3*": 128000}`;
  strict decode, longest prefix wins, loaded in `Store.reloadLocked` and
  hot-reloaded; a broken file keeps the last good table). The file's stem
  is reserved (`LimitsStem`) and skipped by the provider loader.
- Catalog: `Catalog` (catalog.go) is the in-memory model catalog —
  per-provider lists (ids + windows) + refresh timestamps, restored from
  the store at startup and persisted through `OnSet` on every refresh.
- Snapshot facts (`snapshot.go`): `Store.Metadata()` is the active
  model-metadata snapshot — the public models.dev catalog as
  `shards/engine/modelsdev` pins it (the binary's pin until a refresh fetched a
  newer one; `Store.Enrich()` is the hook the root installs on the
  catalog). Applied under the catalog's lock on every read path
  (`Snapshot`, `WithSnapshot`, `Lookup`, `ModelOrID`), it writes ONLY the
  `Model.Catalog*` fields — never `ContextWindow`, `ToolsKnown`,
  `SupportsTools`, `Tier` or `ProviderFingerprint`, which stay what the
  provider reported, and never the persisted rows (`Get`, `OnSet`,
  `LoadEntry` stay raw). A cross match lends no tool support and is
  refused below `SnapshotFloor` (72,000).
- The refresh (`Store.RefreshCatalog`): the one explicit request, on
  the catalog's own client (`SetCatalogClient` is the boot test's
  seam; never the provider's). The trimmed document is cached under
  `<data>/cache/` with provenance and becomes active unless the pin was
  fetched later (never a downgrade); a 304 advances the last check and
  rewrites the cache's provenance; a failure changes nothing.
  `model_catalog.url: ""` → `ErrCatalogDisabled` (no operation; the pin
  still answers). `CatalogStatus` is what the listing and the handler
  report — origin `bundled` or `refreshed`.

- Ollama `/api/show` also contributes reported `capabilities`,
  `remote_model`, and `remote_host` for routing. Missing capability data
  remains unknown; a local endpoint may serve a remote model, so its tier
  must use the returned remote metadata as well. The catalog persists
  these observations with the existing model entry. See the upstream
  [ShowResponse](https://github.com/ollama/ollama/blob/main/api/types.go).
  Manual-refresh semantics: only `Set` (the refresh endpoint and
  successful discovery share that path) populates it; reads are instant
  snapshot reads that never dial a provider; `Lookup(provider, id)` is
  the limits resolution's read.
- `ChatClient` applies no implicit completion timeout. Caller contexts carry
  cancellation and explicit limits; discovery retains its separate short limit.
- Unit tests run against in-memory fakes (`fakeSecrets`) and in-process
  `httptest` servers — zero live keyring/network in `go test`.

Boot also uses the platform keyring adapter for connector setup, under a namespace distinct from model-provider credentials.

Chat picker eligibility is a read-only presentation fact from endpoint-bound discovery and bound catalog modalities. Known specialist families and routing-only entries are excluded; missing evidence remains unknown. No routing rule changes.

- ChatGPT plan connections reserve `chatgpt-plan` and the account origin.
  Before the account runtime is ready, `Provider.CheckAdmission` refuses
  them in the store, credential resolution, model discovery and chat
  transport. Listings and ordinary model routing exclude provisional entries.
  Generic configuration and CRUD reject enrollment. No account credentials
  or network access are implemented at this stage.

- ChatGPT registration names are reserved in the same provider namespace,
  including disconnected registrations. Staged reservations may be released;
  committed reservations are permanent. Account credentials use a separate
  keyring namespace derived from the canonical home path and serialize
  admitted operations until the platform call finishes.

- Account-backed providers are projected from the modelaccounts runtime.
  The private binding carries registration identity and admission epoch.
  The account authority acquires each request lease and publishes discovery
  only under the current binding. Generic provider reads and credentials
  retain their existing paths. The Responses transport is shared by Quick
  Chat and Eino, consumes a terminal completed event, and scopes private
  encrypted replay to both the account epoch and model slug.

- Reasoning effort (reasoning.go): the model catalog supplies verified
  levels and Ollama discovery contributes endpoint-bound native controls.
  An admitted choice travels in the request context, scoped to provider
  fingerprint and model. Chat and Responses transports use the same
  choice for every tool round. Default leaves the upstream field absent.
