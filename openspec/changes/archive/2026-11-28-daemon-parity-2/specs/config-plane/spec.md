# config-plane

## ADDED Requirements

### Requirement: Chitta extension directory
`config.yaml` SHALL accept `chitta.extension_dir` — an absolute path to the directory holding the vendored LadybugDB extension files — and the daemon SHALL load them from there first, before looking next to its own executable and in the working-directory walk. A relative value SHALL be a load error.

#### Scenario: A daemon installed away from the checkout
- **WHEN** `chitta.extension_dir` names the directory that holds `libfts.lbug_extension` and `libvector.lbug_extension`
- **THEN** the daemon starts from any working directory and its recall pipeline has both lanes

#### Scenario: Relative is an error
- **WHEN** `chitta.extension_dir` is a relative path
- **THEN** config loading fails with a message naming the key

### Requirement: Derived caches live under the home
The daemon's embedding model cache SHALL live under the daemon home's data directory (`<home>/data/cache/fastembed`), never under the user's `~/.cache`, and the setup tool SHALL warm it there. The tokenizer library creates its cache directory at its own package init; `zbot daemon start` SHALL pin it under the home through the library's environment variable, so a daemon the CLI launches leaves nothing under `~/.cache`.

#### Scenario: The embedding cache follows the home
- **WHEN** the daemon runs with `ZBOT_HOME` set to a fresh directory
- **THEN** the embedding model cache is looked up under `<home>/data/cache/fastembed` and nothing of the daemon's is written under `~/.cache/fastembed`

#### Scenario: A CLI-launched daemon leaves no tokenizer trace
- **WHEN** `zbot daemon start --home <dir>` launches the daemon
- **THEN** the tokenizer library's cache directory is created under `<dir>/data/cache/tokenizer` and not under `~/.cache`

#### Scenario: The setup tool warms the same place
- **WHEN** the embedding setup tool runs with the same home for the default embedding model
- **THEN** the daemon finds the warmed model there and its embedding producer is on
