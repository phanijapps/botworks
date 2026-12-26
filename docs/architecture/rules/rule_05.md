---
id: docs.architecture.rules.rule_05
title: The edges are gated
type: rule
area: architecture
status: active
summary: The edges are gated (client-conformance, cli-foundation): (a) the shell's preferences are a server-only leaf — daemon/uiprefs is imported only under daemon/{server,uiprefs,apiclient} — today only d…
tags: [rules, testing]
updated: 2026-12-23
rule_id: "5.5"
legacy_path: docs/ENGINEERING_RULES.md
---
# The edges are gated

The edges are gated (client-conformance, cli-foundation): (a) the
   shell's preferences are a server-only leaf — `daemon/uiprefs` is
   imported only under `daemon/{server,uiprefs,apiclient}` — today only
   `daemon/server` does (`daemon/cmd/zbotd` and the product's root are in
   the ban), and preferences filenames `appearance.yaml`, `layout.yaml`, `ui.epoch`
   and the legacy `ui.yaml` appear in no Go file outside
   `daemon/{uiprefs,server,apiclient,apiconformance}`
   (the generated client's doc comments carry the contract's text; the
   conformance suite may NAME the file to assert it was not written — a
   `Stat`, never an open); (b) clients are contract-only — every
   `cmd/<name>` other than `zbotd` — today `agent-jk/cmd/zbot` — imports
   the daemon only through `daemon/apiclient/…` (the generated client and
   its `sse` decoder, any file) and, in `_test.go` files only,
   `daemon/apiconformance` (the suite the client's tests run); the cmd's
   own subtree is allowed; the
   plugin zone is included (`alaya`, `distiller` own data under `~/.zbot/`
   too). The match is on the import TOKEN, so a trailing comment naming an
   allowed package cannot hide a violation. Three path-anchored greps;
   comments that do not quote the name, and generated type names, cannot
   match. **[gate]**
   *Why:* "same behavior" across web, desktop, CLI and future A2A peers
   is a property of there being one implementation; the gate is "one
   process owns `~/.zbot/`" made mechanical for every `cmd/` (the one-shot
   `tools/` mains are out of scope by 1.1/4.1). The general dependency graph
   (the root `AGENTS.md`'s Repository Map) stays the reviewer's — a tier table would rot.
   In the new tree (09) the rule is a GATE ROW for the CLI,
   `agent-jk/cmd/zbot`: its PRODUCTION closure under `zbot/` names the
   generated client (`zbot/daemon/apiclient`) and itself — never a shard,
   never the server (`scripts/gates.sh` rule 5.5; an empty
   measurement fails; a planted shard import fails by name). The test
   closure may add `daemon/apiconformance`, the fixture that drives a
   daemon through the same client.
