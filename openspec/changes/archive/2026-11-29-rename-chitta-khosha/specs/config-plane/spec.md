## MODIFIED Requirements

### Requirement: Khosha extension directory
`config.yaml` SHALL accept `khosha.extension_dir` — an absolute path to the directory holding the vendored LadybugDB extension files — and the daemon SHALL load them from there first, before looking next to its own executable and in the working-directory walk. A relative value SHALL be a load error.

#### Scenario: A daemon installed away from the checkout
- **WHEN** `khosha.extension_dir` names the directory that holds `libfts.lbug_extension` and `libvector.lbug_extension`
- **THEN** the daemon starts from any working directory and its recall pipeline has both lanes

#### Scenario: Relative is an error
- **WHEN** `khosha.extension_dir` is a relative path
- **THEN** config loading fails with a message naming the key

## ADDED Requirements

### Requirement: Khosha configuration section

The memory + knowledge configuration SHALL live under the `khosha:` key of `config.yaml` (`provider`, `embedding`, `recall`, `extension_dir`). The loader SHALL remain strict, and a config file carrying the former `chitta:` key SHALL fail to load with a message naming the rename. No alias SHALL exist.

#### Scenario: The old key names the rename
- **WHEN** `config.yaml` carries a `chitta:` section
- **THEN** loading fails with a message that `chitta:` was renamed to `khosha:`

#### Scenario: The new key loads
- **WHEN** `config.yaml` carries a `khosha:` section with a `recall` block
- **THEN** the daemon starts with those recall settings applied
