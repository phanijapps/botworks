#!/usr/bin/env bash
# gates.sh — the repository's mechanical engineering gates (10).
#
# Born as backend-gates.sh over the donor tree; when the donor was retired
# (10-retire-the-donor) the donor-only rows went with it (its LOC
# grandfather list, its runtime-budget ledger, its rename seams) and the
# rules that still apply were re-scoped to the ONE tree: zh, shards/,
# engines/ (18), daemon/, agent-jk/. Every rule here has its rationale in
# docs/development/go-rules.md; a rule without enforcement does not
# belong there, and a gate that cannot measure FAILS (never an empty pass).
#
# Usage: scripts/gates.sh           (from anywhere; the repo root is derived)
# Env:   HYGIENE_ENFORCE=0 prints regressions without failing (advisory)
set -euo pipefail
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)" # captured BEFORE any cd
cd "$REPO_ROOT"
export CGO_ENABLED=1 GOWORK=off

fail=0
note() { echo "GATE FAIL: $*" >&2; fail=1; }

# ─── newtree helpers ───────────────────────────────────────────────────────
# A unit is a module: zh, each shard (a dir under shards/ with go.mod),
# daemon, agent-jk. gofiles lists the Go files of the whole rebuilt tree.
newtree_dirs() { echo zh; for d in shards/*/ engines/*/; do [ -f "$d/go.mod" ] && echo "${d%/}"; done; echo daemon; echo agent-jk; echo desktop; }
gofiles() { find $(newtree_dirs) -name '*.go' ! -path '*/third_party/*' ! -path '*/node_modules/*' ! -name 'gen.go' "${@}"; }

# ─── rule 1.1  LOC budget ──────────────────────────────────────────────────
LOC_BUDGET=500
GRANDFATHER=(
  "shards/memory/alaya/internal/ladybug/db.go"           # LadybugDB driver core: schema, extensions, vendored walk (921). F-17 ctx-threading will reshape it.
  "shards/memory/alaya/internal/ladybug/memory_store.go" # The memory store over the driver (706). Same cohesion verdict.
  "shards/memory/alaya/fakedriver.go"                   # 651 — the in-memory driver: one fake per driver method, by construction. Test infra that ships as production (4 callers).
  "zh/domain/memory.go"                                # The memory contract (793) — every type the memory shard names. Purity-guarded.
)
is_grandfathered() { local want="${1#./}" g; for g in "${GRANDFATHER[@]}"; do [[ "$g" == "$want" ]] && return 0; done; return 1; }
while IFS= read -r f; do
  loc=$(wc -l < "$f")
  if (( loc > LOC_BUDGET )) && ! is_grandfathered "$f"; then
    note "rule 1.1: $f is $loc LOC (budget $LOC_BUDGET) — split it or grandfather it with a cohesion verdict"
  fi
done < <(gofiles -not -name '*_test.go' ! -path '*/daemon/server/apigen/*' ! -path '*/daemon/apiclient/gen.go' -type f)

# ─── rule 1.2  generic file names ──────────────────────────────────────────
while IFS= read -r f; do
  note "rule 1.2: generic name '$f' — files name their content"
done < <(gofiles | grep -E '/(util|utils|common|helpers|misc)[./]' || true)

# ─── rule 2.2  context discipline ──────────────────────────────────────────
CTX_ALLOWLIST='(_test\.go|shards/memory/alaya/internal/ladybug/|shards/engine/seams/contracttest/|testdata/|zh/compose/|daemon/boot/)' # desktop/main.go's root ctx is marked on its line (ctx-ok: karta-root), not allowlisted by file
while IFS=$'\t' read -r f l; do
  note "rule 2.2: context.Background/TODO at $f:$l — thread the caller ctx or mark the line 'ctx-ok: <ledger-id>'"
done < <(grep -rn -E 'context\.(Background|TODO)\(' --include='*.go' $(newtree_dirs) 2>/dev/null \
  | grep -Ev "$CTX_ALLOWLIST" \
  | grep -v 'ctx-ok:' \
  | awk -F: '{print $1"\t"$2}' || true)

