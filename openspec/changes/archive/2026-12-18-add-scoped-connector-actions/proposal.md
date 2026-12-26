## Why

A lead can receive connector events and send an authorized reply through the original channel. It also needs to query an external account during a run, using a declared operation with independently granted access. Slice 9 proves that path with a simulated provider.

## What Changes

- Add operator-approved action definitions with versioned input and result schemas, declared effects, and per-agent, per-account grants.
- Carry an authorized invocation through the durable worker job protocol and return a typed result to the originating execution.
- Demonstrate a permitted record lookup and a denied record creation. The lookup returns a typed result. The denied write makes zero provider calls.
- Keep successful external writes, live provider actions, Settings, and remote transports outside the Slice 9 proof.

## Capabilities

### New Capabilities

- `scoped-connector-actions` covers action registration, agent authorization, worker execution, and typed result delivery.

## Impact

Extends the connector HTTP contract, local registration, job store and lifecycle, and the run-scoped Karta capability bridge. Keeps the contract language-agnostic and the storage interface independent of the database engine. Existing worker manifests and reply jobs retain their wire behavior.
