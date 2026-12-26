# Proposal: memory-browse-exposed — the browse routes follow the GET policy

## Intent

`memory-browse` (archived 2026-11-29) made its four read routes
**loopback-only** (D-MB8): on a daemon bound beyond the loopback they
answer 403 `loopback_only`. The operator runs the daemon AND the frontend
on `0.0.0.0` by choice ("I like 0.0.0.0 for backend and frontend") — so on
the operator's own machine the Memory view is refused while every OTHER
read (sessions, transcripts, chat messages — at least as sensitive) is
served. That is incoherent with the product's existing posture: the GET
policy has no bearer, the Host guard protects loopback binds, an exposed
bind is the operator's explicit trust decision (`config.go`: "the operator
owns that trust decision").

This change aligns the browse routes with that policy: **open on an
exposed bind like every other read**. Everything else stays: `Cache-Control:
no-store` on every response, the query never logged, no driver words, typed
binding failures. D-MB8 is revised by the operator's decision.

## What changes

- `guardBrowse` keeps the `no-store` header and drops the `loopback_only`
  branch; the Host guard (`host_forbidden` on a loopback bind) applies as
  to every route.
- Contract 0.5.0 → 0.5.1: the four routes' 403 documents `host_forbidden`
  only; the `LoopbackOnly` response component is removed; both clients
  regenerated.
- Tests: an exposed bind serves the browse routes with `no-store` (the
  server test flips); the conformance scenario unchanged.
- Docs: `cli.md`, `product-context.md`, the memory-browse capability's
  requirement text (the "loopback-only" clause removed).

## Out of scope

A bearer-backed read policy for LAN clients (still a recorded follow-up);
mutations on an exposed bind (unchanged: the token when configured).
