# textutil

One function: `NormalizeText` — the alaya text normalization (NFC fold,
lowercase, whitespace collapse) shared by the memory engine's apply,
recall and browse paths.

**Lives in the memory shard, not zh, because of its one third-party
import**: `golang.org/x/text/unicode/norm` (Unicode NFC — the package's
whole purpose). zh is stdlib-only by constitution; admitting "stdlib
plus what we need" is how a boundary dies. Only the memory shard imports
this package (measured), so the by-reference rule puts it here.
`purity_test.go` pins exactly that one allowed import.
