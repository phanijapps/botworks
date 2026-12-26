# Frontend

This is the map for changing and testing Karta’s Svelte UI.

The SPA lives in [`agent-jk/ui/`](agent-jk/ui/). Read its
[scoped constitution](agent-jk/ui/AGENTS.md) before editing. Use Svelte 5 runes
(`$state`, `$derived`, `$effect`, `$props`); import downward only:
`app → features → entities → shared`. Features do not import one another.
Use the [generated API schema and client](agent-jk/ui/src/shared/api/) and the
[shared SSE layer](agent-jk/ui/src/shared/sse/). Shell preferences are daemon-owned,
not copied into browser storage.

- **Colour:** OKLCH ramps in [themes.ts](agent-jk/ui/src/shared/styles/themes.ts)
  resolve to semantic roles; components use those roles or component aliases.
  [tokens.css](agent-jk/ui/src/shared/styles/tokens.css) provides the Graphite
  fallback. [Tests](agent-jk/ui/tests/unit/) check contrast, fallback parity
  and against literal colours in components.
- **Shell:** Header toggles own panel visibility; keyboard and pointer resizing
  share the [separator](agent-jk/ui/src/shared/ui/SplitHandle.svelte). On narrow
  screens, the drawer has a close action while the header is inaccessible.
  Shared button and confirmation styling lives in
  [base.css](agent-jk/ui/src/shared/styles/base.css).
- **Chat:** [Chat](agent-jk/ui/src/features/chat-stream/Chat.svelte) uses a
  keyboard-operable `$` picker, changing the composer to a combobox only while
  it is open. Plain Quick Chat streams the answer; an addressed agent run
  exposes live steps and Stop. The agent pin beats the picker’s startup default
  unless the user explicitly picks a model for the session.
- **Agents:** [/agents](agent-jk/ui/src/features/agents/) owns list/create/edit/delete;
  the sidebar uses the [same roster](agent-jk/ui/src/entities/agent/). An agent
  launcher creates a fresh chat with in-memory agent scope, not a persistent
  per-agent thread.
- **Motion:** Working, narration and indeterminate context indicators stay
  static. These controls avoid continuous status animation; that alone does not
  prove full WCAG conformance.

`task check:frontend` checks and builds the SPA. The [budget script](scripts/ui-budget.sh)
currently defaults to **480 kB JS / 117 kB CSS** on disk. Run `task test:frontend`
for browser flows and `task test:desktop` for desktop parity. See
[Plans](PLANS.md) for unresolved verification and budget items.
