## Context

Playwright inspection at 1440×900 and 390×844 found unrelated chat context consuming desktop space and relationship evidence below the graph. Search unmounts when leaving its tab and record cards prioritize internal recall diagnostics over readable content. The existing GETs already bound recall, entity lists, dossiers, history and relationship contributions, but have no continuation cursors.

## Goals / Non-Goals

- Find a record, follow a connection, verify its source, and return without typing or fetching the same data twice.
- Keep fixed limits on data fetched, detail rendered, and responses retained in memory. Preserve read-only access and current ranking.
- No API revisions, server pagination, global index preload, background polling, layout engine, or graph expansion in this slice.

## Decisions

1. **Workspace layout belongs to the app.** Suppress chat-only chrome on the Memory route without writing panel preferences. The feature owns the Records/Connections split and the selection/evidence layout. Use a side panel at sufficient *container* width; on narrow containers use a dismissible sheet and prioritize the connections list. Preserve focus and the existing accessible row/chip controls. Keep one evidence request owner across breakpoint changes; the triggering row's identity (not its position) owns focus return. The current SVG is a secondary view, not a new interaction model.
2. **State belongs to the workspace, not mounted cards.** Store per-mode query, filters, page, trail and selected IDs independently of rendered content. Render only the active page (12 recall results, entity results, or dossier records at once); use explicit Previous/Next controls within the loaded response. Leave existing wire limits intact. At the visible cap, explain that refining can reveal other matches; do not raise the limit to simulate loading another server page. Keep relationship truncation honest.
3. **One GET per uncached action.** Only the active mode performs reads; health remains the existing workspace entry read. Debounce editable query/filter input, dedupe identical active request keys, and abort superseded requests with a latest-intent guard. A dossier already contains neighbor names, edges and summary: use it directly for highlighting and labels. Fetch a relationship's contributions only when its evidence opens and revision history only on disclosure. A record chip with a stable entity ID opens that dossier directly; use name lookup only if no stable ID is available. A name-only lookup replaces the old dossier while pending; when there is no exact name or alias match, reuse the bounded response as the listing without a second GET or the old trail. Do not walk the graph or fetch related records one by one.
4. **Reuse bounded snapshots in memory.** Keep up to 24 recent successful response entries per workspace, keyed by operation and normalized inputs (including limits). Protect current per-mode navigation state independently of eviction. No persistence, speculative prefetch, or cached errors. Reopen a retained entry without a GET; explicit Refresh invalidates the workspace cache and reloads only the currently visible scope (including selected detail if open). Preserve the displayed result's actual loaded-at timestamp. Returning to a different or evicted target must not show content for the old target.
5. **Content first.** Record cards show a bounded preview and named source where available; expand for full content and diagnostics. In the evidence panel, lead with endpoint names, relation label, cited records and sessions; use the existing unrecorded state rather than inventing evidence.

## Risks / Trade-offs

- Client pagination does not expose unseen server results. True continuation is a separate contract decision; use visible bounded-result copy and refine controls now.
- In-memory reuse trades automatic freshness for fewer calls. Keep explicit refresh and truthful timestamps, and discard the cache at workspace exit.
- Debounced lookup can race a chip click or mode switch. Hold the old response in Playwright and require it to have no effect on the active selection or focus.
- Request counts and DOM caps are deterministic gates; local timing traces are diagnostic, not CI thresholds. Test sparse and dense fixtures and a narrow viewport before evaluating a force layout.
