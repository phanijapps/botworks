---
id: openspec.changes.archive.2026-12-18-add-telegram-bot-connector.design
title: Add telegram bot connector — design
type: change
area: openspec
status: archived
summary: Use one explicitly registered connection per Telegram bot and one active poller per bot.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
## Design

### Identity and setup

Use one explicitly registered connection per Telegram bot and one active poller per bot. Resolve the bot's numeric identity with `getMe`. A token rotation must resolve to the same bot to reuse the connection. A different bot needs a new connection and grants. Keep the token in the platform keyring and approve a scoped handoff to the trusted worker at launch. Use only the fixed Telegram API origin for live requests. Redact token-bearing paths and provider response bodies from diagnostics. Keep provider account readiness separate from polling readiness.

### Inbound

Use `getWebhookInfo` to detect an existing webhook and report an endpoint-mode conflict. Leave the webhook and pending updates intact. Request `message` updates with `getUpdates` and process eligible text in returned order. Operator policy explicitly allows private chats or group and forum chat origins. Ignore unsupported updates and independently identified bot-authored messages. Preserve the numeric bot, chat, topic, sender, message and update identifiers as lossless decimal strings. Scope the event ID to the verified bot connection and derive it from `update_id`. Store chat and optional topic in the source, and the original Telegram message ID in the payload. Karta routes the event to the configured lead using its current operator policy.

Advancing the Telegram offset confirms prior updates. Advance past a supported update only after Karta's retained receipt confirms acceptance, or after an explicit terminal disposition such as a denied source. After a lost response, look up the receipt. If acceptance remains unknown or Karta temporarily refuses the update, pause before acknowledging it or later updates. Resume through an explicit operator action. Keep only minimal poll state, with no general connector payload buffer or automatic inbound resubmission. Slice 12 owns the general buffering and retry policy.

### Outbound

Claim a same-origin reply job and wait for its durable `begin` acknowledgment. Invoke `sendMessage` once for that authorized attempt. Use the stored numeric `chat_id`, optional `message_thread_id`, and `reply_parameters.message_id`. Set `allow_sending_without_reply` to false. Send one plain-text message and reject over-limit or invalid payloads without splitting, truncating, or falling back to another target. Store Telegram's returned message ID as a provider receipt. Report a timeout or lost provider response as `unknown`. Telegram's documented send operation supplies neither a client dedupe key nor a definitive lookup for a lost send response. Uncertainty therefore never authorizes a resend in this slice.

### Rollout

Simulate Telegram behavior and verify both directions with independent bot and chat/topic identities. A live test requires operator approval for the test bot, the allowed chat, and the data and egress path. [Telegram Bot API](https://core.telegram.org/bots/api)

The [simulation worker](../../../../scripts/connectors/telegram_worker.py) accepts credentials privately over stdin and enforces literal loopback origins. It persists a single outstanding update disposition per bot and polls without an offset to observe the queue after restart before confirming a specific update. A failed receipt lookup creates a durable pause. The operator can check the receipt or explicitly discard the named update. A separate outbound loop can complete existing jobs during the pause. The simulator uses the existing Connector Spec v1 surface and tests unknown deliveries without fabricating reconciliation evidence. See the [operator guide](../../../../docs/development/connector-workers.md#run-the-telegram-bot-api-simulator).
