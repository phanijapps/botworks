#!/usr/bin/env bash
# scripts/hygiene-gates.sh — rule 7: bloat, dead code and tech debt.
#
# A structure rots from the inside. This gate measures the ONE tree — the
# modules (zh, shards/tools, shards/memory, engines/einohand,
# daemon, agent-jk, desktop) — and fails if any number GROWS above its recorded baseline.
# There are no absolute targets: a baseline only moves down, so the tree
# can never get worse than the day the gate landed. To lower one, fix the
# debt, then edit the number here in the same commit — the diff is the
# record, and every re-baseline carries its dated reason.
#
# Every row fails CLOSED: a missing module directory, a missing linter, a
# tool that did not run, or a measurement that cannot be taken is a FAIL,
# never a zero (go-rules 7). The deadcode row carries positive controls —
# its roots must resolve and the tool must still report a known dead
# function from a scratch module, or the measurement is declared broken.
#
# Run: scripts/hygiene-gates.sh [--report]
#   (default) fail on any regression or broken measurement;
#   --report  prints the table only.
# Env:   HYGIENE_ENFORCE=0 prints regressions without failing (advisory).
set -euo pipefail
REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# ─── the modules — asserted before anything is measured ───────────────────
DESKTOP_TAGS="${DESKTOP_TAGS:-gtk3}" # mirrors Taskfile.yml: the window's Linux backend tag; its GUI file is linted only under it
MODULES=(zh shards/tools shards/memory engines/einohand daemon agent-jk desktop)
for m in "${MODULES[@]}"; do
  if [[ ! -d "$REPO_ROOT/$m" || ! -f "$REPO_ROOT/$m/go.mod" ]]; then
    echo "GATE FAIL: module $m is missing or has no go.mod — every row measures it; refusing to measure fewer" >&2
    exit 1
  fi
done
# The set of modules is closed: a directory under shards/ with a go.mod that
# is not in MODULES would be measured by nobody.
while IFS= read -d '' -r gm; do
  mod="${gm#"$REPO_ROOT"/}"; mod="${mod%/go.mod}"
  case " ${MODULES[*]} " in *" $mod "*) ;; *) echo "GATE FAIL: module $mod exists but is not in this script's MODULES list" >&2; exit 1 ;; esac
done < <(find "$REPO_ROOT" -maxdepth 3 -name go.mod -not -path '*/third_party/*' -not -path '*/node_modules/*' -not -path '*/.git/*' -print0)

# ─── baselines — only ever lower these, with a dated reason ───────────────
B_DEADCODE=0      # unreachable funcs in the one tree (deadcode -test from the workspace, the named allowlist subtracted). 8 → 0 on 2026-12-06: the donor's count left with the donor (10)
B_OVERBUDGET=0    # non-test, non-generated files > 500 LOC outside the four grandfathers scripts/gates.sh rule 1.1 records. 4 → 0 on 2026-12-06: the donor's over-budget files left with the donor (10)
B_NOLINT=110      # nolint directives — each is a suppressed warning. 220 → 110 on 2026-12-06: the donor's 110 left with the donor (10). The 110 that remain are the copied engine shard's (97), the daemon's (10), the tools shard's (2) and the product's (1) — donor-verbatim, ratcheted since 05
B_MARKERS=0       # TODO|FIXME|HACK in non-test Go
B_DEPRECATED=0    # 'Deprecated:' markers — none today; tracked, not banned
B_PANICS=4        # panic( outside main/test/generated: seedassets.go x1 (config seed invariant; agents_v1/v2 retired in 42), memory/alaya/ids.go, zh/domain/tool.go (Multi's duplicate-name contract), daemon/apiconformance/daemon.go. 12 → 6 (10) → 4 (42)
B_RAWANY=3        # named `any` fields across the tree: a JSON-schema object + 2 deliberate YAML sinks (providers/chat.go, registry/skills.go)
B_LINT=0          # golangci-lint findings over every module. 50 → 0 on 2026-12-06 (10): the 50 was never the debt — it was golangci's default per-linter CAP; the real debt (93 exported-comment findings, all zh/domain) is paid, and golangci.yml sets max-issues-per-linter/max-same-issues to 0 so a count can never be a cap again.

