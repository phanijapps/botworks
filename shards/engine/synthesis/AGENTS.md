# synthesis

Runs explicit, tool-free synthesis attempts from one failed goal attempt's
bounded, post-hook-approved projections. It never reads raw audit results,
ward files, child transcripts, or invokes research tools. The server owns
session admission; this package owns attempt events, cancellation, and the
provider call. Provider credentials are resolved in memory and never logged.

Recovery model calls have no implicit wall-clock deadline. The detached attempt
is tracked by session and remains explicitly cancellable. Daemon shutdown
rejects new attempts, cancels active attempts and waits for cleanup. A slow
model call emits a durable waiting event with elapsed time; it is not canceled
or claimed to have received mid-call steering.

The model receives the original goal, retained user instructions including
in-run steering, and the current goal as untrusted data. A matching-text flag
identifies the original purpose without claiming message-level provenance.
A missing recorded original stays explicitly unknown, not inferred from the
first surviving message. Authorized evidence is
retained exactly; a reconstruction limit, unsupported text encoding or
model-context overflow stops the retry.

Production recovery requires a host-recorded native fetch receipt for each
source. Registry, source identity, freshness and ward policy are checked at
model admission and again during the atomic result commit. Legacy projections
without receipts are excluded; a ward that cannot be reauthorized fails closed.
