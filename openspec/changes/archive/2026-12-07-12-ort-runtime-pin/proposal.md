# Proposal

## Why

Semantic recall is off on the operator's machine — the window's log carried
the product's line: `alaya embedding producer off: alaya unavailable:
fastembed init: Platform-specific initialization failed: Error setting ORT
API base: 2`. Measured, the cause is a version skew, not an environment
problem:

- `shards/memory/alaya/ort.go` pins the ONNX Runtime the setup downloads at
  **1.16.1** — its own comment says why: "onnxruntime_go v1.7.0: C API
  1.16.1". The digests (`ortPkgSHA`, `ortLibSHA`) are 1.16.1's.
- The Go binding the memory shard now compiles against is
  `github.com/yalue/onnxruntime_go **v1.38.0**` (the shard's new go.mod in 04 selected it; the donor's own go.mod carried v1.7.0 to the end — the resolution is not recorded). Its README: "this library uses version
  **1.31.0** of the onnxruntime C API headers … it will probably only work
  with version 1.31.0 of the onnxruntime shared libraries"; its header
  carries `ORT_API_VERSION 31`. ORT 1.16.1 speaks API 17, so `OrtGetApi(31)`
  returns null and the binding reports `Error setting ORT API base: 2`.

Nothing detects the drift: the setup happily downloads the pinned 1.16.1,
the producer fails at init, and the product degrades to keyword + graph
recall with a log line nobody reads until semantic recall is missed.

## What Changes

1. **The pin follows the binding.** `ORTVersion` becomes the version the
   selected binding names (1.31.0), with its package and library digests
   re-recorded from the real download — never typed from a guess.
2. **A drift test** (`shards/memory/alaya/ort_pin_test.go`, in
   `task test:shards`, fail-closed — `go list` failing is a failure, never a
   skip; it also checks the product's and the daemon's build lists): reads
   the selected binding's README ("uses version X
   of the onnxruntime C API headers") and its header's `ORT_API_VERSION`
   from the module cache and fails unless `ORTVersion` is X and its minor is
   that API version. A binding upgrade without a pin bump now fails
   `task verify` on any machine.
3. **A real-load test** (presence-gated like the real-LadybugDB suite):
   when `~/.zbot/data/cache/onnxruntime/<ORTVersion>/…` exists, the test
   sets the shared-library path and calls `ort.InitializeEnvironment()` — the exact
   call that fails today — so a skew that the drift test's parsing missed is
   still caught on every provisioned machine.
4. **A fetch test** (env-gated, network): downloads the pinned package,
   verifies both digests, and extracts the library — proving the pins are
   the real artifacts' and not a paste.
5. **The operator's path**: `task setup:alaya` fetches 1.31.0 into the
   cache (the 1.16.1 directory is left alone — the loader selects by
   version); the product then reports the producer on. The error the
   operator sees on a future skew names the pin and the binding's API
   version.
6. **The record**: the `ort.go` comment names the binding version it
   tracks; `shards/memory/AGENTS.md` says the pin follows the binding and
   how to bump it; the README's setup step says to re-run
   `task setup:alaya` after a binding upgrade; a delta on `alaya-recall`
   adds the requirement.

Out of scope: a different embedding model, GPU execution providers, and
moving the runtime fetch to the module cache.

## Impact

- `shards/memory/alaya/ort.go` (+ tests), `shards/memory/AGENTS.md`,
  `README.md`, the `alaya-recall` spec; nothing else in the tree moves.
- The operator's machine: `task setup:alaya` once more (a ≈160 MB package —
  every platform's binary; the extracted library is 29 MB), then restart the
  product.
