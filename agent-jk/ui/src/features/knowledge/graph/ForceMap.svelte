<script lang="ts">
  // The force-directed knowledge map (knowledge-graph D2/D3/D5): d3-force
  // for the layout math, SVG in Svelte 5 for the drawing — so every node is
  // real DOM (themeable through the --ds-* roles, focusable, named to a
  // screen reader). One component, no store of its own: it takes the
  // payload and the viewport, owns the simulation, and reports selection
  // upward. Pure derivations live in graph-layout.ts / graph-style.ts.
  import { untrack } from 'svelte';
  import { select } from 'd3-selection';
  import { zoom, zoomIdentity } from 'd3-zoom';
  import { bounds, createSimulation, curveControl, fitTransform, pin, toLayout, trimToCircle, unpinAll, type LayoutLink, type LayoutNode } from './graph-layout';
  import { orbitLayout, type OrbitLayout } from './graph-orbit';
  import { bodyRadius, dashFor, edgeOpacity, neighbourhood, normalise, shortLabel, showLabel, statesOf, staleShareArc, STATE_LABEL, typeRole, type KnowledgeGraph } from './graph-style';
  import { svgDocument } from './graph-inspector';

  // `mode`: `orbits` (the default — the galaxy grammar: each realm a sun, each
  // type a ring, each entity a body) or `field` (the force layout — clusters).
  let { graph, selected, onselect, onstats, mode = 'orbits', realmHue }: { graph: KnowledgeGraph; selected: string | null; onselect: (id: string | null) => void; onstats?: (line: string) => void; mode?: 'orbits' | 'field'; realmHue: (realm: string) => string } = $props();

  const payload = $derived(normalise(graph));
  const data = $derived(toLayout(payload.items, payload.relationships));
  let width = $state(0);
  let height = $state(0);
  let transform = $state<{ k: number; x: number; y: number }>(zoomIdentity);
  let hovered = $state<string | null>(null);
  let svgEl = $state<SVGSVGElement | null>(null);
  let sim: ReturnType<typeof createSimulation> | null = null;
  // The orbit layout's guides: suns and rings (null in the field).
  let orbit = $state<OrbitLayout | null>(null);
  const reduced = $derived(typeof matchMedia !== 'undefined' && matchMedia('(prefers-reduced-motion: reduce)').matches);

  // Focus mode: what stays lit when a node is hovered or selected.
  const focus = $derived(hovered ?? selected);
  const lit = $derived(focus ? neighbourhood(focus, payload.relationships) : null);
  // byId: the layout nodes keyed for the edges' endpoints.
  const byId = $derived(new Map(data.nodes.map((n) => [n.id, n])));
  // Edges against the layout nodes (positions read on every tick). d3-force
  // replaces a link's source/target with the node OBJECTS once the simulation
  // runs, so resolve either form — never assume the string survives.
  const endpoint = (end: string | LayoutNode): LayoutNode => (typeof end === 'string' ? byId.get(end)! : end);
  const edges = $derived(data.links.map((l) => ({ ...l, s: endpoint(l.source), t: endpoint(l.target) })));

  // d3-force mutates the node objects IN PLACE — Svelte cannot see that, so
  // the template must depend on something that changes every tick. `tick`
  // is that; `laidOut` re-reads the positions on each tick and is what the
  // markup iterates. (The first version incremented `tick` but nothing read
  // it: the live window drew every node at the origin.)
  let tick = $state(0);
  // Each tick yields NEW node objects — two reasons, both load-bearing:
  // Svelte compares by identity (the same array twice is "no change"), and
  // keyed block re-renders only when its ITEM changed — d3 moves the same
  // objects, so the array alone is not enough; each tick must yield new
  // node objects (shallow copies carrying the moved x/y) for the keyed
  // blocks to see a change. (Without this the live window drew every node
  // at the origin while the simulation ticked 24 times.)
  type Placed = LayoutNode & { x: number; y: number };
  const laidOut = $derived.by(() => {
    tick;
    return data.nodes.map((n) => ({ ...n })) as Placed[];
  });
  const byPlaced = $derived(new Map(laidOut.map((n) => [n.id, n])));
  const laidEdges = $derived.by(() => {
    tick;
    return edges.map((e) => ({ ...e, s: byPlaced.get(e.s.id)!, t: byPlaced.get(e.t.id)! }));
  });

  // Build the simulation once the PAYLOAD and the element's measured size are
  // both in hand — never before: a 0×0 viewport places every node at the
  // origin. The size and the element are read OUTSIDE untrack so a late
  // measurement re-runs this (the live window's fetch beats the first
  // measure; a test's stubbed one may not). `tick` is read only inside the
  // callbacks, through untrack.
  // The orbit layout: deterministic, applied whenever the payload, the mode
  // or the measured size changes — positions are written onto the layout
  // nodes, and `tick` tells the markup to re-read them (the same signal the
  // simulation uses).
  function applyOrbit() {
    unpinAll(data.nodes);
    orbit = orbitLayout(data, width, height);
    tick++;
  }
  $effect(() => {
    graph;
    mode;
    if (!svgEl || width === 0 || height === 0) return;
    untrack(() => {
      untrackSim();
      if (mode === 'orbits') {
        applyOrbit();
        return;
      }
      orbit = null;
      sim = createSimulation(data, { width, height, reducedMotion: reduced }, () => { tick++; });
    });
    return () => { sim?.stop(); sim = null; };
  });

  function untrackSim() { sim?.stop(); sim = null; }
  // Exposed to the window's toolbar through the component instance.
  export function relayout() {
    unpinAll(data.nodes);
    fitted = false;
    manual = false;
    if (mode === 'orbits') { if (width > 0 && height > 0) applyOrbit(); return; }
    sim?.alpha(0.5).restart();
  }
  export function fit() {
    const box = bounds(data.nodes);
    if (!box) return;
    const t = fitTransform(box, width, height);
    manual = false;
    transform = t;
    if (svgEl) select(svgEl).call(zoom<SVGSVGElement, unknown>().transform, zoomIdentity.translate(t.x, t.y).scale(t.k));
    manual = false; // the programmatic transform fires the zoom handler; it is not the operator's
  }
  export function pause(v: boolean) { if (v) sim?.stop(); else sim?.alpha(0.3).restart(); }
  export function simulate(v: boolean) { if (v) sim?.alpha(0.3).restart(); else sim?.stop(); }
  /** The map as a standalone SVG document (the export): the current viewport's markup with the role tokens inlined. */
  export function exportSvg(): string { return svgEl ? svgDocument(svgEl) : ''; }

  // A manual zoom or pan ends the automatic fitting (declared before the
  // effects that read it).
  let manual = $state(false);
  // Zoom and pan: wheel about the cursor, drag, pinch; 0.25×–4×; the fit on load.
  $effect(() => {
    if (!svgEl || width === 0) return;
    const g = select(svgEl);
    const z = zoom<SVGSVGElement, unknown>().scaleExtent([0.25, 4]).on('zoom', (ev) => { transform = ev.transform; manual = true; });
    g.call(z);
    return () => { g.on('.zoom', null); };
  });

  // Fit once the layout has converged (or immediately under reduced motion).
  // Fit once the layout has converged (or immediately under reduced motion):
  // the fit runs at most until the simulation cools, then never again.
  let fitted = $state(false);
  $effect(() => {
    graph;
    fitted = false;
  });
  // The fit runs as soon as the layout has a shape — alpha ≤ 0.1, which the
  // synchronous settle reaches on creation — and then again on each tick
  // while the last stretch plays out, so the graph is always in view; it
  // stops once the simulation cools, and never overrides a manual zoom.
  $effect(() => {
    tick;
    untrack(() => {
      if (width === 0) return;
      if (mode === 'orbits') {
        if (!manual && !fitted) { fit(); fitted = true; }
        return;
      }
      if (!sim) return;
      if (sim.alpha() === 0 || fitted) return;
      if (!reduced && sim.alpha() > 0.1) return;
      if (manual) { fitted = true; return; }
      fit();
      if (sim.alpha() <= 0.02) fitted = true;
    });
  });

  // source maps a placed copy back to d3's object — the one the drag pins.
  const originals = $derived(new Map(data.nodes.map((n) => [n.id, n])));
  function source(n: LayoutNode): LayoutNode { return originals.get(n.id) ?? n; }
  function nodeTransform(n: LayoutNode): string { return `translate(${n.x},${n.y})`; }
  function edgePath(e: { s: LayoutNode; t: LayoutNode }): string {
    const r1 = bodyRadius(e.s.records) + 2, r2 = bodyRadius(e.t.records) + 2;
    const a = trimToCircle(e.s.x, e.s.y, e.t.x, e.t.y, r1);
    const b = trimToCircle(e.t.x, e.t.y, e.s.x, e.s.y, r2);
    const c = curveControl(a.x, a.y, b.x, b.y);
    return `M${a.x},${a.y} Q${c.cx},${c.cy} ${b.x},${b.y}`;
  }
  function edgeStroke(e: { s: LayoutNode; t: LayoutNode }): string {
    return `var(${typeRole(e.s.type)})`; // an edge takes its source's hue; a gradient per type pair is a follow-up
  }
  function dimmed(id: string): boolean { return lit !== null && !lit.has(id); }
  function edgeDimmed(e: { s: LayoutNode; t: LayoutNode }): boolean { return lit !== null && !(lit.has(e.s.id) && lit.has(e.t.id)); }
  function relit(id: string): boolean { return lit?.has(id) ?? false; }
  // The body's state (the galaxy grammar's status): computed against the
  // payload's edges, named for the screen reader and drawn as marks.
  const states = $derived(new Map(payload.items.map((n) => [n.id, statesOf(n, payload.relationships)])));
  function isState(id: string, state: string): boolean { return states.get(id)?.some((s) => s === state) ?? false; }
  function stateText(id: string): string {
    const st = states.get(id) ?? [];
    return st.length ? ` — ${st.map((s) => STATE_LABEL[s]).join(', ')}` : '';
  }
  const realmLabel = (realm: string) => (realm === 'legacy' ? 'legacy — needs a decision' : realm.replace(/^ward:/, 'ward · '));

  let dragging: string | null = null;
  // The pointer's offset from the node's centre at drag start, so the node
  // does not jump to the cursor.
  const dragOffset = new Map<string, { x: number; y: number }>();
  function dragStart(ev: PointerEvent, n: LayoutNode) {
    if (ev.button !== 0) return;
    ev.stopPropagation();
    dragging = n.id;
    (ev.currentTarget as Element).setPointerCapture(ev.pointerId);
    const [px, py] = toLocal(ev);
    dragOffset.set(n.id, { x: n.x - px, y: n.y - py });
  }
  function dragMove(ev: PointerEvent, n: LayoutNode) {
    if (dragging !== n.id) return;
    const [px, py] = toLocal(ev);
    const off = dragOffset.get(n.id) ?? { x: 0, y: 0 };
    pin(n, px + off.x, py + off.y);
    if (sim) sim.alpha(0.3).restart(); // reheat around the dragged node (the field)
    tick++;
  }
  function dragEnd(ev: PointerEvent, n: LayoutNode) {
    if (dragging !== n.id) return;
    dragging = null;
    (ev.currentTarget as Element).releasePointerCapture(ev.pointerId);
  }
  function toLocal(ev: PointerEvent): [number, number] {
    const pt = svgEl!.createSVGPoint();
    pt.x = ev.clientX; pt.y = ev.clientY;
    const p = pt.matrixTransform(svgEl!.getScreenCTM()!.inverse());
    return [(p.x - transform.x) / transform.k, (p.y - transform.y) / transform.k];
  }
  // Keyboard: ← ↑ → → move focus to the nearest node in that direction (spatial).
  let focusIdx = $state(0);
  function spatial(ev: KeyboardEvent) {
    const current = data.nodes[focusIdx];
    if (!current) return;
    const dirs: Record<string, [number, number]> = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] };
    const d = dirs[ev.key];
    if (!d) return;
    ev.preventDefault();
    let best = -1, bestScore = Infinity;
    data.nodes.forEach((n, i) => {
      if (i === focusIdx) return;
      const dx = n.x - current.x, dy = n.y - current.y;
      const along = dx * d[0] + dy * d[1];
      if (along <= 0) return;
      const score = along + Math.abs(dx * d[1] - dy * d[0]) * 2; // prefer straight ahead
      if (score < bestScore) { bestScore = score; best = i; }
    });
    if (best >= 0) { focusIdx = best; svgEl?.querySelectorAll<SVGGElement>('[data-node]')[best]?.focus(); }
  }
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape') { onselect(null); } }} />

