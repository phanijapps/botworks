<script lang="ts">
  // LiveNarration — the model's reasoning and tool calls AS THEY HAPPEN,
  // from timeline frames rather than persisted rows. This is what makes a
  // long turn read as work: the engine already emits the plan in every
  // agent_step; before this the panel discarded it until a row landed.
  //
  // Motion follows the Modern Web Guidance "motion" + "dynamic-sibling-
  // animations" guides: transform/opacity only (compositor), entry via
  // @starting-style + transition-behavior: allow-discrete, stagger via
  // sibling-index() behind @supports with a --sibling-index fallback, and
  // NO animation under prefers-reduced-motion (the static state is the
  // default; motion opts in).
  import { liveLinePreview, liveToolVerb, type LiveActivity } from './live-activity';

  // compact: the THREAD's card shows the agent's CURRENT line only (the
  // newest narration — "not a log of every event"), under the message the
  // reader is looking at. The rail keeps the last few lines for context.
  let { activity, agentLabel, compact = false }: { activity: LiveActivity; agentLabel?: string; compact?: boolean } = $props();

  const newestFirst = $derived((compact ? activity.lines.slice(-1) : [...activity.lines]).reverse());
  const toolsNewestFirst = $derived([...activity.tools].reverse());
  // Stagger fallback for browsers without sibling-index(): a 1-based index
  // per item, set inline (the guide's JS path, only where needed).
  const needsFallback = typeof CSS !== 'undefined' && !CSS.supports?.('animation-delay: calc(sibling-index() * 0.1s)');
</script>

{#if activity.executionId && (newestFirst.length || activity.tools.length)}
  <section class="live" aria-label="Live activity">
    <header class="live-head">
      <span class="dot" aria-hidden="true"></span>
      <span class="who">{agentLabel || 'working'}</span>
      <span class="live-word">live</span>
    </header>
    <ol class="lines" aria-live="polite" aria-relevant="additions">
      {#each newestFirst as line, i (line.id)}
        <li class="line" style={needsFallback ? `--sibling-index: ${i + 1}` : ''} class:latest={i === 0}>
          {liveLinePreview(line.text)}
        </li>
      {/each}
    </ol>
    {#if activity.tools.length}
      <ul class="tools" aria-label="Recent tool calls">
        {#each toolsNewestFirst as t, i (t.id)}
          <li class="tool" style={needsFallback ? `--sibling-index: ${i + 1}` : ''}>
            <span class="tick" aria-hidden="true">▸</span>
            <span class="verb">{liveToolVerb(t.name)}</span>
            <span class="name">{t.name}</span>
          </li>
        {/each}
      </ul>
    {/if}
  </section>
{/if}

<style>
  .live {
    margin: 0.2rem 0 0.5rem 0;
    padding: 0.5rem 0.65rem 0.45rem;
    border: 1px solid var(--ds-color-border);
    border-radius: 8px;
    background: var(--ds-color-field);
  }
  .live-head { display: flex; align-items: center; gap: 0.4rem; font-size: 0.7rem; color: var(--ds-color-muted); margin-bottom: 0.35rem; }
  .dot { width: 0.5rem; height: 0.5rem; border-radius: 50%; background: var(--ds-color-success); }
  .who { color: var(--ds-color-text); font-weight: 600; }
  .live-word { text-transform: uppercase; letter-spacing: 0.08em; font-size: 0.62rem; }

  /* The "working" dot breathes; motion opts in, static under reduced motion. */
  @media (prefers-reduced-motion: no-preference) {
    .dot { animation: breathe 1.6s ease-in-out infinite; }
  }
  @keyframes breathe { 0%, 100% { opacity: 1; } 50% { opacity: 0.35; } }

  .lines { list-style: none; margin: 0; padding: 0; display: grid; gap: 0.3rem; }
  .line {
    font-size: 0.78rem;
    line-height: 1.4;
    color: var(--ds-color-muted);
    padding-inline-start: 0.6rem;
    border-inline-start: 2px solid var(--ds-color-border);
    /* entry: clip-path reveal + rise, discrete via @starting-style */
    @media (prefers-reduced-motion: no-preference) {
      transition: opacity 0.35s ease, translate 0.35s ease, clip-path 0.45s ease;
      @starting-style { opacity: 0; translate: 0 6px; clip-path: inset(0 100% 0 0); }
      animation: line-in 0.45s both;
      animation-delay: calc(var(--sibling-index, 1) * 0.06s);
    }
  }
  /* Older lines recede so the eye lands on "now"; the latest leads. */
  .line:not(.latest) { opacity: 0.72; }
  .line.latest { color: var(--ds-color-text); border-inline-start-color: var(--ds-color-accent); }
  @keyframes line-in { from { opacity: 0; translate: 0 6px; } to { opacity: 1; translate: 0 0; } }

  .tools { list-style: none; margin: 0.45rem 0 0; padding: 0; display: grid; gap: 0.15rem; border-top: 1px dashed var(--ds-color-border); padding-top: 0.35rem; }
  .tool { display: flex; align-items: baseline; gap: 0.4rem; font-size: 0.72rem; color: var(--ds-color-muted); }
  .tool .tick { color: var(--ds-color-accent); }
  .tool .verb { color: var(--ds-color-text); }
  .tool .name { font-family: var(--ds-font-mono, ui-monospace, monospace); font-size: 0.66rem; opacity: 0.8; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; min-width: 0; }
  @media (prefers-reduced-motion: no-preference) {
    .tool { animation: line-in 0.3s both; animation-delay: calc(var(--sibling-index, 1) * 0.04s); }
  }
  /* Native stagger where supported — literal time unit in @supports (a var() would always parse true). */
  @supports (animation-delay: calc(sibling-index() * 0.1s)) {
    .line, .tool { animation-delay: calc(sibling-index() * 0.06s); }
  }
</style>
