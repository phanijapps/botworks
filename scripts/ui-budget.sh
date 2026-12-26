#!/usr/bin/env bash
# The UI's budgets (17): what the production build costs, kept.
#
#   scripts/ui-budget.sh sizes   After `pnpm build`: dist/assets against the
#                                size budgets. `task check:frontend` runs it,
#                                so `task verify` enforces it — bytes on
#                                disk, deterministic.
#   scripts/ui-budget.sh time    Builds three times and fails when the
#                                median wall time is over the time budget.
#                                `task budget:frontend` runs it, on a quiet
#                                machine. NOT in `task verify`: the same
#                                Playwright suite took 3.0 and 4.3 minutes on
#                                one commit (2026-12-07) by machine load — a
#                                wall-clock gate there fails for reasons that
#                                are not the code.
#
# Each budget carries its date and measurements. A threshold moves only
# with a dated reason beside it. The B_UI_* variables exist so a plant
# can lower a budget without editing this file.
set -euo pipefail
cd "$(dirname "$0")/../agent-jk/ui"

# 2026-12-07: Vite 6 built 494.45 kB JS / 115.45 kB CSS; Vite 8's Oxc and
# Lightning CSS build 475.74 / 115.28. 480 / 116 keep the minifier's gain
# and leave no room for a dependency that grows the bundle unnoticed.
JS_MAX_KB="${B_UI_JS_KB:-480}"
CSS_MAX_KB="${B_UI_CSS_KB:-116}"
# 2026-12-07: Vite 6 built in 9.5–10.1 s wall; Vite 8 in 5.55–5.82 s.
# 7.0 s is 19 % above the measurement and 29 % under what it replaced.
BUILD_MAX_S="${B_UI_BUILD_MAX_S:-7.0}"

kb() { awk -v b="$1" 'BEGIN{printf "%.2f", b/1000}'; }

sizes() {
  local status=0
  for kind in js css; do
    local budget_var="JS_MAX_KB"; [ "$kind" = css ] && budget_var="CSS_MAX_KB"
    local budget="${!budget_var}"
    local files=(dist/assets/*."$kind")
    [ -e "${files[0]}" ] || { echo "bundle: FAIL — dist/assets has no .$kind file (was the build run?)" >&2; return 1; }
    local bytes=0 largest="" largest_b=0 f b
    for f in "${files[@]}"; do
      b=$(wc -c < "$f")
      bytes=$((bytes + b))
      if [ "$b" -gt "$largest_b" ]; then largest_b=$b; largest=$f; fi
    done
    local total_kb; total_kb=$(kb "$bytes")
    echo "  $kind  $total_kb kB / $budget kB  (${#files[@]} file(s); largest $(basename "$largest"), $(kb "$largest_b") kB)"
    if awk -v t="$total_kb" -v m="$budget" 'BEGIN{exit !(t > m)}'; then
      echo "bundle: FAIL — $kind is $total_kb kB, budget $budget kB (largest: $(basename "$largest"); 2026-12-07: Vite 8 built 475.74 kB JS / 115.28 kB CSS)" >&2
      status=1
    fi
  done
  [ "$status" -eq 0 ] && echo "bundle: OK"
  return "$status"
}

time_builds() {
  local times=() i s e
  for i in 1 2 3; do
    s=$(date +%s.%N)
    pnpm build >/dev/null 2>&1 || { echo "budget: FAIL — build $i failed" >&2; return 1; }
    e=$(date +%s.%N)
    times+=("$(awk -v a="$s" -v b="$e" 'BEGIN{printf "%.2f", b-a}')")
  done
  local median; median=$(printf '%s\n' "${times[@]}" | LC_ALL=C sort -n | sed -n 2p)
  echo "  builds: ${times[0]} s, ${times[1]} s, ${times[2]} s — median $median s / $BUILD_MAX_S s"
  if awk -v m="$median" -v b="$BUILD_MAX_S" 'BEGIN{exit !(m > b)}'; then
    echo "budget: FAIL — median build $median s, budget $BUILD_MAX_S s (2026-12-07: Vite 6 built in 9.5–10.1 s, Vite 8 in 5.55–5.82 s; run this on a quiet machine)" >&2
    return 1
  fi
  echo "budget: OK"
}

case "${1:-}" in
  sizes) sizes ;;
  time) time_builds ;;
  *) echo "usage: scripts/ui-budget.sh sizes|time" >&2; exit 2 ;;
esac
