---
id: docs.development.rules.rule_14
title: Wails APIs only inside the platform adapter
type: rule
area: development
status: active
summary: The UI runs identically in a browser and in the WebView; every @wailsio/runtime call stays behind src/shared/platform/.
tags: [wails, rules, frontend]
updated: 2026-12-23
rule_id: "development.5"
---
# Wails APIs only inside the platform adapter

`agent-jk/ui/` runs identically in a browser (`task dev`) and inside the Wails WebView (`task build:desktop`). Keep every `@wailsio/runtime` call behind `src/shared/platform/`; nothing outside that adapter may import Wails APIs. `vite.config.ts` uses `server.port = Number(process.env.WAILS_VITE_PORT) || 9245` with `strictPort: true`; the static output in `agent-jk/ui/dist/` is what the product binary embeds (`-tags embedui`) and serves from `/` after the API routes.

Enforced by the reviewer. Source: the UI constitution, "Wails Integration Rule".
