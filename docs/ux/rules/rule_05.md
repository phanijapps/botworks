---
id: docs.ux.rules.rule_05
title: The Memory view decides nothing on its own
type: rule
area: ux
status: active
summary: Records and connections are read-only; the one pane that acts — Flagged — does so only through a confirmation, and says what it did.
tags: [memory, rules, frontend]
updated: 2026-12-23
rule_id: "ux.5"
---
# The Memory view decides nothing on its own

The Memory view's Records and Connections panes are read-only by construction: they issue only the browse endpoints' GETs. The Flagged pane is the exception the constitution names: it deletes (the bulk forget — hard, permanent) and keeps (one flag removed), the delete behind the shared confirm card, every outcome said on a status line. It is the surface where the dream's flags become the operator's decisions.

Source: the UI constitution, "FSD Import Rules"; the dream's reconcile phase ([knowledge-graph proposal](../../architecture/design/knowledge-graph-proposal.md)).