# ─── rule 4.1  test floor ──────────────────────────────────────────────────
# Every package has a test. Exempt: binaries (cmd/, main packages),
# generated code, the reusable conformance-suite package, setup tools, the
# two reference fakes the engine's tests import (they ARE test infra), and
# the MCP probe — spawned servers over the Go SDK,
# exercised end to end by the server's MCP handler tests (registry_handlers_test.go).
while IFS= read -r d; do
  note "rule 4.1: package $d has no _test.go"
done < <(for m in $(newtree_dirs); do (cd "$m" && go list -f '{{.Dir}} {{.ImportPath}}' ./... 2>/dev/null | while read -r dir imp; do
  case "$imp" in */cmd/*|*/apigen|*/contracttest|*/tools/*|zbot/agent-jk|zbot/desktop|zbot/shard/engine/memtest|zbot/shard/engine/wardtest|zbot/daemon/mcpprobe) continue;; esac
  ls "$dir"/*_test.go >/dev/null 2>&1 || echo "$imp"; done); done)

# ─── rule 4.2  tests make no literal-URL HTTP calls ────────────────────────
# Tests use fakes/httptest; a test that dials a real URL is a live call
# (constitution: zero live API calls in tests). Production constants that
# NAME a URL (the ONNX package prefix, Ollama's default base, skills.sh)
# are not calls — the first re-scope of this rule caught them and was wrong.
while IFS=$'\t' read -r f l; do
  note "rule 4.2: literal-URL HTTP call in a test at $f:$l — use fakes/httptest"
done < <(gofiles -name '*_test.go' -exec grep -nE 'http\.(Get|Post|Head)\(\s*"?https?://' {} + 2>/dev/null \
  | grep -v 'httptest\|127\.0\.0\.1\|localhost' | awk -F: '{print $1"\t"$2}' || true)

# ─── rule 5.1  engine isolation: only engines import Eino (18) ───────────
while IFS= read -r f; do
  note "rule 5.1: eino imported outside engines/: $f"
done < <(gofiles | xargs grep -ln 'cloudwego/eino' 2>/dev/null | grep -v '^engines/' || true)
while IFS= read -r f; do
  note "rule 5.1: zh/ or a shard imports a client package: $f"
done < <(grep -rln -E '"zbot/daemon/(apiclient|apiconformance)' --include='*.go' zh shards 2>/dev/null || true)

# ─── rule 5.5a  the shell's preferences are a daemon-owned leaf ────────────
while IFS= read -r f; do
  note "rule 5.5a: daemon/uiprefs imported outside daemon/server: $f"
done < <(grep -rln --include='*.go' '"zbot/daemon/uiprefs"' $(newtree_dirs) 2>/dev/null \
  | grep -v -E '^daemon/(server|uiprefs|apiclient)/' || true)
while IFS=$'\t' read -r f l; do
  note "rule 5.5a: a preferences file name outside daemon/{uiprefs,server,apiclient,apiconformance}: $f:$l"
done < <(grep -rn --include='*.go' -E '"[^"]*(ui\.yaml|ui\.epoch)' $(newtree_dirs) 2>/dev/null \
  | grep -v -E '^daemon/(server|uiprefs|apiclient|apiconformance)/' | awk -F: '{print $1"\t"$2}' || true)

# ─── rule 5.5b  the CLI is contract-only (09) ──────────────────────────────
cli_dir="$REPO_ROOT/agent-jk/cmd/zbot"
if [[ ! -d "$cli_dir" ]]; then
  fail=1; echo "GATE FAIL: rule 5.5b: agent-jk/cmd/zbot does not exist — the CLI is missing" >&2
else
  cli_deps=$(cd "$cli_dir" && go list -deps ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 5.5b: CLI: go list failed: $cli_deps" >&2; cli_deps=""; }
  cli_out=$(printf '%s\n' "$cli_deps" | grep '^zbot/' || true)
  if [[ -z "$cli_out" ]]; then
    fail=1; echo "GATE FAIL: rule 5.5b: CLI closure measured nothing under zbot/ — a client at least imports the generated client" >&2
  fi
  while read -r dep; do
    fail=1; echo "GATE FAIL: rule 5.5b: the CLI reaches beyond the generated client — a client is contract-only: $dep" >&2
  done < <(printf '%s\n' "$cli_out" | grep -vE '^zbot/daemon/apiclient(/|$)|^zbot/agent-jk/cmd/zbot(/|$)' | sort -u)
fi

# ─── rule 5.2  every package has an AGENTS.md ──────────────────────────────
while IFS= read -r d; do
  note "rule 5.2: package dir $d lacks AGENTS.md"
done < <(for m in $(newtree_dirs); do (cd "$m" && go list -f '{{.Dir}}' ./... 2>/dev/null | while read -r dir; do
  case "$dir" in */cmd/*|*/apigen|*/tools/*|*/testdata) continue;; esac
  [[ -f "$dir/AGENTS.md" ]] || echo "${dir#"$REPO_ROOT"/}"; done); done)

