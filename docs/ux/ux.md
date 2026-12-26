---
id: docs.ux.ux
title: Design choices to preserve
type: narrative
area: ux
status: active
summary: The choices that must survive any change: contract first, boundaries as interfaces, durable before live, advertised capabilities, one control per job.
tags: [frontend, architecture]
updated: 2026-12-23
---
# Design

These are the design choices to preserve when changing Karta.

| Choice | What it changes in practice |
| --- | --- |
| Contract first | Edit [OpenAPI](../../contracts/openapi.yaml) before changing HTTP or SSE; `task codegen` regenerates bindings. Clients do not bypass the transport seam. |
| Boundaries are interfaces, not imports | [Domain contracts](../../zh/domain) define `AgentEngine` and ward seams. [Product ward tools](../../agent-jk/wardtools) implement the ward side; the engine does not need a product import. |
| Persist the work before streaming it | [Chat event recording](../../daemon/chat/chat.go) appends an event before publishing it. [SSE replay](../../daemon/server/events_handlers.go) reads the same durable record; transient live output is not the history. |
| Advertise only what a run can use | [`karta help`](../../engines/einohand/help.go) derives verbs from the current run’s tool inventory. Withheld tools are not merely hidden in the UI. |
| One production engine, still behind a seam | [Engine wiring](../../daemon/boot/engine_einohand.go) mounts einohand. The interface separates runtime from callers; it does not imply an engine picker. |
| One shell control per job | [App](../../agent-jk/ui/src/app/App.svelte) owns the panel toggles; the [separator](../../agent-jk/ui/src/shared/ui/SplitHandle.svelte) handles resizing. A drawer gets its own close action where the header is unavailable. At 800 CSS px and below, or at up to 1000 CSS px in a short landscape window, navigation and the inspector open as full-screen drawers, leaving the active conversation a single column. The browser Workbench has one header in this layout. |

See [Architecture](../architecture/technical.md) for the current implementation and
[design records](../architecture/design/index.md) for rationale and history.
