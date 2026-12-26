# Signoff — daemon-parity-2

## 1. What shipped
- **The home reaches every file**: `server.SetHome`; the two resolvers
  that ignored `--home` (and the intent settings via the distillation
  path) use it; `main.go` wires it. The CLI keeps `ZBOT_HOME` as
  belt-and-braces and pins `GO_TOKENIZER` under the home.
- **`chitta.extension_dir`**: absolute or a load error naming the key;
  `chitta.SetExtensionDir` above the exe/cwd walks; the missing-extension
  error names the configured dir and the searched dirs.
- **`POST /api/admin/shutdown`** (CONTRACT_CHANGE=1): 202 `stopping`
  flushed, then the run context's cancel — the SIGTERM path exactly (one
  stop path, two triggers); the mutation guard in front (JSON content
  type required — the body `{}` is required so every client sends it;
  403/415 declared); the `api_token` bearer when set (401); 403
  `token_required` on an exposed bind without a token. `zbot daemon stop`
  → "no longer answering", the token hint on 401/403.
- **Caches under the home**: the embedding model at
  `<home>/data/cache/fastembed` (`chitta.EmbedModelDir`; `embed-setup
  --home` through `config.ResolveHome` warms it); the tokenizer library's
  dir pinned by the launcher (`GO_TOKENIZER`) — the partially-closed
  residual.
- The manifest: three gaps closed, one narrowed ("PARTIALLY closed").

## 2. Gate history (zbot-reviewer; findings.md)
- G1 (plan): 2 P1 / 7 P2 → fixed (the dead `tokenizer.CachedDir` line; the
  exposed-bind hole).
- G2 (DoD): 1 P1 / 7 P2 → fixed (the un-updated manifest; 415 declared
  and the body required; the admin stop as the root cancel; the explicit
  flush). The tree-vs-diff check caught a `flagInherited`/`flagString`
  slip that `task verify` also failed before the fix.

## 3. Test evidence
Server: the home across four paths; the shutdown's five layers (202 +
callback once; 415 and 403 by the guard; 401 with a token; 403 on an
exposed bind). Config: the key parses, relative fails naming it. The CLI:
stop's three cases; `childSpecFor` carries `GO_TOKENIZER`. The suite +
lifecycle tests under `-race`: `daemon stop` through the contract → gone;
`--home` alone reaches every file (no `ZBOT_HOME` in the child's env);
`extension_dir` proven with a negative that names the missing extension; a
CLI-launched daemon's tokenizer dir under the home and none under the fake
HOME's `~/.cache`.

## 4. Verification
`CONTRACT_CHANGE=1 task verify` with the dev stack stopped, 2026-11-29
22:52, on the final tree: gates OK; codegen ×2 zero drift; vet/gofmt;
golangci 0; Go suite under `-race`; budget **31.8 s** (at its edge — the
operator's 33 s call stands); the conformance suite under `-race`
(apiconformance 7.1 s, cmd/zbot 18.8 s incl. the lifecycle tests); chitta
LadybugDB; build; svelte-check 0; unit 63/63; Playwright 178. Exit 0.
Stack restarted.

## 5. Archive + audit
`openspec archive daemon-parity-2 -y`; `api-contract` ADDED (the shutdown
endpoint, 4 scenarios); `cli` MODIFIED ("Daemon lifecycle" gains stop);
`config-plane` ADDED (2 requirements, 5 scenarios);
`openspec validate --specs`.

## 6. Accepted limitations
- A directly launched `zbotd` still creates an EMPTY `~/.cache/tokenizer`
  at the tokenizer library's init (nothing is written there); vendoring
  that init is the follow-up. The embedding cache moved: run `task
  setup:chitta` once more after upgrading.
- An open event stream holds the stop to the 5 s grace and the process
  exits 1 (pre-existing SIGTERM behavior); draining streams so the exit
  is 0 is deferred.
- The setup tool warms the default embedding model only (pre-existing).
