# Acceptance Criteria — 09-clients

- [ ] **AC1 — The UI lives in the product and nowhere else.** `frontend/` does not exist; `agent-jk/ui/package.json` does; `task check:frontend` (svelte-check 0 errors + `vite build`, at the new path) → ok; `task build:ui` → ok.
- [ ] **AC2 — The product serves its UI when built with it, after the API; without it, headless.** `task build:agent-jk` (UI built, embedded via `-tags embedui`) started in a throwaway home (real `$HOME` for the LadybugDB extensions; `wards.vault_root` → a temp dir): `GET /` → 200 `text/html`; an asset named by `index.html` under `/assets/` → 200; `GET /sessions/anything` → 200 `text/html` (SPA fallback); `GET /api/sessions` → 200 JSON; `GET /api/nope` → 404 and not `text/html` (the API's own plain 404, as 06 recorded for unmounted routes — never the shell). The same module built WITHOUT the tag → `GET /` 404.
- [ ] **AC3 — The CLI is the product's client and contract-only.** `task build:cli` → `agent-jk/bin/zbot`; `task test:cli` → ok (unit + the conformance-driven tests against the PRODUCT binary — they read wards); the CLI's PRODUCTION closure (`go list -deps ./...`, output captured and asserted non-empty) names only `zbot/daemon/apiclient` (incl. `sse`) and itself under `zbot/` — no shard, no server package; its test closure may add only `zbot/daemon/apiconformance` (the fixture that drives a daemon through the same client).
  - *Amended 2026-12-05 (measured):* the first text said the `-test` closure names only apiclient and itself; the CLI's conformance-driven tests import the fixture (`apiconformance.BuildDaemon` — restored in `daemon/apiconformance` by reference: 07 had deleted it as "only the donor's CLI tests use it"; its caller has arrived). Contract-only is a property of production code; the AC now says so and allows the fixture in tests.
- [ ] **AC4 — The contract is unchanged; the UI is not in it.** `git diff --quiet main -- contracts/` → no diff; `MountUI` is defined in `daemon/server` and absent from `daemon/server/apigen/`.
- [ ] **AC5 — Rules hold; every gate runs.** Rule 6.3 holds for the whole product incl. the CLI (`task gates:backend` clean except 5.7's pre-existing hit); the CLI's contract-only closure is a gate row (plant: an import of `zbot/shard/engine/config` in the CLI → "GATE FAIL: rule 5.5"); `verify` lists `check:frontend`, `build:ui`, `build:cli`, `build:agent-jk`.

One-shot (from the repo root; each check in its own subshell; the two boot probes run the daemon as the conformance fixture does — cwd `daemon/`, the workspace enabled (`GOWORK=`), the real `$HOME` — so the memory driver resolves the vendored LadybugDB extensions beside the driver module at runtime (`go list -m`, 04; the one-shot's global GOWORK=off would blind that lookup — a shipping binary relies on `~/.lbdb` or `alaya.extension_dir` instead), with the fixture's complete config with its placeholders substituted — the strict loader refuses a file without `engine:`, which the first one-shot found — and a temp vault root so nothing under the operator's Documents is touched):
```bash
# From the repo root. Each check in its own subshell. Lessons baked in:
# a pipeline's last segment runs in a subshell (so a status set there is
# lost — capture first, test after); go list's stderr is not a closure
# (check its status); a probe against a hardcoded port can hit a stale
# daemon (free ports, and the daemon must still be alive to be probed).
export CGO_ENABLED=1 GOWORK=off PATH="$HOME/go/bin:$PATH"
REPO="$PWD"
freeport() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1])'; }
[ ! -d frontend ] && [ -f agent-jk/ui/package.json ] && \
( task check:frontend >/dev/null 2>&1 ) && ( task build:ui >/dev/null 2>&1 ) && \
( task test:cli >/tmp/cli-tests.log 2>&1 || { echo "task test:cli failed:"; tail -20 /tmp/cli-tests.log; exit 1; } ) && \
( cd agent-jk/cmd/zbot && out="$(go list -deps ./... 2>&1)" && [ -n "$out" ] && ! printf '%s\n' "$out" | grep -q '^go: ' && ! printf '%s\n' "$out" | grep '^zbot/' | grep -vE '^zbot/daemon/apiclient(/|$)|^zbot/agent-jk/cmd/zbot(/|$)' ) && \
( cd agent-jk/cmd/zbot && out="$(go list -deps -test ./... 2>&1)" && [ -n "$out" ] && ! printf '%s\n' "$out" | grep -q '^go: ' && ! printf '%s\n' "$out" | grep '^zbot/' | grep -vE '^zbot/daemon/apiclient(/|$)|^zbot/daemon/apiconformance(/|$)|^zbot/agent-jk/cmd/zbot(/|\.|_test|\[| |$)' ) && \
! grep -rq "MountUI" daemon/server/apigen/ && grep -q "func (s \*Server) MountUI" daemon/server/*.go && \
git diff --quiet main -- contracts/ && \
( task build:cli >/dev/null 2>&1 && [ -x agent-jk/bin/zbot ] ) && \
( task build:agent-jk >/dev/null 2>&1 && [ -x agent-jk/bin/agent-jk ] ) && \
( H="$(mktemp -d)"; V="$(mktemp -d)/wards"; PORT="$(freeport)"; sed -e "s|__ADDRESS__|127.0.0.1:$PORT|" -e "s|__VAULT_ROOT__|$V|" daemon/apiconformance/testdata/config.yaml > "$H/config.yaml"; \
  cd daemon; GOWORK= "$REPO/agent-jk/bin/agent-jk" -home "$H" >/tmp/ui-prod.log 2>&1 & pid=$!; \
  for i in $(seq 1 60); do curl -sf -o /dev/null "http://127.0.0.1:$PORT/healthz" && break; sleep 0.5; done; st=0; \
  kill -0 "$pid" 2>/dev/null || { echo "the product exited:"; tail -5 /tmp/ui-prod.log; st=1; }; \
  B="http://127.0.0.1:$PORT"; \
  code="$(curl -s -o /tmp/ui-index.html -w '%{http_code} %{content_type}' "$B/")"; printf '%s' "$code" | grep -qE '^200 text/html' || { echo "GET / → $code"; st=1; }; \
  asset="$(grep -oE '/assets/[^"]+\.js' /tmp/ui-index.html | head -1)"; [ -n "$asset" ] || { echo "index.html names no asset"; st=1; }; \
  code="$(curl -s -o /dev/null -D /tmp/ui-asset.h -w '%{http_code} %{content_type}' "$B$asset")"; cc="$(grep -i '^cache-control:' /tmp/ui-asset.h | tr -d '\r')"; printf '%s %s' "$code" "$cc" | grep -qE '^200 (text|application)/javascript;?.*immutable' || { echo "asset → $code $cc"; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "$B/sessions/anything")"; printf '%s' "$code" | grep -qE '^200 text/html' || { echo "SPA fallback → $code"; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "$B/api/sessions")"; printf '%s' "$code" | grep -qE '^200 application/json' || { echo "API precedence (sessions) → $code"; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "$B/api/nope")"; printf '%s' "$code" | grep -qE '^404 ' || { echo "unknown API path → $code (want 404)"; st=1; }; \
  printf '%s' "$code" | grep -qE 'text/html' && { echo "an unknown API path became the app shell: $code"; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code} %{content_type}' "$B/manifest.webmanifest")"; printf '%s' "$code" | grep -qE '^200 application/manifest\+json' || { echo "manifest → $code"; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code} %{content_type}' -I "$B/")"; printf '%s' "$code" | grep -qE '^200 text/html' || { echo "HEAD / → $code"; st=1; }; \
  kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; rm -rf "$H" "$(dirname "$V")"; exit $st ) && \
( cd agent-jk && go build -o /tmp/agent-jk-noui . ) && \
( H="$(mktemp -d)"; V="$(mktemp -d)/wards"; PORT="$(freeport)"; sed -e "s|__ADDRESS__|127.0.0.1:$PORT|" -e "s|__VAULT_ROOT__|$V|" daemon/apiconformance/testdata/config.yaml > "$H/config.yaml"; \
  cd daemon; GOWORK= /tmp/agent-jk-noui -home "$H" >/tmp/ui-noui.log 2>&1 & pid=$!; \
  for i in $(seq 1 60); do curl -sf -o /dev/null "http://127.0.0.1:$PORT/healthz" && break; sleep 0.5; done; st=0; \
  kill -0 "$pid" 2>/dev/null || { echo "the untagged product exited:"; tail -5 /tmp/ui-noui.log; st=1; }; \
  code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$PORT/")"; printf '%s' "$code" | grep -qE '^404$' || { echo "untagged build served a UI: $code"; st=1; }; \
  kill "$pid" 2>/dev/null; wait "$pid" 2>/dev/null; rm -rf "$H" "$(dirname "$V")" /tmp/agent-jk-noui; exit $st ) && \
! ( task gates:backend 2>&1 | grep "GATE FAIL" | grep -v "rule 5.7" | grep -q . ) && \
( awk '/^  verify:/{f=1} f && /^  [a-z]/ && !/^  verify:/{f=0} f' Taskfile.yml | grep -qE 'task: check:frontend' && awk '/^  verify:/{f=1} f && /^  [a-z]/ && !/^  verify:/{f=0} f' Taskfile.yml | grep -qE 'task: build:cli' && awk '/^  verify:/{f=1} f && /^  [a-z]/ && !/^  verify:/{f=0} f' Taskfile.yml | grep -qE 'task: build:agent-jk' && awk '/^  build:agent-jk:/{f=1; next} f && /^  [a-z]/{f=0} f' Taskfile.yml | grep -q 'task: build:ui' ) && \
echo "ALL ACS MET"
```
