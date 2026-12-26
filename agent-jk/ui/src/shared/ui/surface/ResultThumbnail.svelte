<script lang="ts">
  import { resultBlocks } from './result-output';
  import type { AgentSurface } from '../../api/client';
  let { surface }: { surface: AgentSurface } = $props();
  const block = $derived(resultBlocks(surface).find(item => item.component === 'Table' || item.component === 'Metrics' || item.component === 'Chart'));
  const rows = $derived.by(() => {
    if (Array.isArray(block?.chart?.labels) && Array.isArray(block?.chart?.series) && Array.isArray(block.chart.series[0]?.values)) return block.chart.labels.slice(0, 5).map((name, i) => ({ name, value: block.chart!.series[0].values[i], label: String(block.chart!.series[0].values[i]) }));
    if (!Array.isArray(block?.rows) || (block.columns?.length ?? 0) < 2) return [];
    return block.rows.filter(row => Array.isArray(row) && typeof row[0] === 'string' && typeof row[1] === 'string').slice(0, 5).map(row => ({ name: row[0], value: Number(row[1].replace(/^[$€£]/, '').replaceAll(',', '').trim()), label: row[1] }));
  });
  const numeric = $derived(rows.length > 1 && rows.every(row => Number.isFinite(row.value) && row.value >= 0));
  const max = $derived(Math.max(1, ...rows.map(row => row.value)));
</script>
{#if block?.component === 'Table' && block.rows?.length}
  <div class="mini-table" aria-label={block.title || 'Table preview'}>{#each Array.from({length:Math.min(6,(block.columns?.length ?? 3)*2)}) as _, i}<i class:heading={i<(block.columns?.length ?? 3)}></i>{/each}</div>
{:else if numeric}
  <div class="thumbnail" aria-label={block?.title || 'Result preview'}>
    {#each rows as row, i (i)}
      <div class="column">
        <strong>{row.label}</strong><div class="bar-space"><span class="bar" style:height={`${Math.min(100, row.value / max * 100)}%`}></span></div><small title={row.name}>{row.name}</small>
      </div>
    {/each}
  </div>
{:else if Array.isArray(block?.rows) && block.rows.length}
  <div class="table-preview">
    {#each block.rows.filter(row => Array.isArray(row) && typeof row[0] === 'string').slice(0, 3) as row, i (i)}<div><span>{row[0]}</span>{#if row[1]}<strong>{row[1]}</strong>{/if}</div>{/each}
  </div>
{/if}
<style>
  .thumbnail { display: flex; justify-content: space-around; align-items: end; gap: var(--ds-space-2); padding: var(--ds-space-2) 0 var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); margin-bottom: var(--ds-space-3); }
  .column { display: flex; flex: 1; min-width: 0; flex-direction: column; align-items: center; gap: var(--ds-space-1); font-size: var(--ds-font-caption); }
  .bar-space { height: 68px; width: 100%; display: flex; justify-content: center; align-items: end; }
  .bar { display: block; width: min(70%, 36px); background: var(--ds-color-result-header); border-radius: var(--ds-space-1) var(--ds-space-1) 0 0; }
  small { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  .table-preview { margin-block-end: var(--ds-space-3); padding-block: var(--ds-space-2); }
  .table-preview div { display: flex; justify-content: space-between; gap: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border-subtle); padding-block: var(--ds-space-1); overflow-wrap: anywhere; }
  .mini-table{display:grid;grid-template-columns:2fr 1fr 1fr;gap:4px;background:var(--ds-color-hover);border-radius:5px;padding:9px;height:55px}
  .mini-table i{background:var(--ds-color-index-border);border-radius:2px}
  .mini-table .heading{background:var(--ds-color-accent-text)}
</style>
