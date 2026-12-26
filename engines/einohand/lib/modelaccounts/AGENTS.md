# Model account registrations

Owns the local ChatGPT registration manifest and protected credential bundle
transactions. No OAuth requests, token refresh, UI, server imports, or model
routing live here. The daemon opens this store under its exclusive home lock.
A missing store is read-only until an authorized enrollment asks for a host ID.
Reserve the provider name before authorization begins; RegisterReserved
consumes the reservation on commit and releases it on failure. The publication
gate fences staged credentials against cancellation just before durable commit.
The oauth/ subpackage owns host-local authorization, not inference.

The manifest is an atomic pointer to immutable, generation-addressed keyring
chunks. Before writing chunks, persist their cleanup reference. After commit,
retire the previous bundle through the same cleanup list. Recovery removes only
unreferenced bundles and never sends credentials or creates account state.

The runtime/ subpackage serializes authorization, token rotation, quota
pauses and disconnects per registration. Durable disconnect intent precedes
remote revocation; boot clears interrupted intents locally without egress.
Passive metadata is available through an immutable published snapshot.
