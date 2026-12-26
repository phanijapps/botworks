# modelsdev

The daemon's copy of **what a model is** — its limits and capabilities —
as declared by the public [models.dev](https://models.dev) catalog.
Pure data and pure rules: it imports nothing of the tree and nothing
outside the Go standard library.

- Vocabulary: a **vendor** is one catalog entry (a service's whole
  offering — a dictionary, never a menu; nothing here lists or offers
  models). A **configured provider** is the daemon's provider record;
  this package never sees one — callers pass a base URL or an explicit
  vendor id. **Scope** is how a model's metadata was found: `bound`
  (inside the configured provider's binding), `cross` (any vendor,
  conservative), `unknown`.
- `decode.go` — the document types; `Decode` reads the upstream
  `api.json` and trims it to the fields the daemon uses, including declared input and output modalities; `Canonical`
  and `ReadCanonical` are the bundled/cached form; a document is refused
  whole (`ErrInvalid`) when it is not a vendor map, a vendor has no
  models map, a model has no id, or a limit is negative or above
  `MaxLimit`.
- `index.go` — `Index` arranges one document for lookup (exact keys and
  bare names behind a vendor prefix), in a stable order. A nil `Index`
  is "no snapshot": safe to call, answers nothing.
- Never decides availability (that is the provider's own listing),
  locality (provider-reported or operator-declared) or eligibility for
  routing (the snapshot's tool and reasoning facts ride the model; no
  routing input is set from them).
- `lookup.go` — `Index.Lookup(binding, id, minContext)` qualifies one
  model id: inside the binding by exact key, then one trailing `:tag`
  removed (scope **bound**, the vendor's whole entry); else across every
  vendor by exact key, vendor prefix removed in either direction, one
  `:tag` removed (scope **cross**: the smallest limits anyone
  publishes, no tool support, `Matches` counted). A cross minimum below
  `minContext` (the caller passes the input floor plus the default
  reserve) is **unknown**, with the reason in `Note` — a community row
  must never turn a model that runs today into one that cannot fit its
  reserve. The floor never applies to a bound match.
- `bind.go` — `Index.Bind(explicit, baseURL)` resolves a configured
  provider's **binding**: its `catalog:` declaration, else vendors whose
  API root is the base URL exactly (scheme/host/port normalized), else
  the host's siblings after the exact one, else the built-in host table
  for the 25 vendors that declare no API root (21 with a host we can
  vouch for; 4 explicit-only, each with its reason), else unbound. A
  loopback or private host never binds by address. An unknown `catalog:`
  is a warning (`Binding.Warning`), never an error.
- `bundle.go` — `Generate` makes a pin's two artifacts from an upstream
  document (the gzipped canonical form + provenance with both digests);
  the same input and meta always yield the same bytes.
  `ReadBundle` loads one, refusing it whole when its bytes do not match
  the digest recorded for it (`ErrDigest`). `cmd/bundle` is the thin
  file-in/file-out generator behind `task catalog:bundle RAW=…
  FETCHED=…` — it takes no context and makes no request; the fetch is
  a separate, explicit act recorded in the pin's commit.
- `embed.go` — the **pin**: `bundle/models.dev.json.gz` + `meta.json`
  are embedded; `Bundled()` decodes them once, on first use (~0.1 s for
  the 3.2 MB document), refusing the bundle when its bytes do not
  match the recorded digest. An error here means the binary is wrong —
  returned, never replaced by an empty snapshot. A re-pin is a reviewed
  commit: `task catalog:bundle RAW=… FETCHED=…`, then the constants in
  `pin_test.go` updated to what the new document says (the measured
  facts this change was designed on live there, with the fetch date).
- `fetch.go` — **the one request this package makes**: `Fetch` GETs
  the configured URL (https anywhere, http on loopback only — the
  document steers compaction), with the catalog's OWN client
  (`NewClient`: no redirect is followed), a stored `If-None-Match`, a
  32 MiB cap. 304 is `StatusNotModified`; 200 is decoded into a
  bundle-ready index; everything else is typed — `ErrUnreachable` (the
  document could not be got) or `ErrRefused` (what came back must not be
  trusted). The body never reaches an error string; a URL's query never
  reaches one (`DescribeURL`).
- `snapshot.go` — the refreshed cache: `<dataDir>/cache/model_catalog.json`
  (the trimmed document beside its provenance, 0600, temp + rename). An
  absent file is no cache; one that fails its own digest is an error
  (`ErrDigest`) and the pin stays. `Newest` picks the snapshot fetched
  later — a tie keeps the first, so a cache never displaces the pin.
- `TestSnapshotBoundary` is the **only** enforcement of the stdlib-only
  boundary (a design choice, not a gate): it runs `go list -deps` on this
  package — not `-test` — and fails on any dependency with a dot in its
  first path segment or under `zbot/`.
