<script lang="ts">
  // ContextMeter — the context window of one execution (root or child),
  // as a native <progress> bar. Determinate when the engine has reported a
  // budget (value = context / budget); indeterminate while the execution
  // is thinking and nothing is measurable yet. Styling follows the
  // Modern Web Guidance "progress" guide: appearance none, the two
  // engine pseudo-elements in SEPARATE rules, inline-size transition on
  // the fill, an indeterminate segment moved with translate in track
  // units (cqi), slowed — never disabled — under reduced motion.
  import { contextFraction, fmtTokensShort, type ContextUsage } from './context-meter';
  import { untrack } from 'svelte';

  let { usage, label, live = false }: { usage?: ContextUsage; label: string; live?: boolean } = $props();

  const frac = $derived(contextFraction(usage));
  const level = $derived.by<'ok' | 'filling' | 'near'>(() => {
    if (frac === undefined) return 'ok';
    // The engine reclaims at 75% of the budget; past that the window is
    // "filling"; at 90% it is about to be reclaimed or rejected.
    if (frac >= 0.9) return 'near';
    if (frac >= 0.75) return 'filling';
    return 'ok';
  });
  const indeterminate = $derived(frac === undefined && live);
  const text = $derived.by<string>(() => {
    if (usage?.context && usage.budget) return `${fmtTokensShort(usage.context)} / ${fmtTokensShort(usage.budget)}`;
    if (usage?.context) return fmtTokensShort(usage.context);
    return live ? 'thinking' : '';
  });
  const aria = $derived.by<string>(() => {
    const u = usage;
    if (u && frac !== undefined && u.budget) return `${label}: context ${fmtTokensShort(u.context)} of ${fmtTokensShort(u.budget)} tokens`;
    return live ? `${label}: thinking` : '';
  });
  // Reclaim is the moment worth seeing: a brief pulse on the bar. The
  // increment reads UNTRACKED: `pulse++` read the state inside the
  // effect that writes it, so a reclaim in progress re-ran the effect until
  // Svelte stopped it (effect_update_depth_exceeded — 17, the page-error
  // guard).
  let pulse = $state(0);
  $effect(() => {
    if (usage?.beforeReclaim !== undefined) pulse = untrack(() => pulse) + 1;
  });
</script>

{#if usage || live}
  <div class={`meter ${level}`} class:live data-pulse={pulse > 0 ? pulse % 2 : undefined}>
    <progress
      aria-label={aria}
      max={100}
      value={frac === undefined ? undefined : Math.round(frac * 100)}
      class:indeterminate
    ></progress>
    <span class="figure" aria-hidden="true">{text}</span>
  </div>
{/if}

<style>
  .meter {
    display: grid;
    grid-template-columns: minmax(2.5rem, 1fr) max-content;
    align-items: center;
    gap: 0.6rem;
    min-height: 1rem;
    --progress-bar-radius: 1e5px;
    --progress-bar-track: var(--ds-color-hover);
    --progress-bar-fill: var(--ds-color-success);
    --progress-bar-indeterminate-size: 35%;
    --progress-bar-indeterminate-animation-duration: 1.4s;
    /* lets the indeterminate fill position itself in track units (cqi) */
    container-type: inline-size;
  }
  .meter.filling { --progress-bar-fill: var(--ds-color-warning); }
  .meter.near   { --progress-bar-fill: var(--ds-color-danger); }

  progress {
    /* Reset default browser styles — MANDATORY before custom styling */
    appearance: none;
    border: 0 solid;
    /* Clip the bar to the element's radius (never border-radius: inherit) */
    overflow: clip;
    border-radius: var(--progress-bar-radius);
    inline-size: 100%;
    block-size: 0.45rem;
    background: var(--progress-bar-track);
    box-shadow: inset 0 0 0 1px var(--ds-color-border); /* depth on the empty track, via a role — never a literal */
  }
  /* Let <progress> styling show through */
  progress::-webkit-progress-bar { background: transparent; }

  /* WebKit / Blink — its own rule, exactly once */
  progress::-webkit-progress-value {
    background: var(--progress-bar-fill);
    border-radius: var(--progress-bar-radius);
    transition: inline-size 0.45s cubic-bezier(0.2, 0.75, 0.25, 1);
    animation: var(--progress-bar-animation, revert-rule);
  }
  /* Firefox — its own rule, exactly once */
  progress::-moz-progress-bar {
    background: var(--progress-bar-fill);
    border-radius: var(--progress-bar-radius);
    transition: inline-size 0.45s cubic-bezier(0.2, 0.75, 0.25, 1);
    animation: var(--progress-bar-animation, revert-rule);
  }

  progress.indeterminate {
    --progress-bar-animation: var(
      --progress-bar-indeterminate-animation,
      progress-bar-indeterminate var(--progress-bar-indeterminate-animation-duration) infinite linear
    );
  }
  /* Physical: left to right; reversed under :dir(rtl) to mirror. */
  @keyframes progress-bar-indeterminate {
    from, to {
      inline-size: var(--progress-bar-indeterminate-size);
      margin-right: auto;
    }
    from { translate: -100%; }
    to   { translate: 100cqi; }
  }
  progress:dir(rtl).indeterminate {
    --progress-bar-indeterminate-animation: progress-bar-indeterminate var(--progress-bar-indeterminate-animation-duration) infinite linear reverse;
  }
  @media (prefers-reduced-motion: reduce) {
    .meter { --progress-bar-indeterminate-animation-duration: 10s; }
    progress::-webkit-progress-value { transition-duration: 0s; }
    progress::-moz-progress-bar { transition-duration: 0s; }
  }

  .figure {
    font-size: 0.72rem;
    font-variant-numeric: tabular-nums;
    color: var(--ds-color-muted);
    white-space: nowrap;
    line-height: 1;
  }
  .meter.filling .figure { color: var(--ds-color-warning-text); }
  .meter.near .figure   { color: var(--ds-color-danger-text); }
  .meter.live .figure   { color: var(--ds-color-text); }
</style>
