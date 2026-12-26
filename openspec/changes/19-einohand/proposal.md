# Proposal

## Why

Change 18 made engines their own kind of unit under `engines/`, behind one
protocol — the owner's model: an engine is a chess engine. Stockfish and Deep
Shredder share no code and think differently; what they share is UCI. Karta's
UCI is the `zh/domain.AgentEngine` seam and what it talks to: the event kinds
on the Timeline, the rows in the store, hooks, allowlists, grants, the
capability shards. **einohand is the second engine** — different inner
workings, the same protocol.

Its model-facing surface is FreeHand's (`.review/FreeHand`, Microsoft
Research): one `bash` tool, Karta's own capabilities reached as `karta …`
commands from it, the model owning its context. Its insides are lean on
purpose: what the first engine proves by machinery (exact-evidence replay,
handoff admission, receipts) an engine may do differently; what the protocol
demands it must do identically — and the **engine-contract suite**
(`shards/engine/seams/contracttest`, which the first engine already passes)
is the gate that says so.

The plan is `plan.md`: written by `gpt-6.2-sol` with the first engine as the
reference (every `AgentEngine` method, all 31 event kinds, every store row,
config key and UI dependency mapped; KEEPS and DROPS each with its test),
audited against the code by `glm-5.4`, amended twice, and re-cut for the
tree after 18 (§0b). **This change is the first of five (19–23): the seam,
proven before anything is wired.**

## What Changes

- **A new engine module, `engines/einohand`** (`zbot/engine/einohand`): the
  lean driver on Eino's model and message types (not the first engine's ADK
  middleware stack); `Name` = `einohand`; `RunGoal`, `Cancel`, `IsLive`,
  `Steer`, `Resume` at today's parity (waiting-run resume stays the existing
  501). `ENFORCED_ENGINES` gains it; its own `boundary_test.go` holds the
  closure to `zbot/zh`, `zbot/shard/*` and itself.
- **One tool, `bash`** — FreeHand's schema exactly: `command` (required),
  `timeout_s` (optional integer), `description` (required: the person's
  label). No builtins. No middleware that adds a schema.
- **`karta` at token 0 is mediated** — parsed once, executed on einohand's own
  tool seam under the inner capability name, so PreToolUse/PostToolUse hooks,
  the allowlist, the local-only and depth rules and typed results apply as on
  the first engine. Anything else is a real shell command, refused with a
  typed result until 20 wires the ward shell.
- **Durable-first rows and events** in the contract's existing kinds:
  every step, tool attempt (including refusals), hook decision and outcome
  is appended before it is published (constitution rule 4).
- **The engine-contract suite runs against it**: `contracttest.Suite` — the
  streaming and fold-back contract every engine must keep.

**Not in this change** (plan.md §10): the ward shell and ranked skills (20),
the context view (21), threads and feeds (22), the build-time product — the
tagged wiring, `build:agent-jk-hand`, the UI projection, conformance on both
builds (23). Nothing here is selectable: the default build is `eino` only
until 23.

## Capabilities

### New Capabilities

- `einohand-engine`: a second engine under `engines/`; one `bash` schema;
  `karta` mediated at the first token; verbs under inner names with policy
  parity; durable-first events; the contract suite.

### Modified Capabilities

None. The `engines` capability (18) already states the boundary rules this
module lives by; the `ENFORCED_ENGINES` default is a gate value, not a rule.

## Impact

**Code.** `engines/einohand/` (new module; `plan.md` §2 lists every file with
its responsibility and size — none above the 500-LOC budget, names that pass
the generic-name gate); `go.work`; `scripts/gates.sh` (`ENFORCED_ENGINES`).
No change to `engines/eino` — the reference is read, never imported at
runtime.

**Specs.** One capability added.

**Docs.** `engines/einohand/AGENTS.md` (new); the root `AGENTS.md` map gains
the second engine under `engines/`.

**Contract.** None.

**Gates.** No new rule; rule 6.6 measures the new module like the first.

## Decisions — all taken

The owner's, recorded in `plan.md` §0 and §12: the one tool is `bash`; no
builtins; `karta` is the mediated word (collision with the window binary's
name resolved by mediating only the literal first token; no shim); the
prompt composition is untouched in this sequence (the persona's tools section
names tools that are now verbs — accepted for v1, measured in 23's S2);
skills through the existing index with the registry bound at 2,048 (20); the
real command is shown to the person in the tool card (23); selection at
build time, not runtime; selectable only in 23.
