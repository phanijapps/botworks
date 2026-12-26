# engine/retrieval

`karta_fetch_url` and the per-session `SourceIndex`: a bounded,
cancel-aware HTTP(S) GET (timeout + attempts per host, typed errors the
engine turns into model-visible refusals) and the index that remembers
what was fetched so a session can cite a source by id.

`*Retrieval` IS the tool (`Def()` names `karta_fetch_url`). The engine
detects a native fetch by pointer identity with `runInput.retrieval` —
never by a tool-supplied claim — and stamps the result with provenance
(`NativeFetch`, `SourceFetchedAt`, the ward identity).

Moved here from the tools shard with 05: the fetch is an engine-owned
capability the engine recognises by name, not a product tool.

The `SourceIndex` lives per session on the adapter (`newSessionRetrieval`,
bounded to 128 sessions) and is offered only when the goal budget enables
retrieval (`RetrievalTimeoutMS`/`RetrievalAttemptsPerHost` > 0).