<div class="map" bind:clientWidth={width} bind:clientHeight={height} role="group" aria-label="Knowledge graph map">
  <!-- role="application": the map owns its arrow keys (spatial navigation between nodes). -->
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions (role="application" owns its arrow keys; Svelte cannot see the role) -->
  <svg bind:this={svgEl} viewBox="0 0 {width} {height}" width={width} height={height} role="application" aria-label="Knowledge graph — arrow keys move between nodes, Enter opens one, Escape clears" onkeydown={spatial}>
    <defs>
      <pattern id="graph-dots" width="24" height="24" patternUnits="userSpaceOnUse">
        <circle cx="1" cy="1" r="1" fill="var(--ds-color-border-subtle)" />
      </pattern>
        <marker id="graph-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse" markerUnits="strokeWidth">
        <path d="M0,0 L10,5 L0,10 z" fill="var(--ds-color-muted)" />
        </marker>
    </defs>
    {#if width > 0}
      <rect class="grid" width={width} height={height} fill="url(#graph-dots)" opacity={transform.k > 2 ? 0 : Math.max(0, 1 - (transform.k - 1) / 1)} />
      <!-- The background: a click clears the selection (Escape does too), a double-click fits. Pointer conveniences over a keyboard-complete map.
           It sits BENEATH the content: above it, a transparent rect intercepted every click on a body (selection by mouse never landed). -->
      <rect class="capture" role="presentation" aria-hidden="true" width={width} height={height} fill="transparent" onclick={() => onselect(null)} ondblclick={() => fit()} />
      <g transform={`translate(${transform.x},${transform.y}) scale(${transform.k})`}>
        <!-- The systems (orbit mode): a realm is a sun with a dashed boundary; its types are rings round it, `other` dashed. -->
        {#if orbit}
          <g class="guides" aria-hidden="true">
            {#each orbit.rings as ring (ring.realm + ring.type)}
              <circle class="ring-guide" class:dashed={ring.type === 'other'} cx={ring.x} cy={ring.y} r={ring.r} />
              {#if transform.k >= 0.7}
                <text class="ring-label" x={ring.x} y={ring.y - ring.r - 3} text-anchor="middle">{ring.type}</text>
              {/if}
            {/each}
            {#each orbit.suns as sun (sun.realm)}
              {@const sunId = `graph-sun-${orbit.suns.indexOf(sun)}`}
              <g class="system" class:legacy={sun.legacy} style={`--sun: ${realmHue(sun.realm)}`}>
                <!-- The glow is defined HERE, inside the system: its stops inherit the realm's colour. In <defs> they
                     inherited nothing and every sun glowed grey. -->
                <radialGradient id={sunId}>
                  <stop offset="0" style="stop-color: var(--sun); stop-opacity: 0.55" />
                  <stop offset="0.55" style="stop-color: var(--sun); stop-opacity: 0.14" />
                  <stop offset="1" style="stop-color: var(--sun); stop-opacity: 0" />
                </radialGradient>
                <circle class="glow" cx={sun.x} cy={sun.y} r={sun.system} fill={`url(#${sunId})`} />
                <circle class="boundary" cx={sun.x} cy={sun.y} r={sun.system} stroke="var(--sun)" />
                <circle class="core" cx={sun.x} cy={sun.y} r={sun.r} stroke="var(--sun)" />
                <text class="realm-label" x={sun.x} y={sun.y + 4} text-anchor="middle">{realmLabel(sun.realm)}</text>
              </g>
            {/each}
          </g>
        {/if}
        {#each laidEdges as e (e.id)}
          {@const rel = payload.relationships.find((r) => r.id === e.id)}
          <path
            class="edge"
            class:dim={edgeDimmed(e)}
            class:candidate={e.candidate}
            class:cross={e.s.realm !== e.t.realm}
            d={edgePath(e)}
            stroke={edgeStroke(e)}
            stroke-opacity={edgeOpacity(rel?.confidence ?? 0.5)}
            stroke-dasharray={dashFor(e.basis, e.candidate, rel?.type_status)}
            marker-end={e.candidate ? undefined : 'url(#graph-arrow)'}
          ><title>{e.s.name} — {e.type} → {e.t.name}{e.candidate ? ' (candidate)' : ''}</title></path>
        {/each}
        {#each laidOut as n, i (n.id)}
          {@const r = bodyRadius(n.records)}
          {@const show = showLabel(n.degree, transform.k, n.id === selected || n.id === hovered)}
          <g
            class="node"
            class:dim={dimmed(n.id)}
            class:selected={n.id === selected}
            class:isolated={n.degree === 0}
            class:candidate={isState(n.id, 'candidate')}
            class:stale={n.stale > 0}
            class:proposed={n.proposed > 0}
            class:legacy={n.realm === 'legacy'}
            class:relit={relit(n.id)}
            class:pinned={n.pinned}
            transform={nodeTransform(n)}
            role="button"
            tabindex={i === 0 ? 0 : -1}
            aria-label={`${n.name} — ${n.type}${n.realm && n.realm !== 'user' ? ` in ${n.realm}` : ''} — ${n.degree} relationship${n.degree === 1 ? '' : 's'}, ${n.records} record${n.records === 1 ? '' : 's'}${stateText(n.id)}`}
            data-node
            data-id={n.id}
            onpointerdown={(ev) => dragStart(ev, source(n))}
            onpointermove={(ev) => dragMove(ev, source(n))}
            onpointerup={(ev) => dragEnd(ev, source(n))}
            onpointercancel={(ev) => dragEnd(ev, source(n))}
            onpointerenter={() => (hovered = n.id)}
            onpointerleave={() => (hovered = null)}
            onclick={(ev) => { ev.stopPropagation(); onselect(n.id); }}
            onkeydown={(ev) => { if (ev.key === 'Enter' || ev.key === ' ') { ev.preventDefault(); onselect(n.id); } }}
          >
            <title>{n.name} · {n.type} · {n.degree} relationship{n.degree === 1 ? '' : 's'} · {n.records} record{n.records === 1 ? '' : 's'}{stateText(n.id)}</title>
            {#if n.id === selected || n.id === hovered}
              <circle class="halo" r={r + 8} />
            {/if}
            <circle class="ring" r={r + 3} stroke={realmHue(n.realm)} />
            {#if n.stale > 0}
              <!-- The stale share: the ring filled to the fraction of the body's records the dream flagged. -->
              <circle class="stale-arc" r={r + 3} stroke-dasharray={staleShareArc(n.stale, n.records, r + 3)} transform="rotate(-90)" />
            {/if}
            <circle class="dot" r={r} fill={`var(${typeRole(n.type)})`} stroke={isState(n.id, 'candidate') ? `var(${typeRole(n.type)})` : 'var(--ds-color-surface)'} />
            {#if n.proposed > 0}
              <!-- An open proposal names it: a small ring above the body. -->
              <circle class="proposal" cy={-r - 7} r="3" />
            {/if}
            {#if show}
              <text class="label" y={r + 14} text-anchor="middle">{shortLabel(n.name)}</text>
            {/if}
            {#if n.pinned}
              <circle class="pin" cy={-r - 6} r="2.5" />
            {/if}
          </g>
        {/each}
      </g>
    {/if}
  </svg>
</div>

<style>
  .map { position: relative; width: 100%; height: 100%; min-height: 320px; touch-action: none; }
  svg { display: block; width: 100%; height: 100%; cursor: grab; }
  svg:active { cursor: grabbing; }
  .grid { transition: opacity 160ms var(--ds-motion-interactive, ease); }
  .capture { fill: transparent; }
  .edge { fill: none; stroke-width: 1.4; transition: stroke-opacity 160ms var(--ds-motion-interactive, ease); }
  .edge.candidate { stroke-width: 1; }
  .edge.dim { stroke-opacity: 0.08 !important; }
  .node { cursor: pointer; outline: none; transition: opacity 160ms var(--ds-motion-interactive, ease); }
  .node.dim { opacity: 0.18; }
  .node:focus-visible .dot { stroke: var(--ds-color-focus); stroke-width: 3; }
  .node.selected .dot, .node:hover .dot { stroke: var(--ds-color-focus); stroke-width: 2; }
  .node .halo { fill: var(--ds-color-accent-soft); opacity: 0.55; }
  .node .ring { fill: none; stroke-width: 2.5; opacity: 0.9; }
  .node .dot { stroke: var(--ds-color-surface); stroke-width: 1.5; transition: stroke 160ms var(--ds-motion-interactive, ease); }
  .node.isolated .dot { opacity: 0.6; }
  /* The galaxy grammar's marks: a candidate is hollow (every link it has is inferred); stale is dim; a proposal is a ring above the body. */
  .node.candidate .dot { fill-opacity: 0.14; stroke-width: 2; }
  .node.stale { opacity: 0.5; }
  /* The legacy realm awaits a decision: its bodies recede until one is hovered, selected, or lit by a neighbour. */
  .node.legacy:not(.selected):not(:hover):not(.relit) { opacity: 0.45; }
  /* An edge between two systems is a long way home: quieter than one inside a system. */
  .edge.cross { opacity: 0.45; }
  .node .stale-arc { fill: none; stroke: var(--ds-color-muted); stroke-width: 2.5; }
  .node .proposal { fill: var(--ds-color-work-background); stroke: var(--ds-color-text); stroke-width: 1.5; }
  .guides { pointer-events: none; }
  .guides .ring-guide { fill: none; stroke: var(--ds-color-border-subtle); stroke-width: 1; }
  .guides .ring-guide.dashed { stroke-dasharray: 3 5; }
  .guides .ring-label { font-family: var(--ds-font-sans); font-size: 10px; fill: var(--ds-color-muted); }
  .guides .system .boundary { fill: none; stroke-width: 1; stroke-dasharray: 2 7; opacity: 0.7; }
  .guides .system .core { fill: var(--ds-color-work-background); stroke-width: 2; }
  .guides .system .realm-label { font-family: var(--ds-font-sans); font-size: 12px; font-weight: 600; fill: var(--ds-color-text); paint-order: stroke; stroke: var(--ds-color-work-background); stroke-width: 3px; stroke-linejoin: round; }
  .guides .system.legacy { opacity: 0.45; }
  .node .pin { fill: var(--ds-color-text); opacity: 0.7; }
  .node .label {
    font-family: var(--ds-font-sans); font-size: 11px; fill: var(--ds-color-text);
    paint-order: stroke; stroke: var(--ds-color-work-background); stroke-width: 3px; stroke-linejoin: round;
    pointer-events: none; user-select: none;
  }
  @media (prefers-reduced-motion: reduce) {
    .edge, .node, .grid, .node .dot { transition: none; }
  }
</style>
