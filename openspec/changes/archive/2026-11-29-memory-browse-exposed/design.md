# Design: memory-browse-exposed

One decision, one line of code. `guardBrowse` (`backend/internal/server/memory_handlers.go`)
keeps its two responsibilities that are about the DATA — `Cache-Control:
no-store` before any binding — and drops the one that was about the
POSTURE (`exposedBind → 403 loopback_only`). The posture is the request
guard's (`guard.go`): a loopback bind refuses a foreign Host
(`host_forbidden`); an exposed bind is the operator's explicit trust
decision and serves reads without a bearer — exactly what sessions,
transcripts and chat messages already do.

- **D-MBX1 Reads follow the GET policy.** The browse routes are as open
  as every other read on an exposed bind. The memory corpus is sensitive —
  so are the transcripts; the product's posture is the operator's bind, and
  this change makes the surface coherent with it. A bearer-backed read
  policy (for a LAN setup that wants one) stays a recorded follow-up.
- **D-MBX2 What stays.** `no-store` on every response (also when the Host
  guard rejects), no query or record in the logs, fixed messages for
  non-validation errors, typed binding failures, the Host guard.
- **D-MBX3 Contract 0.5.1.** The four 403s document `host_forbidden`;
  the `LoopbackOnly` component goes; both clients regenerate.

Tests: the server test's exposed-bind case flips (served, `no-store`, the
malformed request still a typed 400); the Host-rejection case unchanged;
`TestBrowsePolicyBeforeBinding` renamed accordingly. Docs: `cli.md`'s
"Loopback-only" paragraph, `product-context.md`'s sentence, the
memory-browse spec clause. The memory-browse sign-off's D-MB8 is recorded
as revised by this change in `findings.md`.
