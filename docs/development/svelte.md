---
id: docs.development.svelte
title: Svelte in this repository
type: narrative
area: development
status: active
summary: How the SPA is built — Svelte 5 runes, FSD layers, token colours, the generated client — and where each rule lives.
tags: [svelte, frontend, rules]
updated: 2026-12-23
---
# Svelte in this repository

The SPA lives in `agent-jk/ui/` — Svelte 5, TypeScript, Vite, Tailwind, no SSR, its static output embedded into the product binary and served from `/`. It runs identically in a browser (`task dev`) and in the Wails WebView ([wails.md](wails.md)). The authority for everything here is the UI's own constitution, [`agent-jk/ui/AGENTS.md`](../../agent-jk/ui/AGENTS.md); this page is the map.

## The shape

```
src/
  app/         the shell: routing, theme, layout, platform bootstrap
  features/    chat-stream, timeline-tree, config-editor, settings, agents, knowledge, memory, wards …
  entities/    session, agent, memory-fact, timeline-event, artifact
  shared/      the generated API client, the SSE store, the platform adapter, UI primitives, styles
```

Imports go one way — `app → features → entities → shared` — and never across features; what a feature needs from another is passed down by the app as a prop or a callback. The look (`app/appearance.svelte.ts`) and the layout (`app/layout.svelte.ts`, derived through the pure `layout-rules.ts`) are app-owned; `shared/` knows nothing about them.

## Colour

A three-tier token system: primitives (OKLCH ramps) only in `shared/styles/themes.ts` — the registry, measured for WCAG AA (High Contrast 7:1) by a unit test — with `tokens.css` the static fallback kept equal to it. Components reference semantic roles (`--ds-color-*`), never primitives and never literals: `tests/unit/no-literal-colours.test.ts` fails on one. A new colour is a new role in the registry.

## Checks

`task check:frontend` — `svelte-check`, the unit suite (`tests/unit/*.test.ts`: the literal-colour, theme-independence, tokens-fallback, FSD-import and conformance-coverage guards) and the static build — rides in `task verify`. The Playwright suite is `task test:frontend`, explicit. Every spec imports `test` from `./helpers`, which fails a test on any uncaught page error it raised. `task budget:frontend` measures build time and bundle size against dated thresholds (`scripts/ui-budget.sh`); wall-clock is reported, not gated.

## The rules

One per file under [rules](rules/): [the rules index](../rules-index.md) maps every citation. The rest — the shell, agent chats, motion, delegation on the wire, the live evidence scripts — is in the constitution.
