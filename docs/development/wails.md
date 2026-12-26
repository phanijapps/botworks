---
id: docs.development.wails
title: Wails: the desktop window
type: narrative
area: development
status: active
summary: The desktop window is a client: it launches the product beside it, shows its UI, takes it down with the window, and reaches the daemon only through the generated client.
tags: [wails, desktop, rules]
updated: 2026-12-23
---
# Wails: the desktop window

`desktop/` is a Wails v3.1.0 webview named `karta` — **a client, and only a client**. Its substance is `sidecar/`, the process manager (plain Go, tested headless): it launches the product binary (`agent-jk`) beside the window, shows "Starting Botworks" until `GET /healthz` answers through the generated client, then the UI the product serves, and takes the product down with the window. It hosts no agent runtime of its own. `main.go` is thin; `desktop/bin/karta -h` parses its flags before any window exists.

## What may import what

The window's closure is exactly itself and `zbot/daemon/apiclient` (rule 6.5, both directions, plant-falsified). Inside the SPA, every `@wailsio/runtime` call stays behind `src/shared/platform/` — nothing else may import Wails APIs — which is what lets the same UI run in a browser and in the WebView. `vite.config.ts` listens on `WAILS_VITE_PORT` (9245 by default) with `strictPort`.

## Building and testing

- `task build:desktop` builds `desktop/bin/karta` (`-tags gtk3` on Linux — the GTK3/WebKitGTK stack) with the product and its run-bridge client beside it, after the UI is built and embedded (`-tags embedui`).
- `task test:desktop` — three layers, headless: the sidecar's tests against a fake product (`-tags nogui`, `-race`); the real product started through it in a throwaway home (`/healthz`, `GET /` serves the shell, `Stop` closes the port); and the real webview engine on an Xvfb the test starts (`-tags webkit`, `TestWindowParity`), with a planted regression it must see. It skips where no Xvfb exists and never uses the operator's screen. The window itself is the operator's check: `task build:desktop && ./desktop/bin/karta`.

## The rules

[Wails APIs only inside the platform adapter](rules/rule_14.md); [the window is a client](../architecture/rules/rule_13.md).
