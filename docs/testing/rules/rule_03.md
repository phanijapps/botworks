---
id: docs.testing.rules.rule_03
title: No live network in unit tests
type: rule
area: testing
status: active
summary: No live network in unit tests: external endpoints only via fakes, httptest, or injected factories (see the engine's model seam).
tags: [rules, testing]
updated: 2026-12-23
rule_id: "4.2"
legacy_path: docs/ENGINEERING_RULES.md
---
# No live network in unit tests

No live network in unit tests: external endpoints only via fakes,
   `httptest`, or injected factories (see the engine's model seam).
   **[gate]** (literal-URL convenience calls — `http.Get("https://…")`;
   variable-URL calls, `Client.Do`, and other clients are **[reviewer]**)
   *Scope note:* `http.Get(server.URL)` against an httptest server is the
   sanctioned harness pattern.
