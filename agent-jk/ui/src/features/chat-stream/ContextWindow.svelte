<script lang="ts">
  import { X, CheckCircle2 } from '@lucide/svelte';
  import type { Sessions } from '../../entities/session/session.svelte';
  import { contextFraction, fmtTokensShort } from './context-meter';

  let { sessions, selectedModel, active }: { sessions: Sessions; selectedModel: string; active: boolean } = $props();
  let open = $state(false);
  let chosen = $state('');
  let trigger = $state<HTMLButtonElement>();
  let surface = $state<HTMLElement>();
  const snapshots = $derived(sessions.timeline.contextSnapshots);
  const root = $derived([...sessions.executions].reverse().find(e => e.role === 'root'));
  const rootKey = $derived(Object.keys(snapshots).reverse().find(id => snapshots[id].measurement.agent === 'root') ?? root?.id ?? (snapshots.root ? 'root' : ''));
  const children = $derived(sessions.executions.filter(e => e.role === 'delegated' && !!snapshots[e.id]));
  const key = $derived(children.some(e => e.id === chosen) ? chosen : rootKey);
  const execution = $derived(sessions.executions.find(e => e.id === key));
  const usage = $derived(snapshots[key]?.usage);
  const fraction = $derived(contextFraction(usage));
  const percent = $derived(fraction === undefined ? undefined : Math.round(fraction * 100));
  const observedModel = $derived(snapshots[key]?.model);
  const historic = $derived(!sessions.timeline.connected || !active || (!!observedModel && !!selectedModel && observedModel !== selectedModel));
  const recentReclaim = $derived(snapshots[key]?.reclaim);
  const latestMeasurement = $derived(snapshots[key]?.measurement);
  let reclaimAnimation = $state('');
  let lastKey = '';
  let lastReclaim = '';
  $effect(() => {
    const currentKey = key;
    const reclaim = recentReclaim;
    const current = reclaim?.id ?? '';
    if (currentKey !== lastKey) {
      lastKey = currentKey;
      lastReclaim = current;
      reclaimAnimation = '';
      return;
    }
    if (current === lastReclaim) return;
    lastReclaim = current;
    reclaimAnimation = current && open && !reclaim?.replayed && !historic && !document.hidden ? current : '';
  });
  const animate = $derived(!!latestMeasurement && !latestMeasurement.replayed && !historic);

  function close(restore = true) {
    open = false;
    reclaimAnimation = '';
    if (restore) trigger?.focus();
  }
  function onPointer(event: PointerEvent) {
    if (open && event.target instanceof Node && !surface?.contains(event.target) && !trigger?.contains(event.target)) close(false);
  }
  function onKey(event: KeyboardEvent) {
    if (open && event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      close();
    }
  }
</script>

<svelte:window onpointerdown={onPointer} onkeydown={onKey} />
<button class="context-trigger" type="button" bind:this={trigger} aria-expanded={open} aria-controls="composer-context-window"
  aria-label={percent === undefined ? 'Context window, usage unavailable' : `Context window, ${percent}% used`}
  onclick={() => open ? close() : (open = true)}>
  <svg viewBox="0 0 24 24" aria-hidden="true" class:animate class:near={fraction !== undefined && fraction >= .75}>
    <circle class="track" cx="12" cy="12" r="9" />
    <circle class="fill" cx="12" cy="12" r="9" pathLength="100" stroke-dasharray={`${percent ?? 0} 100`} />
  </svg>
  <span class="context-label">Context</span><span class="percentage">{percent === undefined ? '—' : `${percent}%`}</span>
