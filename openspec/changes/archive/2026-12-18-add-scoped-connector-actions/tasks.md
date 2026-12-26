---
id: openspec.changes.archive.2026-12-18-add-scoped-connector-actions.tasks
title: Add scoped connector actions — tasks
type: change
area: openspec
status: archived
summary: - [x] 1.1 Define action definitions, exact-version negotiation, discriminated action jobs, typed results, and limits in the connector contract and contracts/openapi.yaml.
tags: [openspec, connector, wards, hooks]
updated: 2026-12-19
---
## 1. Contract and registration

- [x] 1.1 Define action definitions, exact-version negotiation, discriminated action jobs, typed results, and limits in the connector contract and `contracts/openapi.yaml`. Regenerate server types and clients with `task codegen`.
- [x] 1.2 Validate operator-approved action definitions and agent, connection, version, and provider-scope grants. Add positive and negative schema fixtures. Confirm the existing Python and Node manifests preserve their reply-only behavior.

## 2. Run bridge, jobs, and results

- [x] 2.1 Wire the run-scoped capability invocation through the daemon. Derive the principal and ward policy from the execution, including delegated callers. Persist one authorized job with canonical identity and limits before returning an admission.
- [x] 2.2 Extend the repository's existing job-store interface for claims, begin, replay, and results. Validate pinned schema versions at every relevant transition. Exercise duplicate admission and reports, unchanged and changed input, capacity, and account isolation.
- [x] 2.3 Apply deadline, cancellation, grant revocation, bounded drain, and result-disclosure checks. Prove that a begun read with no result settles without a second call. Keep effectful reply reconciliation and lifecycle behavior covered.
- [x] 2.4 Return the validated result to the originating execution and emit structured capability status through the existing hook and Timeline path. Check redaction and result size at the worker boundary and in operator-visible status.

## 3. Synthetic proof and review

- [x] 3.1 Count calls at the simulated provider. Prove one permitted read with a typed result and zero work for the denied write. Cover cross-account and delegated-agent denial, malformed output, a lost acknowledgment, and a policy cutoff after claim.
- [x] 3.2 Publish action registration and invocation examples and update the connector spec and product documentation. Run the worker interoperability fixtures, product conformance, and relevant backend checks. Complete read-only review.
