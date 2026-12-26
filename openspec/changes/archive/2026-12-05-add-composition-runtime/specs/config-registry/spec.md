# Spec Delta

## MODIFIED Requirements

### Requirement: Debounced hot-reload

The registry SHALL watch the resolved home's `config.yaml` and `config/**` with fsnotify, coalesce burst events with a debounce window, and reload only the affected entries — added and changed files reload, removed files unregister — notifying subscribers of each entry-level change. Registry notification SHALL be an in-process API, not a timeline event.

Reloads SHALL be reversible and isolated. The registry's reload contract is **per-file error isolation at load, whole-kind replacement at reload**: a file whose new content fails to parse is dropped from its kind (disk truth wins — a broken file is a removed entry) while every other entry in that kind survives; nothing partial from the failed file appears; and the failure is reported with the file's path. Reverting the file restores the entry. The quiescent registry state after any sequence of file edits SHALL equal the state of a cold load of the final config tree, regardless of edit order.

#### Scenario: Edited hook manifest reloads

- **WHEN** a loaded hook manifest file is modified while the watcher runs
- **THEN** the registry reloads that hook and notifies subscribers of the change

#### Scenario: Removed agent unregisters

- **WHEN** an agent spec file is deleted while the watcher runs
- **THEN** the registry unregisters the agent and notifies subscribers of the removal

#### Scenario: Editor save bursts coalesce

- **WHEN** a file write arrives as a burst of create+write events within the debounce window
- **THEN** the registry performs exactly one reload for that file

#### Scenario: A bad file is isolated and reported

- **WHEN** a file's new content fails to parse during reload
- **THEN** that file's entry is dropped, every other entry in its kind survives, nothing partial from the bad file is held, the failure is reported with the file's path, and reverting the file restores the entry

#### Scenario: Edit order cannot change the endpoint

- **WHEN** the same final config tree content is reached through different
  edit sequences while the watcher runs
- **THEN** the quiescent registry equals a cold load of that final content
