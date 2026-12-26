## 1. Workspace and state

- [x] 1.1 Review the plan against the Playwright walkthrough and the current GET limits before implementing.
- [x] 1.2 Give Memory dedicated shell space without changing saved chat layout; lay out Records, Connections, and responsive evidence.
- [x] 1.3 Keep per-mode query, filters, local page, trail, and selection across tab switches; preserve accessible focus.

## 2. Bounded data and presentation

- [x] 2.1 Add bounded, workspace-scoped successful-response reuse and in-flight deduplication; keep abort and latest-intent protection. Invalidate on explicit refresh, and stamp actual response time.
- [x] 2.2 Render up to 12 loaded results per page without refetching; show a refine hint when a wire limit is reached.
- [x] 2.3 Fetch relationship evidence and record history only on demand. Reuse dossier data for labels and use a direct dossier GET when a chip carries its entity ID.
- [x] 2.4 Lead with record excerpts and readable relationship evidence; disclose full content and recall diagnostics on demand. Update product docs.

## 3. Playwright and performance evidence

- [x] 3.1 Assert request budgets: no inactive pane read or eager history/edge detail, no GET for local page turns or retained revisits, one GET for first edge detail and known-ID dossier, no duplicate active requests, visible-scope refresh only.
- [x] 3.2 Verify desktop and narrow lookup-to-evidence-to-return flows, keyboard focus, a held stale answer, result/render caps, and loading, empty, and error recovery. Run frontend checks.

## 4. Review and hardening

- [x] 4.1 Run read-only zbot-reviewer over the change; fix every P0/P1 and fix or document P2 findings.
- [x] 4.2 Re-run `task verify` green after the final fixes.
