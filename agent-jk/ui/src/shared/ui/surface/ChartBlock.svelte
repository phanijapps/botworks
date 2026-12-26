<script lang="ts">
  import type { components } from '../../api/schema';

  let { chart, title }: { chart: components['schemas']['SurfaceChart']; title: string } = $props();

  const width = 600;
  const height = 228;
  const inset = { top: 14, right: 18, bottom: 32, left: 62 };
  const plotWidth = width - inset.left - inset.right;
  const plotHeight = height - inset.top - inset.bottom;
  let values = $derived(chart.series.flatMap((series) => series.values));
  let low = $derived(chart.kind === 'bar' ? Math.min(0, ...values) : Math.min(...values));
  let high = $derived(chart.kind === 'bar' ? Math.max(0, ...values) : Math.max(...values));
  let minimum = $derived(low === high ? low - 1 : low);
  let maximum = $derived(low === high ? high + 1 : high);
  let slot = $derived(plotWidth / chart.labels.length);
  let barWidth = $derived(Math.min(28, slot * .76 / chart.series.length));
  let ticks = $derived(Array.from({ length: 5 }, (_, index) => minimum + (maximum - minimum) * index / 4));
  let exact = new Intl.NumberFormat(undefined, { maximumSignificantDigits: 15 });
  let compact = new Intl.NumberFormat(undefined, { notation: 'compact', maximumSignificantDigits: 3 });

  function x(index: number) { return inset.left + (index + .5) * slot; }
  function y(value: number) { return inset.top + (1 - (value - minimum) / (maximum - minimum)) * plotHeight; }
  function short(label: string) { return label.length > 12 ? label.slice(0, 11) + '…' : label; }
</script>

<figure>
  {#if chart.unit}<figcaption>{chart.unit}</figcaption>{/if}
  <svg viewBox="0 0 {width} {height}" aria-hidden="true">
    {#each ticks as tick}
      <line class="grid-line" x1={inset.left} x2={width - inset.right} y1={y(tick)} y2={y(tick)} />
      <text class="tick" x={inset.left - 8} y={y(tick)} text-anchor="end" dominant-baseline="middle">{compact.format(tick)}</text>
    {/each}
    {#if chart.kind === 'bar'}
      <line class="axis" x1={inset.left} x2={width - inset.right} y1={y(0)} y2={y(0)} />
    {/if}
    {#each chart.labels as label, index}
      {#if index % Math.ceil(chart.labels.length / 6) === 0}
        <text class="tick" x={x(index)} y={height - 10} text-anchor="middle">{short(label)}</text>
      {/if}
    {/each}
    {#each chart.series as series, seriesIndex}
      <g class="series series-{seriesIndex}">
        {#if chart.kind === 'line'}<polyline points={series.values.map((v, i) => `${x(i)},${y(v)}`).join(' ')} />{/if}
        {#each series.values as value, index}
          {#if chart.kind === 'line'}
            <circle cx={x(index)} cy={y(value)} r="4"><title>{series.name}, {chart.labels[index]}: {exact.format(value)}</title></circle>
          {:else}
            <rect x={x(index) + (seriesIndex - chart.series.length / 2) * barWidth} width={barWidth - 1}
              y={Math.min(y(value), y(0))} height={Math.max(1, Math.abs(y(value) - y(0)))} rx="1">
              <title>{series.name}, {chart.labels[index]}: {exact.format(value)}</title>
            </rect>
          {/if}
        {/each}
      </g>
    {/each}
  </svg>
  <ul aria-label="Chart legend">
    {#each chart.series as series, index}
      <li class="series series-{index}"><span aria-hidden="true"></span>{series.name}</li>
    {/each}
  </ul>
</figure>
<details>
  <summary>View data</summary>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex (Keyboard users can scroll a wide data table.) -->
  <div class="table-scroll" role="region" aria-label={title + ' data'} tabindex="0">
    <table aria-label={title + (chart.unit ? ' (' + chart.unit + ')' : '')}>
      <thead><tr><th scope="col">Label</th>{#each chart.series as series}<th scope="col">{series.name}</th>{/each}</tr></thead>
      <tbody>
        {#each chart.labels as label, index}
          <tr><th scope="row">{label}</th>{#each chart.series as series}<td>{exact.format(series.values[index])}</td>{/each}</tr>
        {/each}
      </tbody>
    </table>
  </div>
</details>

<style>
  figure { margin: 0; }
  figcaption { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  svg { display: block; width: 100%; max-height: 19rem; overflow: visible; }
  .grid-line { stroke: var(--ds-color-border); }
  .axis { stroke: var(--ds-color-muted); }
  .tick { fill: var(--ds-color-muted); font-size: 13px; }
  .series { --series-color: var(--ds-color-accent-text); }
  .series-1 { --series-color: var(--ds-color-success-text); }
  .series-2 { --series-color: var(--ds-color-warning-text); }
  .series-3 { --series-color: var(--ds-color-danger-text); }
  .series-1 polyline { stroke-dasharray: 7 3; }
  .series-2 polyline { stroke-dasharray: 3 3; }
  .series-3 polyline { stroke-dasharray: 9 3 2 3; }
  rect, circle { fill: var(--series-color); }
  polyline { fill: none; stroke: var(--series-color); stroke-width: 2.5; }
  ul { display: flex; flex-wrap: wrap; gap: var(--ds-space-2) var(--ds-space-4); list-style: none; margin: 0 0 var(--ds-space-2); padding: 0; }
  li { display: flex; align-items: center; gap: var(--ds-space-2); }
  li span { inline-size: .6rem; block-size: .6rem; border-radius: var(--ds-radius-sm); background: var(--series-color); }
  summary { cursor: pointer; }
  .table-scroll { overflow: auto; margin-block-start: var(--ds-space-2); }
  table { width: 100%; border-collapse: collapse; font-variant-numeric: tabular-nums; text-align: left; }
  th, td { padding: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border); overflow-wrap: anywhere; }
</style>
