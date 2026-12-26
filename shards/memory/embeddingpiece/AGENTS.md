# embeddingpiece

The memory embeddings producer as a compose piece: the ONNX + fastembed
worker that gives alaya its vector lane.

The producer is a **chain of preconditions** — the configured model maps to
an artifact, the model cache is warm, the ONNX runtime is provisioned, the
embedder initializes, a smoke embedding succeeds — and the daemon never
downloads. Any miss leaves the producer OFF with a typed reason code.

- **On** SUCCEEDS whether or not the producer is on: "off, with a reason"
  is a valid, honest state the product chose (keyword + graph recall cover
  the gap). It publishes the resulting `EmbeddingStatus` on the
  `"embeddings"` slot; the health surface reports it. On success it
  attaches the embedder and starts the worker.
- **Off**: `StopEmbedWorker` — a real drain (closes stop, waits for done).
  Idempotent with the memory piece's Close, which stops the same worker;
  the order of the two undos does not matter.
- **Needs**: the memory slot. No Configure seam — the preconditions are
  pure checks over the home and config; this piece IS the recipe.

Tests: an unprovisioned machine is Active with the cold-cache reason (never
Failed, never a download); sleeps until memory is live; re-evaluates when
memory is replaced.
