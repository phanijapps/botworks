# Acceptance — 12-ort-runtime-pin

Exactly five, each a command. Each FAILED on `main` before implementation
(recorded below); each must pass on the branch; the one-shot must print
`ALL ACS MET`.

- [ ] **AC1 — The pin follows the binding, by test.** The drift test runs
  and passes inside the shard.

```bash
( cd shards/memory && CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestORTPinFollowsTheBinding' ./alaya/ 2>&1 | grep -q '^--- PASS: TestORTPinFollowsTheBinding' ) && echo "AC1 MET"
```

- [ ] **AC2 — The digests are the real artifacts'.** The env-gated fetch
  test downloads the pinned package, verifies both digests, extracts.

```bash
( cd shards/memory && ALAYA_ORT_FETCH=1 CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestORTFetchMatchesPinnedDigests' ./alaya/ 2>&1 | grep -q '^--- PASS: TestORTFetchMatchesPinnedDigests' ) && echo "AC2 MET"
```

- [ ] **AC3 — The provisioned runtime loads through the binding.** After
  `task setup:alaya`, the real-load test initializes ORT with the cached
  runtime (no skip).

```bash
( task setup:alaya >/dev/null 2>&1 ) && ls "$HOME"/.zbot/data/cache/onnxruntime/1.31.0/*/libonnxruntime.so.1.31.0 >/dev/null \
&& ( cd shards/memory && ALAYA_ORT_PROVISIONED=1 CGO_ENABLED=1 GOWORK=off go test -count=1 -v -run 'TestProvisionedORTRuntimeInitializes' ./alaya/ 2>&1 | grep -q '^--- PASS: TestProvisionedORTRuntimeInitializes' ) && echo "AC3 MET"
```

- [ ] **AC4 — The product turns semantic recall on.** Started in a
  throwaway home whose model cache is the operator's, it logs no
  "embedding producer off".

```bash
( task build:agent-jk >/dev/null 2>&1 ) && H=$(mktemp -d) && V=$(mktemp -d) && P=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])') \
&& mkdir -p "$H/data" && ln -s "$HOME/.zbot/data/cache" "$H/data/cache" && printf 'engine: eino\nserver:\n  address: 127.0.0.1:%s\nwards:\n  vault_root: %s\n' "$P" "$V" > "$H/config.yaml" \
&& ( ./agent-jk/bin/agent-jk -home "$H" > /tmp/ort-product.log 2>&1 & echo $! > /tmp/ort-product.pid ) && sleep 20 \
&& curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$P/healthz" | grep -q 200 && ! grep -q 'embedding producer off' /tmp/ort-product.log \
&& kill -TERM $(cat /tmp/ort-product.pid) && sleep 2 && ! kill -0 $(cat /tmp/ort-product.pid) 2>/dev/null && rm -rf "$H" "$V" && echo "AC4 MET"
```

- [ ] **AC5 — The record.** The docs and spec say what changed; `task
  verify` is green with the new tests inside.

```bash
grep -q 'onnxruntime_go' shards/memory/alaya/ort.go && grep -q 'follows the binding\|follow the binding' shards/memory/AGENTS.md && grep -q 'setup:alaya' README.md \
&& ( export PATH="$HOME/go/bin:$PATH"; openspec validate 12-ort-runtime-pin 2>&1 | grep -q 'is valid' ) \
&& ( task verify >/dev/null 2>&1 ) && echo "AC5 MET"
```

One-shot (from the repo root):
```bash
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
( cd shards/memory && go test -count=1 -v -run 'TestORTPinFollowsTheBinding' ./alaya/ 2>&1 | grep -q '^--- PASS: TestORTPinFollowsTheBinding' ) && \
( cd shards/memory && ALAYA_ORT_FETCH=1 go test -count=1 -v -run 'TestORTFetchMatchesPinnedDigests' ./alaya/ 2>&1 | grep -q '^--- PASS: TestORTFetchMatchesPinnedDigests' ) && \
( task setup:alaya >/dev/null 2>&1 ) && ls "$HOME"/.zbot/data/cache/onnxruntime/1.31.0/*/libonnxruntime.so.1.31.0 >/dev/null && ( cd shards/memory && ALAYA_ORT_PROVISIONED=1 go test -count=1 -v -run 'TestProvisionedORTRuntimeInitializes' ./alaya/ 2>&1 | grep -q '^--- PASS: TestProvisionedORTRuntimeInitializes' ) && \
( task build:agent-jk >/dev/null 2>&1 ) && H=$(mktemp -d) && V=$(mktemp -d) && P=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])') && mkdir -p "$H/data" && ln -s "$HOME/.zbot/data/cache" "$H/data/cache" && printf 'engine: eino\nserver:\n  address: 127.0.0.1:%s\nwards:\n  vault_root: %s\n' "$P" "$V" > "$H/config.yaml" && ( ./agent-jk/bin/agent-jk -home "$H" > /tmp/ort-product.log 2>&1 & echo $! > /tmp/ort-product.pid ) && sleep 20 && curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$P/healthz" | grep -q 200 && ! grep -q 'embedding producer off' /tmp/ort-product.log && kill -TERM $(cat /tmp/ort-product.pid) && sleep 2 && ! kill -0 $(cat /tmp/ort-product.pid) 2>/dev/null && rm -rf "$H" "$V" && \
grep -q 'onnxruntime_go' shards/memory/alaya/ort.go && grep -q 'follow' shards/memory/AGENTS.md && grep -q 'setup:alaya' README.md && openspec validate 12-ort-runtime-pin 2>&1 | grep -q 'is valid' && \
( task verify >/dev/null 2>&1 ) && echo "ALL ACS MET"
```
