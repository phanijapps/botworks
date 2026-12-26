## ADDED Requirements

### Requirement: A dedicated Memory workspace

Memory SHALL provide Records and Connections modes without unrelated chat controls or context. It SHALL preserve each mode's query, filters, page, and navigation selection while switching modes within the workspace.

#### Scenario: Return to records after following a connection

- **WHEN** a user opens a connection from a record and returns to Records
- **THEN** the previous query, filters and page are restored without reissuing a request for a retained response

#### Scenario: Read a record preview

- **WHEN** a user reads recall results
- **THEN** scannable previews show content and provenance before technical recall details; full content and recall diagnostics remain available on demand

### Requirement: Evidence stays with its selection

The workspace SHALL show selected relationship evidence alongside the connection controls on wide containers and in a dismissible sheet on narrow containers. It SHALL identify the connection by human-readable names where known and keep keyboard focus tied to the activating connection when evidence closes.

#### Scenario: Inspect on a narrow container

- **WHEN** a user opens a relationship from the connections list on a narrow container
- **THEN** the evidence sheet opens without requiring a scroll past the graph; Escape or Close returns focus to its invoking control or row

#### Scenario: Inspect an edge without recorded evidence

- **WHEN** the selected edge has no recorded evidence
- **THEN** the panel names the connection and explains the absence rather than inventing a supporting record

### Requirement: Bounded lazy browsing

Memory SHALL keep existing request limits, page within loaded lists, request history and relationship evidence only upon opening them, and reuse bounded in-memory responses for identical reads. It SHALL not preload details or issue a new read for a local page change.

#### Scenario: Page through loaded results

- **WHEN** a user advances or returns to a page within the current response
- **THEN** at most 12 records or entities render at once and no daemon read is issued; the UI does not imply that more corpus results were fetched

#### Scenario: Select and reopen evidence

- **WHEN** a user opens an uncached relationship and later reopens it while its response is retained
- **THEN** the first open uses one relationship GET and the second uses none; unrelated edges and histories are not fetched

#### Scenario: Follow a record's known entity ID

- **WHEN** an entity reference already carries a stable entity ID
- **THEN** opening its uncached dossier uses one GET without a separate entity search

#### Scenario: Refresh cached results

- **WHEN** the user requests an explicit refresh
- **THEN** cached responses are invalidated and only the visible scope is reloaded; the freshness indicator reflects when the displayed response was obtained
