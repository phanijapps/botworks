# Findings — memory-browse-exposed

## The operator's decision (2026-11-30)

"I like 0.0.0.0 for backend and frontend." The daemon and the frontend
run on every interface by choice; the loopback-only refusal of the browse
routes (memory-browse D-MB8, a G1 reviewer finding taken) made the Memory
view unusable on the operator's own machine while every other read —
sessions, transcripts, chat messages — was served there. **D-MB8 is
revised**: the browse routes follow the GET policy of every other read.
What still holds: `no-store` (caching), no query or record in the logs,
fixed messages for non-validation errors, the Host guard on a loopback
bind. **Accepted risk, stated plainly (G2)**: on an exposed bind every
client that can reach the daemon can read the memory corpus without a
bearer — exactly as it can already read sessions, transcripts and chat
messages; `no-store` prevents caching, not direct or DNS-rebound reads.
The operator runs the daemon on `0.0.0.0` by choice and accepts this. A
bearer-backed read policy for a LAN setup that wants one remains a
recorded follow-up.

## G2 — Definition-of-Done review (zbot-reviewer on gpt-6.2-sol, read-only, 2026-11-30)

Verdict: 1 P1 / 4 P2 — all folded.

| # | Sev | Finding | Disposition |
|---|---|---|---|
| 1 | P1 | The config-plane spec required startup to REJECT `0.0.0.0` while the code has always accepted it — the change depended on that gap | **Taken**: a config-plane delta documents the loopback default and the explicit wildcard/LAN opt-in (logged, the guard adapts; a hostname is still an error); no runtime change |
| 2 | P2 | Current docs still said the browse routes are loopback-only | **Taken**: the memory-graph record, `backend/alaya/AGENTS.md`, the handoff — updated; the archived sign-off untouched |
| 3 | P2 | The decision record overstated what remains protected (`no-store` is not a read barrier) | **Taken**: the accepted risk stated plainly — on an exposed bind every reachable client can read the corpus without a bearer, as it can read transcripts; the operator accepts this |
| 4 | P2 | The exposed-bind test checked statuses and headers, not the typed codes; only the loopback case sent a foreign Host | **Taken**: codes asserted (`invalid_input`, `not_found`); a foreign Host on an exposed-bind success case |
| 5 | P2 | The API delta abbreviated the existing requirement's endpoint list and guarantees | **Taken**: the original paragraph retained, the GET policy appended |
