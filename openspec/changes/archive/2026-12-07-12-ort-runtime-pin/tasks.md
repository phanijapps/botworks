# Tasks

One pin, three guards, one re-run of the setup. Per commit: the shard green;
the oracle is the product's own startup log after `task setup:alaya`.

## 1. The pin and its guards

- [x] 1.1 Worktree. `ORTVersion` → the binding's version (read from its
  README; 1.31.0 today); `ortPkgSHA`/`ortLibSHA` re-recorded from the real
  download; the comment names the binding it tracks.
- [x] 1.2 The drift test (`ort_pin_test.go`): the binding's README version
  and header `ORT_API_VERSION` vs the pin — fails on any drift, with the
  two versions and the fix in the message. **Planted with the old pin**
  (ORTVersion 1.16.1): `ORTVersion is 1.16.1 but the selected binding
  (onnxruntime_go v1.38.0) targets 1.31.0 (ORT_API_VERSION 31) …`. After the
  review round it fails CLOSED (a failing `go list` is a Fatalf with the
  stderr, never a skip — planted with `GOFLAGS=-json`), and a second test
  checks that the product's and the daemon's build lists select the same
  binding.
- [x] 1.3 The real-load test (presence-gated): loads the provisioned
  runtime and initializes the binding.
- [x] 1.4 The fetch test (`ALAYA_ORT_FETCH=1`): download, verify both
  digests, extract.

## 2. The operator path and the record

- [x] 2.1 `task setup:alaya` re-run on this machine **2026-12-06:** 1.31.0 fetched (the extracted library is 29 MB; the setup verified the digests before writing; 1.16.1 left beside it); the product in a throwaway home with the cache symlinked logged `alaya embedding producer active (BAAI/bge-small-en-v1.5; 0 records awaiting embeddings)` and no "off" line.: 1.31.0 fetched; the
  product started in a throwaway home with the operator's cache symlinked
  logs no "embedding producer off". The window restarted.
- [x] 2.2 `shards/memory/AGENTS.md` **2026-12-06:** also the existing fetcher test (`embed_test.go`) restored the pins by typing the OLD digests — reverting them for every later test in the binary; it restores what it saved now and reads the version from the pin. (how to bump the pin), README (re-run
  setup after a binding upgrade), the `alaya-recall` delta validated.
- [x] 2.3 Each AC verified to FAIL first **2026-12-06:** each AC's block FAILED alone on `main`@`9f07096`; the one-shot printed `ALL ACS MET` (exit 0, 14 min 33 s) on the branch., then pass; the one-shot prints
  `ALL ACS MET`.

## 3. Review and hardening

- [ ] 3.1 Read-only `zbot-reviewer` over the change scope; every P0/P1
  fixed, each finding re-verified by running.
- [x] 3.2 `task verify` green after the fixes — the one-shot printed `ALL ACS MET` (exit 0, 13 min 57 s) after the review round.
- [x] 3.1 Review round (zbot-reviewer: no P0, no P1, ten P2): the drift test
  fails closed (a failing `go list` is a Fatalf with stderr; `GOWORK=off`
  first in the environment) and a second test checks the product's and the
  daemon's build lists; the real-load test restores the binding's global
  library path and asserts the runtime's own version; the root-cause
  narrative corrected from the history (the donor's go.mod carried v1.7.0
  to the end; v1.38.0 first appears in the shard's new go.mod in 04 — the
  resolution is not recorded; "off for a week" was a day); one size for one
  artifact everywhere (≈160 MB package, 29 MB library); `InitializeEnvironment`
  in the spec and proposal; the library digest's Linux-only scope stated;
  the documented bump command is the AC's exact form; two stale typed
  "1.16.1" outside the diff.
