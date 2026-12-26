<script lang="ts">
  // The neighbourhood drawing (memory-browse design): the anchor at the
  // centre of a ring of neighbours (one node per entity), one edge per
  // relationship — labelled with the verb, weighted by confidence,
  // arrowheads from → to; parallel edges to the same neighbour share the
  // node and offset their labels along the line. The SVG is aria-hidden —
  // the list beside it is the keyboard and screen-reader surface. Colours
  // are semantic tokens only.
  import { along, markerId, radialLayout, type NeighbourRow } from './memory-rules';

  let { anchorName, rows, size = 320, selectedId = null }: { anchorName: string; rows: NeighbourRow[]; size?: number; selectedId?: string | null } = $props();

  const layout = $derived(radialLayout('', rows, size));
  const R = 16; // node radius
  function short(id: string): string { return id.length > 14 ? `${id.slice(0, 12)}…` : id; }
  const MARKER = $derived(markerId(anchorName));
</script>

<!-- The drawing is decoration for sighted users: aria-hidden, it mirrors the
     accessible list beside it (memory-browse "Keyboard and screen reader"). -->
<svg class="neighbourhood" viewBox="0 0 {size} {size}" width={size} height={size} aria-hidden="true" data-anchor={anchorName}>
  <defs>
    <marker id={MARKER} viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="auto-start-reverse">
      <path d="M 0 0 L 10 5 L 0 10 z" class="arrow" />
    </marker>
  </defs>
  {#each layout.nodes as n, i (n.id)}
    {@const row = rows[i]}
    {#each row.rels as rel, j (rel.id)}
      {@const label = along(layout.anchor.x, layout.anchor.y, n.x, n.y, 0.3 + 0.16 * j)}
      <line x1={layout.anchor.x} y1={layout.anchor.y} x2={n.x} y2={n.y} class="edge {rel.direction}" class:selected={selectedId === rel.id} stroke-opacity={0.35 + rel.confidence * 0.65} marker-end={rel.direction === 'out' ? `url(#${MARKER})` : undefined} marker-start={rel.direction === 'in' ? `url(#${MARKER})` : undefined} />
      <text x={label.x} y={label.y - 4} class="edge-label" text-anchor="middle">{rel.verb}</text>
    {/each}
  {/each}
  {#each layout.nodes as n, i (n.id)}
    <g class="node">
      <circle cx={n.x} cy={n.y} r={R} />
      <text x={n.x} y={n.y + R + 12} text-anchor="middle">{rows[i].name}</text>
      <text x={n.x} y={n.y + 4} text-anchor="middle" class="node-id">{short(n.id)}</text>
    </g>
  {/each}
  <g class="anchor">
    <circle cx={layout.anchor.x} cy={layout.anchor.y} r={R + 6} />
    <text x={layout.anchor.x} y={layout.anchor.y + 4} text-anchor="middle">{anchorName}</text>
  </g>
</svg>

<style>
  .neighbourhood { max-width: 100%; height: auto; }
  .node circle { fill: var(--ds-color-field); stroke: var(--ds-color-border-strong); stroke-width: 1.5; }
  .anchor circle { fill: var(--ds-color-accent-soft); stroke: var(--ds-color-accent); stroke-width: 2; }
  .edge { stroke: var(--ds-color-muted); stroke-width: 1.5; }
  .edge.in { stroke-dasharray: 4 3; }
  .edge.selected { stroke: var(--ds-color-accent); stroke-width: 3; }
  .edge-label, text { fill: var(--ds-color-text); font-size: 11px; font-family: var(--ds-font-control); }
  .node-id { fill: var(--ds-color-muted); font-size: 8px; }
  .arrow { fill: var(--ds-color-muted); }
</style>