</button>
{#if open}
  <section class="window" id="composer-context-window" aria-label="Context window" bind:this={surface}>
    <header>
      <div><h3>Context window</h3><p class="muted">{execution?.agent && execution.agent !== 'root' ? execution.agent : sessions.active?.agent || 'Main agent'}{observedModel ? ` · ${observedModel}` : ''}</p></div>
      <button type="button" class="icon-button" aria-label="Close context window" onclick={() => close()}><X size={16} /></button>
    </header>
    {#if usage}
      <div class="usage"><div><strong>{fmtTokensShort(usage.context)}</strong><span class="muted">{usage.budget ? ` / ${fmtTokensShort(usage.budget)} tokens` : ' tokens'}</span></div>
        <span class="status">{percent === undefined ? 'Budget unavailable' : fraction! >= .75 ? 'Approaching budget' : `${percent}% used`}</span></div>
      {#if usage.budget && percent !== undefined}
        <div class="bar" role="meter" aria-label="Estimated input context" aria-valuemin={0} aria-valuemax={usage.budget} aria-valuenow={Math.min(usage.context, usage.budget)}>
          {#if reclaimAnimation && recentReclaim && recentReclaim.id === reclaimAnimation && usage.beforeReclaim !== undefined}
            {#key recentReclaim.id}<div class="previous" style:width={`${Math.min(100, usage.beforeReclaim / usage.budget * 100)}%`}></div>{/key}
          {/if}
          <div class="bar-fill" class:animate class:near={fraction! >= .75} style:width={`${percent}%`}></div>

        </div>
        <div class="scale"><span>Estimated input</span><span>{fmtTokensShort(Math.max(0, usage.budget - usage.context))} available</span></div>
      {/if}
      {#if recentReclaim && usage.beforeReclaim !== undefined}
        {@const after = recentReclaim.compaction?.tokens_after ?? Number(/-> (\d+) est/.exec(recentReclaim.text)?.[1])}
        {#if Number.isFinite(after)}
          <div class="reclaim"><CheckCircle2 size={21} aria-hidden="true" /><div><strong>Context compacted</strong><p>{fmtTokensShort(usage.beforeReclaim)} → {fmtTokensShort(after)} tokens</p><small>About {fmtTokensShort(Math.max(0, usage.beforeReclaim - after))} tokens reclaimed</small></div></div>
        {/if}
      {/if}
    {:else}
      <p class="muted empty">Context usage will appear after the model reports its first estimate.</p>
    {/if}
    {#if children.length}
      <label class="execution">Agent context <select bind:value={chosen}><option value="">Main agent</option>{#each children as child (child.id)}<option value={child.id}>{child.agent}</option>{/each}</select></label>
    {/if}
    <p class="note">{usage && historic ? 'Last reported input estimate.' : 'Context estimates update with each model call.'}</p>
  </section>
{/if}

<style>
  .context-trigger { display:flex; align-items:center; flex:none; gap:var(--ds-space-1); border:1px solid var(--ds-color-border); border-radius:var(--ds-radius-control); padding:0 var(--ds-space-2); min-height:var(--ds-control-compact); font-size:var(--ds-font-caption); font-variant-numeric:tabular-nums; }
  .context-trigger:hover,.context-trigger[aria-expanded=true] { background:var(--ds-color-accent-soft); }
  svg { width:19px; height:19px; fill:none; stroke-width:3; transform:rotate(-90deg); flex:none; }
  .track { stroke:var(--ds-color-border); }
  .fill { stroke:var(--ds-color-accent-text); stroke-linecap:round; }
  .animate .fill { transition:stroke-dasharray .24s ease-out; }
  .near .fill { stroke:var(--ds-color-warning-text); }
  .percentage { color:var(--ds-color-muted); font-weight:600; }
  .window { position:absolute; z-index:12; inset-block-end:calc(100% + 12px); inset-inline-end:var(--ds-space-3); width:min(350px, calc(100% - 16px)); padding:var(--ds-space-4); background:var(--ds-color-surface); border:1px solid var(--ds-color-border-strong); border-radius:var(--ds-radius-control); box-shadow:var(--ds-shadow-popover); animation:enter .2s ease-out; box-sizing:border-box; font-size:var(--ds-font-nav); }
  header { display:flex; align-items:flex-start; justify-content:space-between; gap:var(--ds-space-2); margin-bottom:var(--ds-space-4); }
  h3 { margin:0; font-weight:600; font-size:var(--ds-font-nav); }
  p { margin:0; }
  header p,.note,.scale,small { color:var(--ds-color-muted); font-size:var(--ds-font-caption); }
  .usage { display:flex; justify-content:space-between; align-items:baseline; gap:var(--ds-space-2); font-variant-numeric:tabular-nums; }
  .usage strong { font-size:1.45rem; letter-spacing:-.025em; }
  .status { color:var(--ds-color-accent-text); font-size:var(--ds-font-caption); font-weight:600; }
  .bar { position:relative; height:20px; border:1px solid var(--ds-color-border); border-radius:5px; overflow:hidden; margin:var(--ds-space-2) 0; background:var(--ds-color-background); }
  .bar-fill,.previous { position:absolute; inset-block:0; inset-inline-start:0; background:var(--ds-color-accent-text); border-radius:3px; }
  .bar-fill.animate { transition:width .24s ease-out, background .24s ease-out; }
  .bar-fill.near { background:var(--ds-color-warning-text); }
  .previous { animation:reclaim .3s ease-out both; }
  .scale { display:flex; justify-content:space-between; }
  .reclaim { display:flex; gap:var(--ds-space-2); align-items:flex-start; margin-top:var(--ds-space-4); padding-top:var(--ds-space-3); border-top:1px solid var(--ds-color-border-subtle); }
  .reclaim :global(svg) { color:var(--ds-color-accent-text); flex:none; }
  .note { margin-top:var(--ds-space-3); }
  .execution { display:flex; align-items:center; justify-content:space-between; gap:var(--ds-space-2); margin-top:var(--ds-space-3); }
  .execution select { max-width:65%; }
  @keyframes enter { from { opacity:0; transform:translateY(6px); } to { opacity:1; transform:translateY(0); } }
  @keyframes reclaim { from { opacity:.25; } to { opacity:0; } }
  @media(max-width:650px) { .context-label { display:none; } .context-trigger { padding-inline:var(--ds-space-1); } }
  @media(prefers-reduced-motion:reduce) { .window,.previous { animation:none; } .previous { display:none; } .animate .fill,.bar-fill.animate { transition:none; } }
  .context-label{display:none}
  .context-trigger{min-height:29px;padding:4px 7px;gap:7px;font-size:11px}
  .context-trigger svg{width:17px;height:17px}
</style>