report_only=0; [[ "${1:-}" == "--report" ]] && report_only=1
fail=0
declare -a ROWS=()
note_fail() { echo "GATE FAIL: $*" >&2; fail=1; }
regress() { # name actual baseline
  local name=$1 actual=$2 base=$3 mark="ok"
  if (( actual > base )); then mark="REGRESSION (+$((actual-base)))"; fail=1; fi
  ROWS+=("$(printf '%-14s %5s  baseline %4s  %s' "$name" "$actual" "$base" "$mark")")
}

# Every Go file of the tree: the six modules, never the vendored driver or
# node_modules, never generated code. A missing root cannot reach this
# function — the MODULES assertion above exits first; a find error inside a
# process substitution would not be seen, which is why the assertion is
# not optional.
gofiles() { find "${MODULES[@]}" -name '*.go' ! -path '*/third_party/*' ! -path '*/node_modules/*' ! -name 'gen.go' "${@}"; }

# ── dead code: whole-program reachability from mains AND tests ───────────
# deadcode finds symbols nothing calls — the bloat `unused` cannot see.
# Measured from the WORKSPACE root with the workspace ON, so every caller
# in every module is reachable (inside one module, zh alone reports 72 false
# hits — all called by shards or the composition roots). Paths print
# workspace-relative here; the filter also accepts an absolute prefix so a
# tool update cannot blind it.
# The positive controls (30 — the old floor, an allowlisted unreachable
# symbol in the retired eino engine, is gone): the roots must resolve, and
# the tool must still report a name nothing reaches, in the shape the row
# greps — a pattern that matched nothing, or an output-format drift, would
# otherwise measure a false zero.
if ! roots_out="$(GOWORK= go list zbot/zh/... zbot/shard/... zbot/engine/... zbot/daemon/... zbot/agent-jk/... 2>&1)" \
   || ! printf '%s\n' "$roots_out" | grep -qx 'zbot/engine/einohand'; then
  note_fail "deadcode's roots do not resolve (no zbot/engine/einohand among them): $(printf '%s\n' "$roots_out" | tail -2 | tr '\n' ' ')"
fi
deadcode_err="$(mktemp)"
scratch="$(mktemp -d)"
printf 'module scratch\n\ngo 1.26\n' > "$scratch/go.mod"
printf 'package main\n\nfunc main() {}\n\nfunc floor() {}\n' > "$scratch/main.go"
if ! scratch_out="$(cd "$scratch" && CGO_ENABLED=0 GOWORK=off GOFLAGS=-mod=mod go run golang.org/x/tools/cmd/deadcode@latest . 2>"$deadcode_err")" \
   || ! printf '%s\n' "$scratch_out" | grep -qE '\.go:[0-9]+:[0-9]+: unreachable func: floor$'; then
  rm -rf "$scratch"
  note_fail "deadcode did not run, or its output changed shape — the scratch module's dead function was not reported: $(printf '%s\n' "$scratch_out" | tail -2 | tr '\n' ' ')$(head -c 200 "$deadcode_err")"
fi
rm -rf "$scratch"
# Run 1: the tree with tests as roots (zh, shards, engines, daemon, the product) —
# the controls (roots resolve, the scratch report) ran above.
if ! tree_out="$(CGO_ENABLED=1 GOWORK= go run golang.org/x/tools/cmd/deadcode@latest -test zbot/zh/... zbot/shard/... zbot/engine/... zbot/daemon/... zbot/agent-jk/... 2>"$deadcode_err")"; then
  note_fail "deadcode did not run over the tree — the dead-code row cannot measure: $(head -c 400 "$deadcode_err")"
  tree_out=''