# ─── rule 3.1  every test command runs -race ──────────────────────────────
# Per COMMAND, not per task: a task whose other commands carry -race must
# not hide an un-raced one (15: the WebKitGTK parity command). An exemption
# is explicit — a `race-exempt: <reason>` comment on the line above the
# command — so the gate reads the reason, not the absence.
for t in test:zh test:shards test:engines test:daemon test:agent-jk test:cli test:desktop check:daemon-hand test:conformance:product-hand; do
  # Collected first, reported in THIS shell: a `while` on a pipeline runs
  # in a subshell, where note's fail=1 never reached the verdict — the
  # rule was fail-open until 16 planted a violation and saw "gates: OK".
  unraced="$(awk -v t="  $t:" '$0 == t {f=1; next} f && /^  [a-z]/ {exit} f' Taskfile.yml \
    | awk '/go test/ && !/-race/ { print prev " || " $0 } { prev = $0 }')"
  while IFS= read -r line; do
    [ -n "$line" ] || continue
    case "$line" in
      *"race-exempt:"*) ;;
      *) note "rule 3.1: a go test command without -race in the $t task (no race-exempt reason): ${line##*|| }" ;;
    esac
  done <<< "$unraced"
done

# ─── rule 5.3  contract-first (codegen must MATCH the contract) ────────────
CONTRACT="contracts/openapi.yaml"
if git diff --quiet HEAD -- "$CONTRACT" 2>/dev/null; then :; else
  if [[ "${CONTRACT_CHANGE:-}" != "1" ]]; then
    note "rule 5.3: $CONTRACT changed without CONTRACT_CHANGE=1 — contract-first flow: declare, codegen, then implement"
  fi
fi
gen_hash() { md5sum daemon/server/apigen/gen.go daemon/apiclient/gen.go agent-jk/ui/src/shared/api/client.ts agent-jk/ui/src/shared/api/schema.d.ts 2>/dev/null | md5sum | cut -d' ' -f1; }
# A missing generated file hashes as nothing (2>/dev/null) and would hide
# the drift: name it before hashing.
for gen in daemon/server/apigen/gen.go daemon/apiclient/gen.go agent-jk/ui/src/shared/api/client.ts agent-jk/ui/src/shared/api/schema.d.ts; do
  [[ -f "$gen" ]] || note "rule 5.3: generated file $gen missing — run task codegen"
done
before=$(gen_hash)
if ! (task codegen >/dev/null 2>&1); then
  note "rule 5.3: task codegen itself failed — contract or toolchain broken"
else
  after=$(gen_hash)
  [[ "$before" == "$after" ]] || note "rule 5.3: codegen drift — regenerating changed generated output; run task codegen and commit the result"
fi

# ─── rule 5.7  the retired names live only in their seams ─────────────────
# "chitta"/"khosha" were renamed to Alaya (rename-chitta-khosha). The seams
# that may still name them, by NAME: the archives and the dated records,
# the alaya/config-plane specs' history, the rule texts, the gate itself,
# and the memory shard's legacy directories + meta table (the rename's own
# seams). A new mention needs a deliberate entry here. (10: every
# `backend/` entry retired with the tree; 01–09 archived under archive/.)
retired_allow='^(openspec/changes/archive/|shards/engine/config/seedassets_tools\.go$|shards/engine/config/seedassets_test\.go$|openspec/specs/alaya/spec\.md$|openspec/specs/config-plane/spec\.md$|docs/architecture/|docs/development/go-rules\.md$|docs/SESSION-HANDOFF\.md$|scripts/gates\.sh$|shards/memory/alaya/(AGENTS\.md|recallpipe\.go|open\.go|datadir_test\.go)$|shards/memory/alaya/internal/ladybug/(AGENTS\.md|db\.go|legacy_meta(_test)?\.go)$|shards/engine/config/config(_test)?\.go$|zh/domain/memory\.go$|daemon/boot/(AGENTS\.md|boot\.go)$)'
retired_hits=$(git ls-files -co --exclude-standard | grep -v -E "$retired_allow" | xargs -r grep -l -i -E "chitta|khosha" 2>/dev/null | sort -u || true)
if [[ -n "$retired_hits" ]]; then
  echo "GATE FAIL: rule 5.7: a retired name ('chitta'/'khosha') outside the renames' seams:" >&2
  printf '%s\n' "$retired_hits" | sed 's/^/    /' >&2
  fail=1
