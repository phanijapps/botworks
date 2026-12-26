# alaya-tools

## MODIFIED Requirements

### Requirement: Remember tool semantics

`memory_remember` batches SHALL be bounded and validated all-or-nothing.
Normalized content SHALL be NFC, casefolded, whitespace-collapsed — the
same normalization as entity names. Merge, confirmation, and replay
behavior SHALL follow the evidence and confirmation semantics in the
alaya-contracts capability (dispositions `created`, `merged`,
`ignored_superseded`).
A rejected batch's error SHALL name the accepted shape: an unknown top-level field SHALL name the fields the payload takes; a missing or mis-shaped `observations` SHALL name the key and the array of `{kind, content}` objects under it.

#### Scenario: Exact duplicate merges, not duplicates
- **WHEN** an observation's subject, kind, and normalized content exactly match an active record, from distinct evidence
- **THEN** the disposition is `merged`, confidence converges per the contracts formula, `mention_count` and `last_confirmed_at` advance, and no duplicate record is created

#### Scenario: Invalid observation rejects the batch
- **WHEN** a batch contains one observation with an unknown enum value
- **THEN** the whole batch fails with `invalid_input` and no records are written

#### Scenario: Mentioned entity auto-links
- **WHEN** an observation references `Postgres` and an entity with alias `postgres` exists
- **THEN** the stored record lists that entity's id without any explicit entity argument

#### Scenario: The rejection names the shape
- **WHEN** a batch is sent as `{"kind":"observation","content":"x"}`, or as `{}`
- **THEN** the `invalid_input` error names `observations` — for the unknown field, the fields the payload takes; for the missing batch, `{"observations":[{"kind":"fact","content":"…"}]}` — and no records are written
