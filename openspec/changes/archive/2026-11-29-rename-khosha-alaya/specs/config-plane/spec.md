## MODIFIED Requirements

### Requirement: Alaya extension directory
`config.yaml` SHALL accept `alaya.extension_dir` — an absolute path to the directory holding the vendored LadybugDB extension files — and the daemon SHALL load them from there first, before looking next to its own executable and in the working-directory walk. A relative value SHALL be a load error.

#### Scenario: A daemon installed away from the checkout
- **WHEN** `alaya.extension_dir` names the directory that holds `libfts.lbug_extension` and `libvector.lbug_extension`
- **THEN** the daemon starts from any working directory and its recall pipeline has both lanes

#### Scenario: Relative is an error
- **WHEN** `alaya.extension_dir` is a relative path
- **THEN** config loading fails with a message naming the key

### Requirement: Alaya configuration section

The memory + knowledge configuration SHALL live under the `alaya:` key of `config.yaml` (`provider`, `embedding`, `recall`, `extension_dir`). The loader SHALL remain strict, and a config file carrying a former key — `khosha:` or `chitta:` — SHALL fail to load with a message naming the rename. No alias SHALL exist.

#### Scenario: The old keys name the rename
- **WHEN** `config.yaml` carries a `khosha:` section (or a `chitta:` one)
- **THEN** loading fails with a message that it was renamed to `alaya:`

#### Scenario: The new key loads
- **WHEN** `config.yaml` carries an `alaya:` section with a `recall` block
- **THEN** the daemon starts with those recall settings applied
