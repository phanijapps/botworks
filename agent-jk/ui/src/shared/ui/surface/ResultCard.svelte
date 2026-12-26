<script lang="ts">
  import { FileText } from '@lucide/svelte';
  import type { components } from '../../api/schema';
  import { surfaceImageURL } from '../../api/client';
  import ChartBlock from './ChartBlock.svelte';
  import ImageBlock from './ImageBlock.svelte';
  import ImageCarousel from './ImageCarousel.svelte';
  import { stickers } from './visual-data';
  import { resultBlocks } from './result-output';

  type Card = components['schemas']['AgentSurface'];
  type Block = components['schemas']['SurfaceComponent'];

  let { surface, preview = false, hideSources = false, onreview }: {
    surface: Card;
    preview?: boolean;
    hideSources?: boolean;
    onreview?: (target: HTMLButtonElement) => void;
  } = $props();

  let groups = $derived.by(() => {
    const groups: Block[][] = [];
    const blocks = resultBlocks(surface, preview);
    for (const block of blocks) {
      if(hideSources && block.component==='Sources' && blocks.some(item=>item.component!=='Sources')) continue;
      const last = groups.at(-1);
      if (block.component === 'Image' && last?.[0].component === 'Image') last.push(block);
      else groups.push([block]);
    }
    return groups;
  });
  const lead = $derived(groups[0]?.[0]);
  const leadMetrics = $derived(groups[1]?.[0]);
  const singleTable = $derived(groups.length === 1 && lead?.component === 'Table');
  const hasLeadMetrics = $derived(lead?.component === 'Summary'
    && leadMetrics?.component === 'Metrics' && leadMetrics.rows?.length === 1);
  let hiddenStickers = $state<Record<string, boolean>>({});


</script>

