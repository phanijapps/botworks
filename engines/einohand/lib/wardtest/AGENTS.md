# engine/wardtest

The reference `domain.WardProvider` for the engine's tests: a real,
file-backed host over a temp vault that honours the same on-disk markers
the product does (a ward's `AGENTS.md`, `ward-conf.yaml`, `.zbot/config.yaml`),
so ward-behaviour tests exercise the CONTRACT — sticky hosts, the source
guards, local-only policy, the tool plane — without importing a product
(rule 6.2).

It is deliberately faithful where the tests depend on it and deliberately
plain everywhere else:

- `Use`/`Create` drive the host's state machine (`Reenter` → the
  transition hook the engine binds); `write` writes the file and reports
  `WardWrite`; `read` reads it; `shell` runs `bash -c` in the ward with
  `Failed` set on a non-zero exit. `Exists` applies the product's
  containment rule (a symlink out of the ward is "not on disk").
- The source guards (`WithSourceIdentity`, `WithWardIdentity`,
  `WithSourceCommit*`) COMPARE identities and refuse on mismatch — the
  "ward switched under me" tests need a host that actually says no.
  `SourceIdentity` returns the shape the store validates (64-hex token +
  policy, derived deterministically from name + digest; unhosted →
  `UnhostedWardSourceIdentity()`).

Non-test `.go` by Go's rule: the `eino`, `modelrouting`, and `seams`
tests import it.

## The roster, the detail, and the reference lint (06)

The daemon's ward handlers read the vault through `Index`/`Detail` and
the tests bind this host. Its **lint is two of the product's four rules**
— `missing_required` and `unexpected_entry` — because those are the ones
the daemon's handler fixtures exercise; `format_mismatch` and
`invalid_conf` are the product's and are not reproduced. Known, accepted
divergences from the product (none exercised by a daemon test):
`canonicalTitle` falls back to the first file node and descends nested
(the product is canonical-id-only); roster order is `os.ReadDir` order
(the product sorts); an unparsable conf yields no findings where the
product reports `invalid_conf`.
