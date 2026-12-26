# alaya/internal/recalleval

The recall evaluation harness: golden fixtures (queries with expected
records and floors), a seeded-database runner over the real LadybugDB
driver, and nDCG@10 / MRR@10 metrics. Floors gate recall-affecting
changes (spec alaya-recall).

- The embedding backfill FAILS CLOSED (F-20): fetch/embed/save errors
  abort the run — a passing score must mean the vector lane ran.
- F-30 IS CLOSED (memory-recall-embeddings): the vector lane ranked by
  insertion (the index's rows were never sorted) and MMR swamped the
  fused relevance — both fixed; `vector_cases` are paraphrases with no
  lexical overlap with their expected records, floor 0.5 each.
- **Real mode is opt-in by the task, never by cache presence**:
  `ALAYA_RECALL_REAL=1` (`task test:alaya:recall:real`) runs the real
  model under the home and enforces the vector floors — and FAILS when
  the cache or the runtime is missing; the plain `go test` and `task
  test:alaya:recall` stay on the deterministic fake (budget-safe) and
  report the vector cases as not evaluated. ONE real embedder per test
  process (`sync.Once`), never closed: the runtime's environment is a
  process-wide global and `DestroyEnvironment` unloads the library under
  live sessions.
- Test doubles inject via `runWithEmbedder(suite, embedder)` (per-test
  injection, no global state — parallel-safe); `backfillEmbeddings`
  takes the seam interface so each stage is deterministically poisonable.
