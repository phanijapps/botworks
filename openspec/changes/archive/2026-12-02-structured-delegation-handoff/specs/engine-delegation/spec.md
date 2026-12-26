## MODIFIED Requirements

### Requirement: Delegated runs share the root's tool plane

A delegated child SHALL inherit its immediate parent's permitted tool plane, including available builtins, memory, ward file/shell, and live MCP tools. Runtime availability and host policy still apply. An omitted allowlist SHALL inherit, an explicit empty one SHALL offer no tools, and a nonempty list SHALL only narrow access. Existing role and depth restrictions still apply.

#### Scenario: A research child can search
- **WHEN** the root has MCP search tools mounted and delegates a research task
- **THEN** the child is offered those tools and its web searches appear as its own attributed tool calls

#### Scenario: A nested child cannot regain excluded tools
- **WHEN** a parent cannot use a mounted shell, CLI, or programmatic tool mechanism and its child requests it in its allowlist
- **THEN** the mechanism is not offered and cannot be used through delegation

### Requirement: The fold-back carries deliverable receipts

For hosted ward runs, Karta SHALL include structured existence receipts for delegated output paths (relative paths or bare filenames with alphabetic extensions, not URLs) without treating existence as proof of creation. It SHALL mark paths escaping the ward, including through symlinks, as not verified. It SHALL NOT append ward file receipts without a ward.

#### Scenario: Missing deliverables are visible to the root
- **WHEN** a child claims files it never wrote and they are absent from the ward
- **THEN** the handoff lists each named path as not on disk, and the root can assess the report without spending steps on verification

#### Scenario: A bounded result has both present and missing receipts
- **WHEN** the child's answer needs a preview and the named path receipts fit in the handoff
- **THEN** every receipt stays alongside the summary and outcome on live handoff and replay

#### Scenario: The named file receipts do not all fit
- **WHEN** host file receipts exceed the handoff budget
- **THEN** the handoff flags omitted detail and gives the owning execution an approved reference to the full local result and host checks

#### Scenario: A pre-existing file is not proof of a write
- **WHEN** a named output path exists but the runtime observed no write attributable to the child
- **THEN** the receipt records existence, not creation

#### Scenario: Karta observes a ward tool write
- **WHEN** the child writes a file using the ward write tool and it is still present at handoff
- **THEN** the receipt distinguishes that observed write from bare existence
