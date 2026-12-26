# lbug-setup

The last step of `task setup:alaya` (the memory shard's one-time machine
setup): `INSTALL`s the official `fts` and `vector` extensions into the
engine's cache (`~/.lbdb/extension/<dir-version>/<os>_<arch>/<name>/`) and
copies those exact libraries into `third_party/ladybug-ext` (the task
passes the path) so the daemon finds them beside the driver at runtime
without a network.

It does not guess `<dir-version>`: that is the ENGINE's notion (engine
0.22.3 installs under `0.22.0/`), not `CALL db_version()`. The tool runs
INSTALL + LOAD once using a scratch connection `home_directory` — the engine resolves
`~/.lbdb` from that setting — where the only directory that can
exist is the engine's own, copies from there, then warms the real cache and
fails if the real cache's files are not byte-identical to what it vendored
(the runtime dlopens the vendored file while the engine loads its cache's;
two different binaries in one process is a crash, not a warning).

It imports the driver, which is why it lives in the memory shard (the
module that requires it). Moved from the donor's tools/ when the donor was
retired (10); rewritten the same day after a fresh-clone test showed the
db_version-keyed copy vendored nothing.

Entry points: `main.go` only. Inputs: the output directory (argv 1).
Outputs: `third_party/ladybug-ext/lib{fts,vector}.lbug_extension`, a
warmed `~/.lbdb/extension`, exit 1 on any surprise.
