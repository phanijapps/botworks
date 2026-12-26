# uiprefs

The shell's preferences file — the daemon half of `ui-preferences`
(`openspec/changes/archive/*-ui-preferences`). `~/.zbot/config/ui.yaml`
holds the layout and appearance the user chose; the contract's
`UiPreferences` is the shape, mirrored here as plain structs with the same
snake_case keys so the YAML a human reads matches the API.

- `Load(home)`: a MISSING file is (zero, nil) — no preferences, the normal
  first-run state; a present but unparseable file is (zero,
  `*ErrUnparseable`), which the handler serves as "no stored preferences
  plus the reserved epoch" with a WARN — a broken file never blocks
  startup, and it is never rewritten by a read. Unknown keys are ignored (a hand edit
  that adds one must not lose the file); a wrong type is a parse error.
- `Validate(p)`: the contract's vocabularies and ranges, errors naming the
  field (the handler returns them as 400 `invalid_body`). Extend here and in
  the contract together.
- `Save(home, p)`: atomic — temp file in the same directory (0600), fsync,
  rename; a failure leaves the previous file untouched and no temp behind.
- Write order, clock-free: `NextEpoch` reserves every GET the next epoch
  and persists it in `config/ui.epoch` (never the document — a GET must
  not rewrite or replace the user's file); `WriteEpoch`/`WriteSeq` in the
  document is the last accepted write. A PUT carries `(epoch, seq)`
  (`Write`, required by `Validate`); `IsStale` when the pair does not
  EXCEED the last accepted one (409 in the handler) — a page's own writes
  keep their order (the pagehide flush is a later seq than any PUT it
  pre-empts) and a page loaded later (a higher epoch) always outranks an
  older page. `Accept` records a write. The handler holds the preferences
  lock across each whole GET and PUT.
- Boundaries: imports only the standard library + yaml.v3; knows nothing of
  the server, the engine or the shell. Never store a MEASURED width here:
  the shell sends preferred state only (workspace-panels rule).