fi
mangled_hits=$(git ls-files -co --exclude-standard | grep -v -E '^openspec/changes/archive/|^^scripts/gates\.sh$|^docs/development/go-rules\.md$|^docs/SESSION-HANDOFF\.md$' | xargs -r grep -l "rename-chitta-alaya" 2>/dev/null | sort -u || true)
if [[ -n "$mangled_hits" ]]; then
  echo "GATE FAIL: rule 5.7: the mangled change name 'rename-chitta-alaya' (a pointer meant for a real change) outside the archives:" >&2
  printf '%s\n' "$mangled_hits" | sed 's/^/    /' >&2
  fail=1
fi

# ─── rule 6.x  unit boundaries — ALL ENFORCED (10: the advisory block retired with the donor) ──
#   6.1  zh/       imports nothing outside zh (stdlib only — each package's
#                  purity_test is the first line; this is the second)
#   6.2  shards/X/ imports zh and itself — never another shard, never an
#                  engine, never the product; ENFORCED_SHARDS lists them;
#                  fail-closed
#   6.3  agent-jk/ composes zh + shards + engines + daemon; nothing below imports it
#   6.4  daemon/   composes zh + shards + engines; nothing below imports it
#   6.5  desktop/  a client: itself + zbot/daemon/apiclient; nothing imports it
#   6.6  engines/X/ imports zh + every shard + itself — never the daemon, a
#                  product or another engine; only engines import Eino (5.1);
#                  ENFORCED_ENGINES lists them; fail-closed
# segment (third-party; stdlib packages have no dot — "fmt", "net/http").
while read -r dep; do
  fail=1; echo "GATE FAIL: rule 6.1: zh/ reaches outside itself (another unit, or a third-party package — stdlib only by constitution): $dep" >&2
done < <(printf '%s\n' "$zh_out" | grep -vE '^(zbot/zh(/|\.|_test|\[| |$)|[a-z0-9]+(/[a-z0-9]+)*$)' | grep -E '^(zbot/|[a-z0-9.-]+\.[a-z]+/)' | sort -u)
# (zh has NO third-party requires; the grep above is the belt — the go.mod check below is the braces)
! grep -qE '^\s*require ' zh/go.mod || { fail=1; echo "GATE FAIL: rule 6.1: zh/go.mod has a third-party require (stdlib only by constitution)" >&2; }

