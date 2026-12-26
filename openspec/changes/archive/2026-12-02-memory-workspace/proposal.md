## Why

Memory competes with the chat rail for space, and relationship evidence opens below the neighborhood. Search also loses the user's place when switching to Graph. The first slice should improve the lookup-to-evidence flow without making browsing more expensive.

## What Changes

- Give Memory its own workspace: Records and Connections, with a dedicated evidence panel on wide layouts and a dismissible evidence sheet on narrow layouts.
- Keep the current search or connection trail when switching modes. Present scannable record previews and human-readable endpoints; put recall diagnostics behind a disclosure.
- Keep the existing API bounds. Page loaded results locally, fetch detail and history on demand, and reuse recent responses within the workspace instead of fetching them again on every selection or tab switch.
- Defer an interactive or force-directed graph, whole-graph loading, and server-side continuation cursors. The current API returns bounded results, not cursor pages; the workspace must not pretend a local page is a page of the full corpus.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `memory-browse`: Dedicated workspace, retained navigation, adjacent evidence, and bounded progressive browsing.

## Impact

Frontend app shell and `features/memory`, Playwright and unit coverage, and product documentation. No daemon, API contract, storage, recall ranking, or dependency changes.
