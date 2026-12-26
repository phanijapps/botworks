# Shell preferences (`ui-preferences`)

Karta's shell remembers how you shaped it — the left sidebar's mode and
width, the right panel's mode, width and tab, the theme and the scheme —
in ONE daemon-owned file:

```
~/.zbot/config/ui.yaml        # the document (layout + appearance + the last accepted write)
~/.zbot/config/ui.epoch       # one integer: the write-order reservation counter
```

```yaml
# Karta shell preferences — the layout and appearance the user chose.
# Written by the daemon (PUT /api/ui/preferences); hand edits are read on
# the next start. Every key is optional; absent means the shell's default.
write_epoch: 7                      # the last accepted write's page epoch …
write_seq: 3                        # … and write number — writes are accepted only when (epoch, seq) is greater
layout:
    left_mode: rail          # expanded | rail | hidden
    left_width: 260          # 200–480 (the preference — never a measured width)
    left_last_shown: rail    # expanded | rail — what "show" restores after hidden
    right_mode: docked       # docked | closed
    right_width: 320         # 280–560
    right_tab: work          # work | context | null (the session-type default)
appearance:
    theme: graphite          # a theme slug the shell's registry knows; unknown → Graphite
    scheme: system           # system | light | dark
```

- **Contract**: `GET /api/ui/preferences` returns the file's content plus the
  `epoch` it reserves for the calling page (every layout/appearance field
  optional; a missing or unparseable file is just the epoch — a broken
  file never blocks the shell's start, and a GET never writes the
  document: only the counter file `ui.epoch`, so a hand-edited or broken
  `ui.yaml` survives a read exactly as you left it); `PUT` replaces the document
  wholesale, must carry the page's `epoch` and a strictly increasing `seq`,
  is decoded strictly (one object, no unknown keys, no trailing value,
  explicit `null` only for `right_tab`), validates every field (400
  `invalid_body` naming the field otherwise), is rejected as 409
  `stale_write` when `(epoch, seq)` does not beat the last accepted write
  (a page's own writes keep their order and a newer page always outranks an
  older one — no clock involved), and is written atomically (temp file +
  rename, mode 0600). The Go side is `daemon/uiprefs`; the
  handlers are in `daemon/server`.
- **The shell** loads the preferences once at start when the daemon answers
  (a panel you already toggled before the answer arrived is left as you set
  it, even if you toggled it back) and saves the PREFERRED state on change
  — 400 ms after the LAST change (trailing), coalesced behind a PUT in
  flight, an undone change never sent, and flushed when the page goes away. Only preferences
  are saved: a width capped by a small window is re-derived from the stored
  preference, never stored. Offline, the shell runs on its defaults and
  saves nothing; it never writes browser storage.
- **Hand edits** are welcome: edit the file, reload the shell. A wrong type
  (`left_width: wide`) makes the file "no preferences" (logged by the
  daemon when it is read; the shell then gets no stored preferences plus
  the reserved epoch — the document stays untouched until the next save
  from the shell replaces it). Never edit `ui.epoch` by hand: a malformed
  counter fails the reservation (the shell then runs on defaults and saves
  nothing) until it is restored or removed — removing it is recovered from
  the document's last accepted write.
- **Tests**: `agent-jk/ui/tests/helpers.ts` stubs every preference PUT inside
  the page for all specs (a keepalive fetch after `pagehide` cannot be
  intercepted at the network level); `agent-jk/ui/tests/ui-preferences.spec.ts`
  exercises the real network path against a stateful mock.

## Write order (why there is no timestamp)

The shell can have two writes in flight at once: an ordinary save and the
`pagehide` flush. Aborting the first does not undo a request the daemon
already received, so the daemon needs to know which document is "last". A
wall-clock stamp cannot tell it (millisecond collisions, clock
corrections before or after a reload), so the daemon keeps a counter file
(`ui.epoch`) instead: every `GET` reserves the loading page the next
`epoch` (under the daemon's preferences lock, never touching `ui.yaml`),
the page numbers its writes `1, 2, 3…`, and the daemon accepts a `PUT`
only when `(epoch, seq)` is greater than the pair it last accepted. Within a page the
flush (a later `seq`) always wins over the save it pre-empted; a page
loaded later (a higher `epoch`) always outranks an older page. You never
edit `epoch`, `write_epoch` or `write_seq` by hand — a hand edit of the
layout/appearance keys is read on the next start regardless of them.

## Who reads the file

One process owns `~/.zbot/`: the daemon. `ui.yaml` is read by
`daemon/uiprefs` alone, behind `GET/PUT /api/ui/preferences` — every
client (the web shell, the desktop shell, the CLI to come, any future
adapter or peer) goes through that endpoint pair and the generated
clients; nothing else opens the file. The agent never reads or writes it:
the agent's I/O boundary is its tool surface, and no tool touches
preferences (`openspec/specs/api-contract`, "No agent surface"; gated by
`scripts/gates.sh` rule 5.5a — the import and the file names
appear nowhere outside `internal/{uiprefs,server}`). Two facts worth
knowing when hand-editing: a PUT never reads the counter (it is judged
against the last accepted write only), and a theme slug that is
well-formed but unknown is stored as-is — the shell falls back to its
default theme.