fi
# Run 2: the window from its own module (GOWORK=off — it is not a workspace
# member; see go.work), its main as the only root, under its production tag
# and WITHOUT -test: reachability is a whole-program fact, and -test would
# drag in a Wails test-only dependency that does not type-check here.
# Empty output with exit 0 is a real zero (nothing unreachable); only a
# non-zero exit is a failed measurement — the format control is the scratch run.
if ! desktop_out="$(cd "$REPO_ROOT/desktop" && CGO_ENABLED=1 GOWORK=off go run golang.org/x/tools/cmd/deadcode@latest -tags "$DESKTOP_TAGS" ./... 2>"$deadcode_err")"; then
  note_fail "deadcode did not run over the window (are the webkit headers for -tags $DESKTOP_TAGS installed?): $(head -c 400 "$deadcode_err")"
  desktop_out=''
fi
deadcode_out="$(printf '%s\n%s\n' "$tree_out" "$desktop_out")"
dead_all="$(printf '%s\n' "$deadcode_out" | grep -E '^(\./)?([^ ]*/)?(zh|shards|engines|daemon|agent-jk|desktop)/[^ ]*\.go:[0-9]+:[0-9]+: unreachable (func|method)' || true)"
dead_newtree="$dead_all"
dead_total=$(printf '%s\n' "$dead_newtree" | grep -c . || true)
rm -f "$deadcode_err"
regress deadcode "$dead_total" $B_DEADCODE
rm -f "$deadcode_err"

