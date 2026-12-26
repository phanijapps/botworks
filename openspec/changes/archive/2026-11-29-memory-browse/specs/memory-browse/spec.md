## ADDED Requirements

### Requirement: The Memory view

The shell SHALL provide a Memory view as a main-navigation destination, over the browse endpoints through the generated client: a Search pane (records) and a Graph pane (entities), read-only. It SHALL show its freshness and refresh on open and on request; it SHALL NOT push updates live in this slice.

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
