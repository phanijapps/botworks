# Signoff — memory-browse-exposed

## 1. What shipped
- The four memory browse routes follow the GET policy of every other read:
  the loopback-only refusal (memory-browse D-MB8) is withdrawn by the
  operator's decision — the daemon and the frontend run on `0.0.0.0`.
  `guardBrowse` still sets `Cache-Control: no-store` before any binding
  (also on a request the Host guard rejects); the query is never logged;
  non-validation errors answer fixed messages. Contract **0.5.1**: the
  four 403s document `host_forbidden` only; the `LoopbackOnly` component
  removed; both clients regenerated. The config-plane spec now says what
  the code always did: a loopback default, an explicit wildcard/LAN
  opt-in, a hostname is an error.
- **Accepted risk (recorded)**: on an exposed bind every client that can
  reach the daemon can read the memory corpus without a bearer — exactly
  as it can read sessions, transcripts and chat messages. A bearer-backed
  read policy for a LAN setup remains a follow-up.

## 2. Gate history (zbot-reviewer; findings.md)
- G2 (gpt-6.2-sol): 1 P1 / 4 P2 → folded (the config-plane spec gap; stale
  docs; the overstated protection; the status-only tests; the abbreviated
  delta).

## 3. Verification
- `CONTRACT_CHANGE=1 task verify` exit 0 after the final edit; the server
  tests assert the exposed-bind codes and the foreign-Host case; the
  stack restarted on the final build and the Memory view served the
  operator's graph on `0.0.0.0`.

## 4. Open (follow-ups)
- A bearer-backed read policy (`server.api_token` for reads) for a LAN
  setup that wants one.