ENFORCED_SHARDS="${ENFORCED_SHARDS:-tools memory engine}"
enforced=0
for name in $ENFORCED_SHARDS; do
  dir="$REPO_ROOT/shards/$name"
  if [[ ! -d "$dir" ]]; then
    fail=1
    echo "GATE FAIL: rule 6.2: enforced shard shards/$name does not exist (fix ENFORCED_SHARDS or restore the shard)" >&2
    continue
  fi
  enforced=$((enforced+1))
  if ! (cd "$dir" && go vet ./... >/dev/null 2>&1); then
    fail=1
    echo "GATE FAIL: rule 6.2: shards/$name does not resolve its own imports standalone (GOWORK=off go vet) — run go mod tidy in the shard" >&2
    continue
  fi
  deps=$(cd "$dir" && go list -deps -test ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.2: shards/$name: go list failed: $deps" >&2; continue; }
  while read -r dep; do
    fail=1
    echo "GATE FAIL: rule 6.2: shards/$name reaches outside zh/ and itself: $dep" >&2
  done < <(printf '%s\n' "$deps" | grep '^zbot/' \
           | grep -vE "^zbot/zh(/|\.|$)|^zbot/shard/$name(/|\.|_test|\[|$)" | sort -u)
done
if (( enforced == 0 )); then
  fail=1
  echo "GATE FAIL: rule 6.2: ENFORCED_SHARDS listed nothing — the boundary gate measured zero shards" >&2
fi

# ─── rule 6.6  engines: each its own module; zh + shards + itself only ─────
# An engine may import the kernel, every capability shard and its own module
# — never the daemon, the product, or another engine (18). Standalone, like the
# shards: a module that cannot resolve its own imports is a failure, not a pass.
ENFORCED_ENGINES="${ENFORCED_ENGINES:-eino einohand}"
measured_engines=0
for name in $ENFORCED_ENGINES; do
  dir="$REPO_ROOT/engines/$name"
  if [[ ! -d "$dir" ]]; then
    fail=1; echo "GATE FAIL: rule 6.6: engines/$name does not exist (fix ENFORCED_ENGINES or restore the engine)" >&2
    continue
  fi
  measured_engines=$((measured_engines+1))
  vet_out=$(cd "$dir" && GOWORK=off go vet ./... 2>&1) || { fail=1; echo "GATE FAIL: rule 6.6: engines/$name does not resolve its own imports standalone (GOWORK=off go vet) — run go mod tidy in the engine" >&2; }
  deps=$(cd "$dir" && GOWORK=off go list -deps -test ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.6: engines/$name: go list failed: $deps" >&2; continue; }
  while read -r dep; do fail=1; echo "GATE FAIL: rule 6.6: engines/$name reaches outside zh, shards and itself: $dep" >&2; done \
    < <(printf '%s\n' "$deps" | grep '^zbot/' \
           | grep -vE "^zbot/zh(/| |\.|_test|\[|$)|^zbot/shard/[a-z]+(/| |\.|_test|\[|$)|^zbot/engine/$name(/| |\.|_test|\[|$)" | sort -u)
done
if (( measured_engines == 0 )); then
  fail=1; echo "GATE FAIL: rule 6.6: ENFORCED_ENGINES listed nothing — the boundary gate measured zero engines" >&2
fi

daemon_dir="$REPO_ROOT/daemon"
if [[ ! -d "$daemon_dir" ]]; then
  fail=1; echo "GATE FAIL: rule 6.4: daemon/ does not exist — the daemon unit is missing" >&2
else
  below_out=$(cd "$REPO_ROOT" && GOWORK= go list -deps -test zbot/zh/... zbot/shard/... zbot/engine/... 2>&1); below_st=$?
  (( below_st == 0 )) || { fail=1; echo "GATE FAIL: rule 6.4: go list over zh + shards + engines failed: $(printf '%s\n' "$below_out" | tail -2 | tr '\n' ' ')" >&2; }
  below=$(printf '%s\n' "$below_out" | grep '^zbot/daemon' | sort -u || true)
  raw=$(grep -rln --include='*.go' '"zbot/daemon' "$REPO_ROOT/zh" "$REPO_ROOT/shards" "$REPO_ROOT/engines" 2>/dev/null | sort -u || true)
  [[ -z "$below$raw" ]] || { fail=1; echo "GATE FAIL: rule 6.4: a package below the daemon imports it:" >&2; printf '%s\n%s\n' "$below" "$raw" | sed "s|$REPO_ROOT/||; s/^/    /" >&2; }
  # 23: both builds must compile — the daemon under the einohand tag too —
  # and each carries ONE engine: the default's closure never reaches einohand,
  # the hand build's never reaches eino (a build tag that stops excluding is
  # a second engine in the binary).
  if ! hand_vet_out=$(cd "$daemon_dir" && GOWORK=off go vet -tags einohand ./... 2>&1); then
    fail=1; echo "GATE FAIL: rule 6.4: daemon does not compile under -tags einohand (23): $(printf '%s\n' "$hand_vet_out" | tail -3 | tr '\n' ' ')" >&2
  fi
  default_out=$(cd "$daemon_dir" && GOWORK=off go list -deps ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.4: go list over the default daemon failed: $(printf '%s\n' "$default_out" | tail -2 | tr '\n' ' ')" >&2; default_out=""; }
  hand_out=$(cd "$daemon_dir" && GOWORK=off go list -deps -tags einohand ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.4: go list over the hand daemon (-tags einohand) failed: $(printf '%s\n' "$hand_out" | tail -2 | tr '\n' ' ')" >&2; hand_out=""; }
  default_closure=$(printf '%s\n' "$default_out" | grep -E '^zbot/engine/(eino|einohand)(/|$)' | sort -u)
  hand_closure=$(printf '%s\n' "$hand_out" | grep -E '^zbot/engine/(eino|einohand)(/|$)' | sort -u)
  # positive controls: a measurement that found no engine measured nothing
  if ! printf '%s\n' "$default_closure" | grep -qE '^zbot/engine/eino(/|$)'; then
    fail=1; echo "GATE FAIL: rule 6.4: the default daemon's closure carries no eino — the measurement found no engine (23)" >&2
  fi
  if ! printf '%s\n' "$hand_closure" | grep -qE '^zbot/engine/einohand(/|$)'; then
    fail=1; echo "GATE FAIL: rule 6.4: the hand daemon's closure carries no einohand — the measurement found no engine (23)" >&2
  fi
  if printf '%s\n' "$default_closure" | grep -qE '^zbot/engine/einohand(/|$)'; then
    fail=1; echo "GATE FAIL: rule 6.4: the default daemon reaches einohand — one engine per binary (23): $(printf '%s\n' "$default_closure" | tr '\n' ' ')" >&2
  fi
  if printf '%s\n' "$hand_closure" | grep -qE '^zbot/engine/eino(/|$)'; then
    fail=1; echo "GATE FAIL: rule 6.4: the hand daemon reaches eino — one engine per binary (23): $(printf '%s\n' "$hand_closure" | tr '\n' ' ')" >&2
  fi
  daemon_deps=$(cd "$daemon_dir" && go list -deps -test ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.4: daemon: go list failed: $daemon_deps" >&2; daemon_deps=""; }
  while read -r dep; do fail=1; echo "GATE FAIL: rule 6.4: the daemon reaches outside zh, shards, engines and itself: $dep" >&2; done \
    < <(printf '%s\n' "$daemon_deps" | grep '^zbot/' | grep -vE '^zbot/(zh|shard|engine|daemon)(/|\.|_test|\[|$)' | sort -u)
fi

agentjk_dir="$REPO_ROOT/agent-jk"
if [[ ! -d "$agentjk_dir" ]]; then
  fail=1; echo "GATE FAIL: rule 6.3: agent-jk/ does not exist — the product unit is missing" >&2
else
  below_st=0; below_out=$(cd "$REPO_ROOT" && GOWORK= go list -deps -test zbot/zh/... zbot/shard/... zbot/engine/... zbot/daemon/... 2>&1) || below_st=$? # guarded: under set -e an unguarded failing assignment would exit the script here (a plant showed it: 6.3 reported, 6.4/6.5 never ran)
  (( below_st == 0 )) || { fail=1; echo "GATE FAIL: rule 6.3: go list over zh + shards + daemon failed: $(printf '%s\n' "$below_out" | tail -2 | tr '\n' ' ')" >&2; }
  below=$(printf '%s\n' "$below_out" | grep '^zbot/agent-jk' | sort -u || true)
  raw=$(grep -rln --include='*.go' '"zbot/agent-jk' "$REPO_ROOT/zh" "$REPO_ROOT/shards" "$REPO_ROOT/engines" "$REPO_ROOT/daemon" 2>/dev/null | sort -u || true)
  [[ -z "$below$raw" ]] || { fail=1; echo "GATE FAIL: rule 6.3: something below the product imports it (a product composes; it is never composed):" >&2; printf '%s\n%s\n' "$below" "$raw" | sed "s|$REPO_ROOT/||; s/^/    /" >&2; }
  product_deps=$(cd "$agentjk_dir" && go list -deps -test ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.3: agent-jk: go list failed: $product_deps" >&2; product_deps=""; }
  while read -r dep; do fail=1; echo "GATE FAIL: rule 6.3: the product reaches outside zh, shards, engines, the daemon and itself: $dep" >&2; done \
    < <(printf '%s\n' "$product_deps" | grep '^zbot/' | grep -vE '^zbot/(zh|shard|engine|daemon|agent-jk)(/|\.|_test|\[|$)' | sort -u)
fi

# ─── rule 6.5  desktop is a client, never a composer ──────────────────────
# (11) The window launches the product binary and talks to the daemon over
# the contract; it composes nothing. Its closure under zbot/ is exactly
# itself + the generated client; nothing imports it. Measured with the
# production build tag (main.go is !nogui and imports Wails — the tag
# must be the one the Taskfile builds with, or the GUI file is not read),
# plus `webkit` so the cgo probe is measured too (13).
desktop_dir="$REPO_ROOT/desktop"
DESKTOP_TAGS="${DESKTOP_TAGS:-gtk3}" # mirrors Taskfile.yml's DESKTOP_TAGS
if [[ ! -d "$desktop_dir" || ! -f "$desktop_dir/go.mod" ]]; then
  fail=1; echo "GATE FAIL: rule 6.5: desktop/ does not exist — the window unit is missing" >&2
else
  below_st=0; below_out=$(cd "$REPO_ROOT" && GOWORK= go list -deps -test zbot/zh/... zbot/shard/... zbot/engine/... zbot/daemon/... zbot/agent-jk/... 2>&1) || below_st=$? # guarded: under set -e an unguarded failing assignment would exit the script here (a plant showed it: 6.3 reported, 6.4/6.5 never ran)
  (( below_st == 0 )) || { fail=1; echo "GATE FAIL: rule 6.5: go list over zh + shards + engines + daemon + agent-jk failed: $(printf '%s\n' "$below_out" | tail -2 | tr '\n' ' ')" >&2; }
  below=$(printf '%s\n' "$below_out" | grep '^zbot/desktop' | sort -u || true)
  raw=$(grep -rln --include='*.go' '"zbot/desktop' "$REPO_ROOT/zh" "$REPO_ROOT/shards" "$REPO_ROOT/engines" "$REPO_ROOT/daemon" "$REPO_ROOT/agent-jk" 2>/dev/null | sort -u || true)
  [[ -z "$below$raw" ]] || { fail=1; echo "GATE FAIL: rule 6.5: something imports the window (a client is never composed): $below $raw" >&2; }
  desktop_deps=$(cd "$desktop_dir" && CGO_ENABLED=1 go list -deps -test -tags "$DESKTOP_TAGS,webkit" ./... 2>&1) \
    || { fail=1; echo "GATE FAIL: rule 6.5: desktop: go list failed (are the webkit headers for -tags $DESKTOP_TAGS installed?): $(printf '%s\n' "$desktop_deps" | tail -2 | tr '\n' ' ')" >&2; desktop_deps=""; }
  zbot_deps=$(printf '%s\n' "$desktop_deps" | grep '^zbot/' | sort -u || true)
  [[ -n "$zbot_deps" ]] || { fail=1; echo "GATE FAIL: rule 6.5: desktop's closure names nothing under zbot/ — the generated client is missing from the measurement" >&2; }
  while read -r dep; do fail=1; echo "GATE FAIL: rule 6.5: the window reaches beyond itself and the generated client: $dep" >&2; done \
    < <(printf '%s\n' "$zbot_deps" | grep -vE '^zbot/(desktop|daemon/apiclient)(/|\.test(\s|\[|$)|_test(\s|\[|$)|\s|\[|$)') # itself, its subpackages (any depth), and its test binaries/packages (zbot/desktop.test, "zbot/desktop [zbot/desktop.test]", sidecar_test) — never a longer name
fi

# ─── rule 5.8  no tracked symlinks ────────────────────────────────────────
# (13) A directory ignore pattern (`node_modules/`, `third_party/`) does not
# match a SYMLINK of that name: a worktree's convenience link was swept in by
# `git add -A`, and the merge replaced the real directory in the operator's
# checkout with it. The repo needs no tracked symlinks; one is a recipe
# leaking into history.
while IFS= read -r p; do
  note "rule 5.8: $p is a symlink tracked by git — a worktree's convenience leaked into the tree: git rm --cached it, and add the bare name to .gitignore"
done < <(git ls-files -s | awk '$1 == "120000" {print $4}')

if (( fail )); then
  echo "gates: FAILED" >&2
  exit 1
fi
echo "gates: OK"
