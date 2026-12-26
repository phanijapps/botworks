## REMOVED Requirements

### Requirement: The Memory view

**Reason**: memory-browse-exposed — the loopback-only refusal (D-MB8) is replaced by the GET policy of every other read, by the operator's decision (the daemon and the frontend run on `0.0.0.0`). The requirement is re-added below with that one clause and scenario changed.

**Migration**: none for clients — the routes answer 200 where they answered 403 `loopback_only`; nothing else changes.

## ADDED Requirements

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
