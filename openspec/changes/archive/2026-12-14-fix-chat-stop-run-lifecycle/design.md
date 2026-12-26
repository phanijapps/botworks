---
id: openspec.changes.archive.2026-12-14-fix-chat-stop-run-lifecycle.design
title: Fix chat stop run lifecycle — design
type: change
area: openspec
status: archived
summary: The composer uses the same live flag for the local send lifecycle, live narration, and Stop.
tags: [openspec, wards, prompts, chat]
updated: 2026-12-19
---
# Design

## Context

The composer uses the same live flag for the local send lifecycle, live narration, and Stop. On desktop, another client can update the same session through a browser, the API, or a schedule. In addition, a session's history can be marked completed while a newer turn is running. The execution store reuses the root ID across turns.


### Reproduction

On a fresh local product instance, create a research session and open it without sending a message. The create response reports `status=created` with no `run` field. The immediate roster refresh reports `status=created` and `run=running`, and Chromium displays Stop run. Once the five-second reconciliation grace window has passed, the next roster read clears `run` and marks the root interrupted. The transcript contains zero messages. No model request is required to reproduce this.

## Goals / Non-Goals

**Goals:** Publish accurate, per-attempt cancellation state and have the composer track it across refreshes, reconnects, and navigation. Keep existing session identity, draft handling, and steering behavior.

**Non-Goals:** Change when transcripts are persisted or add cancellation support to ordinary Quick Chat exchanges.

## Decisions

1. **Separate session creation from run admission.** Persist the new session, title, agent, and ward without opening a running root. Open or reopen the root in the execution path that owns the submitted work. Review early admission, the original-intent claim, first-message processing, and failure cleanup for assumptions about a pre-existing root. Legacy empty sessions remain readable and reusable. Their old execution rows provide history and cannot activate Stop.
2. **Use the owner that can actually stop the run.** Keep a short composer starting state after a valid Send. Offer Stop when the daemon has registered a cancellable run for the selected session. The durable root, draft, generic roster flag, pending HTTP response, and old timeline frames cannot establish that condition on their own. A fresh state lookup covers direct opens and reconnects. Use current-run events and reconciliation to cover external starts and ends, including interrupted and partial outcomes. Clear the control promptly when current-run evidence becomes terminal or liveness becomes unknown. A final response may still be reconciling in the transcript.
3. **Identify each attempt separately.** An additive, opaque run identifier comes from the live cancellation owner and changes with each new attempt. A Stop request from the composer supplies that identifier. Compare the identifier and capture the cancellation target atomically so a late request cannot stop a newer run on the same session. Keep existing unguarded API calls compatible. A guarded request for a terminal or superseded run returns a conflict and triggers a state refresh.
4. **Keep pending UI state local to its attempt.** Allow one outstanding stop request. Present a non-interactive stopping state after acceptance until that run ends. On a failed request, offer retry only when fresh state confirms the same run is still cancellable. Refresh after a lost response. Ignore stale UI updates after a session switch or newer attempt. Preserve the draft and current keyboard behavior. Existing steering stays available when supported by the active run.

## Risks / Trade-offs

Stable run identity is needed because the existing root execution ID is reused. Add the new session-state and cancel fields in OpenAPI, regenerate clients, and retain the existing session lifecycle fields for their current consumers. During preflight or engine admission there can be a brief starting state with neither an enabled repeat Send nor a Stop action. On reconnect, Stop returns when the current owner confirms cancellation is available.
