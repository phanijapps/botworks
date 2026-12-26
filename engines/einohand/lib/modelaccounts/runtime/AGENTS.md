# ChatGPT account runtime

Owns per-registration renewable session admission, revocation, quota pause and
generation-bound request leases. The registration store owns durable metadata
and protected tokens. The provider store receives a passive account source;
only explicit model-catalog or inference calls acquire a renewable lease.
No UI, daemon or Eino imports.
