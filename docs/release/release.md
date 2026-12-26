---
id: docs.release.release
title: Release
type: narrative
area: release
status: active
summary: How Botworks is built, verified and shipped — the binaries, the embedded UI, the oracles a change must pass, and the generated brand.
tags: [release, rules]
updated: 2026-12-23
---
# Release

## What ships

| Built by | Artifact | What it is |
|---|---|---|
| `task build:desktop` | `desktop/bin/karta` | the Wails window (the GTK3/WebKitGTK stack on Linux), with the two binaries below beside it |
| `task build:agent-jk` | `agent-jk/bin/agent-jk` | **the product**: the ward vault bound, the UI embedded (`-tags embedui`, after `build:ui`) |
| `task build:agent-jk` | `agent-jk/bin/karta-bridge` | the run bridge's client |
| `task build:cli` | `agent-jk/bin/zbot` | the terminal client — contract-only |
| `task build:daemon` | `daemon/bin/zbotd` | the headless daemon, no vault |

Binaries are built, never committed. The window launches the product as a sidecar; `task build:desktop && ./desktop/bin/karta` is the operator's own check of it.

## What a change must pass

`task verify` — the backend (`verify:backend`: the gates, codegen and its drift check, gofmt and lint over every module, every module's `-race` tests including the real LadybugDB driver, and the product conformance suite), the UI's checks (`check:frontend`), and the docs gate (`docs:check`). `task test:conformance` is the oracle: it builds the headless daemon fresh and drives every scenario in `contracts/conformance-scenarios.json` through the generated client and SSE; `task test:conformance:product` runs the same scenarios against the product. The Playwright suite (`task test:frontend`) and the window are explicit runs.

## The brand

The display brand is generated from `branding/brand.json` (see [the rebrand workflow](../../branding/README.md)); `task brand:check` verifies the generated assets. The rebrand authorises no API or data migration: code identifiers, daemon and CLI names and `~/.zbot/` storage paths stay as they are.

## Installing

The desktop app's install, update and uninstall notes for macOS and Windows, and running from source on Linux, are in the root [README](../../README.md).

## The release rules

One per file under [rules](rules/).
