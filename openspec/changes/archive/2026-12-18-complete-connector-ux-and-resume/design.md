---
id: openspec.changes.archive.2026-12-18-complete-connector-ux-and-resume.design
title: Complete connector ux and resume — design
type: change
area: openspec
status: archived
summary: The language-independent Connector Spec v1 remains the worker wire contract.
tags: [openspec, connector, hooks, providers]
updated: 2026-12-19
---
# Delivered design record

The language-independent [Connector Spec v1](../../../../docs/architecture/design/connector-spec-v1.md) remains the worker wire contract. [Connector UX Spec v1](../../../../docs/architecture/design/connector-ux-spec-v1.md) records metadata, readiness, configuration, association, version maintenance and mobile operator constraints. [Connector lifecycle and automatic resume](../../../../docs/architecture/design/connector-resume-policy.md) records durable intent, ownership, fresh authority and failure handling.

The desktop local operator uses the generated daemon contract. Package review does not execute code. The daemon stores verified source anchors with registration and keeps persistent startup approval and cutoffs in its existing lifecycle ledger adapter. Worker lifetimes are fenced independently. A scoped mobile browser can request a current-lifetime activation without creating desktop startup authority.

For connections with one account, the installed workspace shows the connector icon, display name and effective status on one row. App settings are reachable in the same detail tabs as Manage and Usage guide. Mobile approval is contextual and appears only for active requests or approvals.

Direct Karta invocation and the Bash bridge share the same action runner, authorization, hooks and receipt ledger. The shipped managed automatic-start profile is Linux local read-action workers. Manual managed startup remains available on supported Unix platforms. The BSD guardian was cross-compiled for Darwin arm64, and its automatic recovery remains unqualified.

Live providers, general dependency installation, live credentials and callbacks, broader effectful actions, inbound delivery retry and alternate transports remain future work.
