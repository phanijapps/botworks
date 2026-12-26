---
id: openspec.changes.archive.2026-12-18-add-telegram-bot-connector.proposal
title: Add telegram bot connector — proposal
type: change
area: openspec
status: archived
summary: Slice 8 will prove a Telegram Bot API text round trip through Karta.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
## Why

Slice 8 will prove a Telegram Bot API text round trip through Karta. An authorized Telegram message starts its configured lead agent, and the final text answer returns to the original message in the original chat or forum topic.

## What Changes

- Verify a bot's identity and provision its write-only bot token through an approved local secret handoff.
- Add a trusted Telegram worker that polls for allowed text messages and submits Connector Spec v1 events.
- Deliver same-origin replies through the existing claim, begin, and result protocol.
- Prove the round trip and refusal cases with a simulated Telegram API before seeking approval for a live test bot.

## Capabilities

### New Capabilities

- `telegram-bot-connector` covers bot setup, inbound text, and outbound same-origin replies.

## Impact

The connector descriptor, provider worker, conformance fixtures, and operator documentation change. The provider edge uses long polling, so Karta stays on loopback. Arbitrary outbound sends, attachments, and webhook mode are future work.