# ── bloat: files over the LOC budget that gates.sh does not grandfather ──
# One source of truth: rule 1.1's list in scripts/gates.sh. A mirror that
# drifted would silently stop exempting — so the list is read, not copied,
# and every entry must still exist.
mapfile -t GRANDFATHERS < <(sed -n '/^GRANDFATHER=(/,/^)/p' scripts/gates.sh | grep -oE '^\s*"[^"]+"' | tr -d ' "')
if (( ${#GRANDFATHERS[@]} == 0 )); then note_fail "no LOC grandfathers parsed from scripts/gates.sh — the over_budget row would count them"; fi
for g in "${GRANDFATHERS[@]}"; do [[ -f "$g" ]] || note_fail "LOC grandfather $g (scripts/gates.sh) does not exist — a stale exemption"; done
over=0
while IFS= read -r f; do
  loc=$(wc -l < "$f")
  if (( loc > 500 )); then
    rel="${f#./}"
    case " ${GRANDFATHERS[*]} " in *" $rel "*) ;; *) over=$((over+1)); ROWS+=("$(printf '   over budget: %s (%d LOC)' "$rel" "$loc")") ;; esac
  fi
done < <(gofiles -not -name '*_test.go')
regress over_budget "$over" $B_OVERBUDGET

# ── suppressed warnings ───────────────────────────────────────────────────
nolint=$(grep -rn 'nolint' --include='*.go' --exclude-dir=third_party "${MODULES[@]}" | grep -c . || true)
regress nolint "$nolint" $B_NOLINT

# ── debt markers (may not grow; today zero) ───────────────────────────────
markers=$(grep -rnE '\b(TODO|FIXME|HACK)\b' --include='*.go' --exclude-dir=third_party "${MODULES[@]}" | grep -v _test.go | grep -c . || true)
regress markers "$markers" $B_MARKERS

deprecated=$(grep -rni 'Deprecated:' --include='*.go' --exclude-dir=third_party "${MODULES[@]}" | grep -v _test.go | grep -c . || true)
regress deprecated "$deprecated" $B_DEPRECATED

# ── panics outside main/test/generated ─────────────────────────────────────
# Exempt, by their real names: every */cmd/* main (zbotd, the CLI), agent-jk's
# root files (the product's main lives at its module root, agent-jk/*.go —
# NOT its subpackages), the window's two main files (desktop/main.go and its
# nogui stub — NOT pages.go or lifecycle.go, which are ordinary code), and
# daemon/boot (the composition recipe both mains run: its fail-fast panics
# are startup invariants, main's own class). The
# setup tool under */tools/* is a main too but holds no panic and is
# measured. Every exemption is a REGEX on the relative path: find's -path
# lets `*` cross `/` (so `*/agent-jk/*.go` also dropped wards/, cmd/…), and
# a pattern like `*/daemon/boot/*` needs the slash BEFORE `daemon`, which
# relative roots do not have — both bit this row before 10's review, and
# the plants run then (a subpackage panic counted, a root panic exempt)
# proved the regexes. grep -Hc keeps the file prefix even for a one-file
# batch (a bare count would read as 0 under awk -F:), and `|| true` keeps
# the day the last panic is paid from aborting the whole gate with no
# output (grep exits 1 on zero matches; set -e would take that silently).
panics=$(gofiles -not -name '*_test.go' \
  | sed 's#^\./##' | grep -vE '(^|/)cmd/|^daemon/boot/|^agent-jk/[^/]+\.go$|^desktop/main(_nogui)?\.go$' \
  | xargs -r grep -Hc 'panic(' 2>/dev/null | awk -F: '{s+=$NF} END{print s+0}' || true)
regress panics "$panics" $B_PANICS

# ── type-erased seams: a NAMED field or parameter of type `any` anywhere in
# the tree (the `Deps.Raw any` + type-assert smell). printf-style `...any`
# variadics and json.Unmarshal targets are idiomatic and excluded.
rawany=$(grep -rnE '^\s+[A-Z][A-Za-z]*\s+(\*?any|any)\s*(`|$)|^\s+[a-z][A-Za-z]*\s+any[,)]' --include='*.go' "${MODULES[@]}" \
  | grep -v _test.go | grep -vE '\.\.\.any|, args \.\.\.any|v any\)' | grep -c . || true)
regress raw_any "$rawany" $B_RAWANY

# ── golangci-lint over every module (the repo-root config): a count of
# findings, ratcheted — 0 since 10. The Taskfile's lint:* tasks are the
# strict per-module form (zero, exit 1 on any); this is the gate that also
# catches a module nobody linted. Fails closed three ways: a missing
# linter, a run that did not happen over a module, a run that produced
# neither findings nor a clean "0 issues." line.
lint_total=0
command -v golangci-lint >/dev/null 2>&1 || note_fail "golangci-lint not on PATH — the lint ratchet cannot measure"
lint_ran=0
for moddir in "${MODULES[@]}"; do
  command -v golangci-lint >/dev/null 2>&1 || break
  tags=(); [[ "$moddir" == desktop ]] && tags=(--build-tags "$DESKTOP_TAGS,webkit") # the GUI file exists only under the production tag
  out=$(cd "$REPO_ROOT/$moddir" && CGO_ENABLED=1 GOWORK=off golangci-lint run --config "$REPO_ROOT/golangci.yml" "${tags[@]}" ./... 2>&1) || true
  n=$(printf '%s\n' "$out" | grep -cE '\.go:[0-9]+:[0-9]+: ' || true) # grep -c exits 1 on zero: not an error here
  # A linter that did not RUN (bad config, build failure) must fail the
  # gate, not count as zero. golangci-lint prints "0 issues." on a clean
  # run; anything else with zero finding-formatted lines is a broken run.
  if [[ "$n" == 0 ]] && ! printf '%s\n' "$out" | grep -qE '^0 issues\.|no issues'; then
    note_fail "lint over $moddir did not run: $(printf '%s\n' "$out" | grep -iE 'level=error|panic:|cannot|failed to|no go files' | head -1)"
  fi
  lint_total=$((lint_total + n))
  lint_ran=$((lint_ran + 1))
done
if (( lint_ran != ${#MODULES[@]} )); then
  note_fail "lint ran over $lint_ran of ${#MODULES[@]} modules — the gate measured less than the tree"
fi
regress lint "$lint_total" $B_LINT

# ── report ────────────────────────────────────────────────────────────────
echo "hygiene (rule 7) — ratchet: a number may only go down"
for r in "${ROWS[@]}"; do echo "  $r"; done
if (( fail )) && [[ "${HYGIENE_ENFORCE:-1}" != "0" && $report_only -eq 0 ]]; then
  echo "hygiene gates: FAILED — a number grew above its baseline, or a row could not measure (see scripts/hygiene-gates.sh)" >&2
  exit 1
fi
echo "hygiene gates: OK"