{#snippet grid(block: Block)}
  {#if block.text}<p>{block.text}</p>{/if}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Allow keyboard users to scroll a wide table.) -->
  <div class="table-scroll" role="region" aria-label={block.title} tabindex="0">
    <table aria-label={block.title}>
      <thead><tr>{#each block.columns ?? [] as column}<th scope="col">{column}</th>{/each}</tr></thead>
      <tbody>
        {#each block.rows ?? [] as row}
          <tr>{#each row as value}<td>{value}</td>{/each}</tr>
        {/each}
      </tbody>
    </table>
  </div>
{/snippet}

{#if groups.length}
  <div class="result-card" class:with-lead-metrics={hasLeadMetrics} class:single-table={singleTable} role="group" aria-label="Generated result">
    {#if hasLeadMetrics && lead}<h3 class="result-heading">{lead.title}</h3>{/if}
    {#each groups as group (group[0].id)}
      {@const block = group[0]}
      {@const isLead = block === lead && block.component === 'Summary'}
      {@const isLeadMetrics = hasLeadMetrics && block === leadMetrics}
      {#if group.length > 1}
        <ImageCarousel blocks={group} messageId={surface.message.createSurface.surfaceId} {preview} />
      {:else if block.component === 'Sources'}
        <details><summary>{block.title}</summary>{@render grid(block)}</details>
      {:else}
        <section aria-label={block.title} class:lead-summary={isLead} class:summary-metrics={isLeadMetrics}>
          {#if !isLead || !hasLeadMetrics}<h3 class:result-heading={isLead || singleTable}>{#if singleTable}<FileText size={15} aria-hidden="true" />{/if}{block.title}</h3>{/if}
          {#if block.component === 'Summary'}
            <p class="summary" class:emphasis={isLead && !!block.text && block.text.length <= 80 && !block.text.includes('\n')}>{block.text}</p>
          {:else if isLeadMetrics}
            {#if block.text}<p>{block.text}</p>{/if}
            <dl class="metric-values">
              {#each block.columns ?? [] as label, i}
                <div><dt>{label}</dt><dd>{block.rows?.[0]?.[i]}</dd></div>
              {/each}
            </dl>
          {:else if block.component === 'Chart' && block.chart}
            <ChartBlock chart={block.chart} title={block.title ?? 'Chart'} />
            {#if block.text}<p>{block.text}</p>{/if}
          {:else if block.component === 'Image' && block.image}
            <ImageBlock image={block.image} title={block.title ?? 'Image'}
              source={preview ? '/icon-192.png' : surfaceImageURL(surface.message.createSurface.surfaceId, block.id)} />
            {#if block.text}<p>{block.text}</p>{/if}
          {:else if block.component === 'Sticker' && block.sticker}
            {#if !hiddenStickers[block.id]}
              <span class="sticker" role="img" aria-label={stickers[block.sticker].label}>{stickers[block.sticker].symbol}</span>
              {#if block.text}<p>{block.text}</p>{/if}
            {/if}
            {#if !preview}
              <button type="button" class="studio-btn" aria-expanded={!hiddenStickers[block.id]}
                onclick={() => { hiddenStickers[block.id] = !hiddenStickers[block.id]; }}>
                {hiddenStickers[block.id] ? 'Show sticker' : 'Hide sticker'}
              </button>
            {/if}
          {:else}{@render grid(block)}{/if}
        </section>
      {/if}
    {/each}
    {#if onreview}
      <button type="button" class="studio-btn" onclick={(event) => onreview?.(event.currentTarget)}>View companion findings</button>
    {/if}
  </div>
{/if}

<style>
  .result-card { display: grid; gap: var(--ds-space-3); min-width: 0; padding: var(--ds-space-4);
    margin-block: var(--ds-space-3); border: 1px solid var(--ds-color-workspace-outline);
    border-radius: var(--ds-radius-md, 8px); background: var(--ds-color-result-body); }
  section, details { min-width: 0; }
  h3, summary { font-size: var(--ds-font-body); font-weight: 600; }
  summary { cursor: pointer; }
  p { margin-block: var(--ds-space-2); overflow-wrap: anywhere; }
  .sticker { display: grid; inline-size: max-content; place-items: center; padding: var(--ds-space-2); font-size: 2.5rem; line-height: 1; }
  .summary { white-space: pre-wrap; }
  .table-scroll { overflow: auto; margin-block-start: var(--ds-space-2); }
  table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; text-align: left; }
  th, td { padding: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border-subtle);
    vertical-align: top; overflow-wrap: anywhere; }
  th { color: var(--ds-color-muted); font-weight: 600; }
  button { justify-self: start; }
  .result-heading {
    margin: calc(-1 * var(--ds-space-4)) calc(-1 * var(--ds-space-4)) var(--ds-space-3);
    padding: var(--ds-space-2) var(--ds-space-4); border-radius: 7px 7px 0 0;
    background: var(--ds-color-result-header); color: var(--ds-color-result-header-text);
    font-size: var(--ds-font-caption); overflow-wrap: anywhere;
  }
  .lead-summary > .summary.emphasis {
    font: 650 clamp(1.4rem, calc(2rem * var(--ds-type-scale)), 2.5rem)/1.15 Georgia, serif;
    letter-spacing: -.035em;
  }
  .with-lead-metrics { grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); }
  .with-lead-metrics > :not(.lead-summary, .summary-metrics) { grid-column: 1 / -1; }
  .with-lead-metrics > .result-heading { margin-block-end: 0; }
  .summary-metrics {
    border-inline-start: 1px solid var(--ds-color-border-subtle); padding-inline-start: var(--ds-space-3);
  }
  .metric-values { margin: var(--ds-space-2) 0 0; display: grid; gap: var(--ds-space-1); }
  .metric-values > div { display: flex; align-items: baseline; flex-wrap: wrap; gap: var(--ds-space-2); }
  .metric-values dt { color: var(--ds-color-muted); }
  .metric-values dd { margin: 0; font-variant-numeric: tabular-nums; font-weight: 680; }
  .metric-values dd { order: -1; font-size: var(--ds-font-dialog); }
  @media (max-width: 580px) {
    .with-lead-metrics {
      grid-template-columns: minmax(0, 1fr);
    }
    .summary-metrics { border: 0; padding: 0; }
  }
  :is(th, td) { padding-inline: 0 var(--ds-space-2); }
  details > summary {
    color: var(--ds-color-accent-text); text-decoration: underline; text-underline-offset: 3px;
  }
  .single-table{padding:0;gap:0;border:1px solid var(--ds-color-border);border-radius:9px;overflow:hidden;font-size:calc(12px * var(--ds-type-scale))}
  .single-table .result-heading{margin:0;padding:9px 13px;min-height:42px;display:flex;align-items:center;gap:8px;border-radius:0;font-size:calc(12px * var(--ds-type-scale))}
  .single-table .table-scroll{margin:0}
  .single-table th,.single-table td{padding:9px 13px;line-height:1.5}
  .single-table th{font-size:calc(11px * var(--ds-type-scale));font-weight:500}
  .single-table tr:first-child td:first-child{font-weight:650}
</style>
