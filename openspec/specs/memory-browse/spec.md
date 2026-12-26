# memory-browse Specification

## Purpose

Browsing the memory — the dossier/explore views over the knowledge graph and the records behind them, exposed through the daemon's contract.

## Requirements

### Requirement: Stale answers never render

The Search pane SHALL debounce the query and abort the previous request; every pane SHALL ignore a response that is not the latest; unmounting SHALL cancel in-flight requests.

#### Scenario: A slow earlier query loses
- **WHEN** the operator types "pack" then "package" and the first answer arrives last
- **THEN** only the "package" results render

### Requirement: The states are explicit

The view SHALL render loading, no-match, daemon-unreachable, HTTP-error, semantic-recall-off and semantic-recall-unknown states explicitly; it SHALL never render fixture data and SHALL NOT claim an empty database.

#### Scenario: No memories match
- **WHEN** a query returns no hits
- **THEN** the Search pane says "No memories match" with the active filters and a "clear filters" action

#### Scenario: The daemon is down
- **WHEN** the daemon is unreachable
- **THEN** the view shows "daemon unreachable" with the transport's message and a retry; an HTTP error shows the daemon's typed message instead

#### Scenario: Semantic recall off
- **WHEN** `/healthz` reports the producer off
- **THEN** the view names the reason and notes that results are keyword and graph only; an unreachable health leaves the notice "unknown"

### Requirement: Memories returned by recall are visible in the Work tab

The chat's Work tab SHALL render each successful `memory_recall` call's outcome as the records it returned (content, score, lanes), matched by call id and validated; it SHALL NOT claim the model used them.

#### Scenario: A recall step shows what it returned
- **WHEN** an assistant turn contains a `memory_recall` call and the Work tab renders it
- **THEN** the step lists the returned records as chips with score and lanes; an empty page reads "no memories matched"; a malformed or failed outcome keeps the raw text

### Requirement: Keyboard and screen-reader parity

The view's tabs SHALL follow the APG tabs pattern; the neighbourhood SHALL have an accessible list as the keyboard surface and a persistent status line; focus SHALL follow a re-centre; every colour SHALL be a semantic token.

#### Scenario: The graph without a pointer
- **WHEN** the operator uses only the keyboard
- **THEN** they can move between the anchor and its neighbours, open a neighbour, and go back, and the status line names the centred entity and its neighbour count

### Requirement: Read-only by construction

The view SHALL issue only the browse endpoints' GETs (and `/healthz`); it SHALL offer no edit, delete or decide affordance for records or entities.

#### Scenario: No mutation affordances
- **WHEN** the view is inspected
- **THEN** no control writes to Alaya; the registry's decisions stay on the Knowledge types card

### Requirement: The Memory view works wherever the other reads work

The shell SHALL provide a Memory view as a main-navigation destination, over the browse endpoints through the generated client: a Search pane (records) and a Graph pane (entities), read-only. It SHALL show its freshness and refresh on open and on request; it SHALL NOT push updates live in this slice. It works wherever the other reads work, including a daemon bound beyond the loopback (memory-browse-exposed).

#### Scenario: Search shows what a recall returns
- **WHEN** the operator types "package manager" in the Search pane
- **THEN** it shows the records `GET /api/memory/records` ranks for that query, each as a card with content, kind, confidence, tags, status, provenance and freshness

#### Scenario: A record's provenance is traceable
- **WHEN** a record's card is expanded
- **THEN** it shows who learned it (an agent or the distiller), from which session and when, how many times it was confirmed, its linked entities, and its revision chain when one exists; "Open session" appears only when that session is in the client's list

#### Scenario: A full page says so
- **WHEN** a search fills its limit
- **THEN** the pane states "Top N shown — refine to narrow"

#### Scenario: The Graph pane browses and centres
- **WHEN** the operator opens the Graph pane with no query, picks the root `other`, or opens an entity
- **THEN** the pane lists the first entities of that root, or shows the anchor, its depth-1 neighbourhood (entities and labelled relationships) and the records referencing it; choosing a neighbour re-centres

#### Scenario: Freshness is honest
- **WHEN** the view opens or the operator presses refresh
- **THEN** the data is refetched and an "as of" timestamp is shown; a failed refetch keeps the last data and shows the error

#### Scenario: The view on an exposed bind
- **WHEN** the daemon is bound to `0.0.0.0` and the operator opens the Memory view through the frontend
- **THEN** the panes load as on loopback

### Requirement: The relationship inspector
The Graph pane SHALL let the operator select an edge (chips on neighbour rows, `aria-pressed`) and show an inspector: the verb with its definition and registry status (with an app-callback link to the registry card), the basis mix, the distinct support count, first/last support, and the contributions with their provenance, records as cards and session links when resolvable. A legacy edge reads "evidence not recorded".

#### Scenario: Inspecting an edge
- **WHEN** the operator selects a relationship chip on a neighbour row
- **THEN** the inspector shows the verb's definition and status, "support: 2 sessions", the basis mix and both contributions with their records; the chip is pressed and the drawing highlights the edge

#### Scenario: A legacy edge
- **WHEN** an edge without contributions is selected
- **THEN** the inspector shows its provenance and "evidence not recorded" — never a support count above 1

#### Scenario: Keyboard only, rapid re-selection
- **WHEN** the operator presses → on a neighbour row, Enter on a chip, then quickly selects another chip
- **THEN** focus moves to the chips, the inspector opens, and the second selection's detail replaces the first — the first's late answer never renders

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
