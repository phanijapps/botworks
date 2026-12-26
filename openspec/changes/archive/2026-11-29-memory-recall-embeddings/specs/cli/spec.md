## ADDED Requirements

### Requirement: Daemon setup runs the daemon binary

`zbot daemon setup [--home <dir>]` SHALL run `zbotd --setup` as an attached child with `daemon start`'s spec — `--home`, `ZBOT_HOME`, `GO_TOKENIZER` under that home — stream its output, and exit with its status. The CLI itself SHALL NOT perform the setup (it stays contract-only: no model, no runtime, no home-derived file is touched by the CLI process).

#### Scenario: Setup runs the daemon binary
- **WHEN** `zbot daemon setup --home <dir>` runs
- **THEN** `zbotd --setup --home <dir>` runs attached with `ZBOT_HOME`/`GO_TOKENIZER` set under that home, its output streams through, and the command exits with the child's status

### Requirement: Daemon setup provisions semantic recall once

`zbotd --setup [--home <dir>]` SHALL fetch, once under the home, the ONNX Runtime library and the configured embedding model from digest-pinned sources (removing an incomplete artifact first), verify every digest, smoke-embed through the staged copy, and print the paths and sizes; it exits 1 with the cause on failure. The running daemon SHALL never perform these downloads.

#### Scenario: Setup once
- **WHEN** `zbot daemon setup` runs on a machine with network
- **THEN** the runtime and a complete model artifact are under the home, the command prints their paths and sizes, and a following daemon start reports the producer on

#### Scenario: A tampered download is refused
- **WHEN** a fetched file's digest does not match its pin
- **THEN** nothing lands in place, the command exits 1 naming the file, and the daemon keeps reporting the producer off

#### Scenario: Setup with a home
- **WHEN** `zbot daemon setup --home <dir>` runs
- **THEN** the artifact lands under `<dir>` and nowhere else

### Requirement: Daemon status reports the memory producer

`zbot daemon status` SHALL report the memory embeddings producer's state from health — on or off, the reason, and the pending count — and, when off, the command to run.

#### Scenario: Off
- **WHEN** the daemon's health reports the producer off
- **THEN** the status line names the reason and `zbot daemon setup`
