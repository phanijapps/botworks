<script lang="ts">
  // The knowledge map window (knowledge-graph D): a standalone view the
  // desktop opens beside Pin / Contract window — a force-directed map of
  // the whole graph with graphify-grade detail on hover and click. It is a
  // feature composing feature-local pieces: the renderer (ForceMap), the
  // pure rules (graph-layout / graph-style / graph-inspector) and the
  // generated client. Mutations (retype, forget) are NOT here: the window is
  // a view. The operator's corrections are API-only today — PATCH
  // /api/knowledge/entities/{id} and the forget routes — with no affordance
  // in this window or in Settings yet (B1 v2's merge endpoint is pending).
  import { Waypoints as GraphIcon, X, Search, Download, Pause, Play, Maximize2, RefreshCw } from '@lucide/svelte';
  import { closeNativeGraph } from '../../../shared/platform/desktop';
  import ForceMap from './ForceMap.svelte';
  import { getKnowledgeEntity, getKnowledgeEntityDuplicates, getKnowledgeGraph, getKnowledgeRelationship, getKnowledgeType, mergeKnowledgeEntity, type Dossier, type EntityDuplicate, type Entity, type GraphNode, type KnowledgeGraph, type KnowledgeTypeDetail, type Relationship, type RelationshipDetail } from '../../../shared/api/client';
  import { applyFilters, corroboration, DEFAULT_FILTERS, download, edgeModel, inspectorModel, legendRows, searchIndex, type Filters } from './graph-inspector';
  import { dashFor, edgeOpacity, normalise, realmHues, statsLine, typeRole, STATE_LABEL, STATE_ORDER, TYPE_ORDER } from './graph-style';

  // `token` is the window's capability id (the hash entry's value): closing
  // goes through the platform layer, which names the window by it.
  let { token, onclose }: { token: string; onclose?: () => void } = $props();
  function close() { if (onclose) onclose(); else closeNativeGraph(token); }

  let graph = $state<KnowledgeGraph | null>(null);
  let error = $state('');
  let loading = $state(true);
  let selected = $state<string | null>(null);
  let selectedEdge = $state<string | null>(null);
  let dossier = $state<Dossier | null>(null);
  // The operator's merge (B1 v3): the rows that answer to this entity's spellings, the
  // one awaiting confirmation, and what the last merge did — or why it was refused.
  let duplicates = $state<EntityDuplicate[]>([]);
  let confirming = $state<string | null>(null);
  let merging = $state(false);
  // Keyed to the entity it is about: the selection effect re-runs when the graph reloads
  // (it reads the node's type), and must not wipe the outcome of the merge that reloaded it.
  let mergeNote = $state<{ id: string; text: string } | null>(null);
  let typeDetail = $state<KnowledgeTypeDetail | null>(null);
  let edgeDetail = $state<RelationshipDetail | null>(null);
  let filters = $state<Filters>({ ...DEFAULT_FILTERS });
  let query = $state('');
  let paused = $state(false);
  // The layout: orbits (the galaxy grammar — each realm a sun, each type a ring) or the force field (clusters).
  let mode = $state<'orbits' | 'field'>('orbits');
  let map: ForceMap | null = $state(null);

  const filtered = $derived(graph ? applyFilters(graph, filters) : { nodes: [] as GraphNode[], edges: [] as Relationship[] });
  const shown = $derived(filtered.nodes.length);
  const stats = $derived(graph?.stats ?? null);
  const names = $derived(new Map((graph?.items ?? []).map((n) => [n.id, n.name])));
  const node = $derived(selected ? graph?.items.find((n) => n.id === selected) ?? null : null);
  const inspector = $derived(node ? inspectorModel(node, dossier, typeDetail, graph?.relationships ?? []) : null);
  const edge = $derived(selectedEdge ? graph?.relationships.find((e) => e.id === selectedEdge) ?? null : null);
  const edgeView = $derived(edge ? edgeModel(edge, edgeDetail, names) : null);
  const index = $derived(graph ? searchIndex(graph) : null);
  const hits = $derived(index && query.trim() ? index.search(query) : []);
  const legend = $derived(stats ? legendRows(stats) : []);
  const realms = $derived(graph ? [...new Set(graph.items.map((n) => n.realm ?? '(none)'))].sort() : []);
  // Each realm's colour, the same in the legend, on the bodies' rings, on the suns and in the inspector.
  const hueOf = $derived(realmHues(realms));
  const typeOptions = $derived(TYPE_ORDER.filter((t) => stats?.by_type[t]));

  async function load() {
    loading = true;
    error = '';
    try {
      graph = normalise(await getKnowledgeGraph({ limit: 2000, include_candidates: filters.showCandidates }));
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loading = false;
    }
  }
  $effect(() => { void load(); });

  // The inspector's reads follow the selection; a stale answer is dropped.
  let readSeq = 0;
  $effect(() => {
    const id = selected;
    readSeq++;
    const seq = readSeq;
    dossier = null;
    typeDetail = null;
    duplicates = [];
    confirming = null;
    if (!id) return;
    void (async () => {
      const [d, t, dup] = await Promise.allSettled([getKnowledgeEntity(id, { depth: 1, limit: 10 }), getKnowledgeType('entity:' + (node?.type ?? 'other')), getKnowledgeEntityDuplicates(id)]);
      if (seq !== readSeq) return; // a newer selection owns the inspector
      if (d.status === 'fulfilled') dossier = d.value.ok ? d.value.value : null;
      if (t.status === 'fulfilled') typeDetail = t.value;
      if (dup.status === 'fulfilled' && dup.value.ok) duplicates = dup.value.value;
    })();
  });
  $effect(() => {
    const id = selectedEdge;
    edgeDetail = null;
    if (!id) return;
    void (async () => {
      const r = await getKnowledgeRelationship(id, 20);
      if (r.ok) edgeDetail = r.value;
    })();
  });

  // Fold a duplicate INTO this entity: its records, edges and evidence move here, its
  // free aliases join, and it is deleted — one transaction on the daemon. Then the
  // graph and the inspector re-read; the merged node is gone from both.
  async function mergeDuplicate(dup: EntityDuplicate) {
    const into = selected;
    if (!into) return;
    merging = true;
    const r = await mergeKnowledgeEntity(dup.entity.id, into);
    merging = false;
    confirming = null;
    if (!r.ok) {
      mergeNote = { id: into, text: `Not merged: ${r.error}` };
      return;
    }
    const v = r.value;
    const parts = [`${v.records} record${v.records === 1 ? '' : 's'}`, `${v.edges} edge${v.edges === 1 ? '' : 's'}`];
    if (v.dropped_edges) parts.push(`${v.dropped_edges} dropped (it joined the two)`);
    mergeNote = { id: into, text: `Merged ${dup.entity.name} into this: ${parts.join(', ')} moved${v.aliases ? `, ${v.aliases} alias${v.aliases === 1 ? '' : 'es'} gained` : ''}.` };
    await load();
  }

  function selectFromSearch(id: string) {
    selected = id;
    query = '';
  }
  function toggle<T>(set: Set<T>, v: T) {
    const next = new Set<T>(set);
    if (next.has(v)) next.delete(v); else next.add(v);
    return next;
  }
  function exportSVG() {
    const doc = map?.exportSvg();
    if (doc) download('botworks-knowledge-graph.svg', 'image/svg+xml', doc);
  }
  function exportJSON() {
    download('botworks-knowledge-graph.json', 'application/json', JSON.stringify({ items: filtered.nodes, relationships: filtered.edges, stats }, null, 2));
  }
  function typeHit(ev: KeyboardEvent) {
    if (ev.key === 'Enter' && hits.length > 0) selectFromSearch(hits[0].id);
    if (ev.key === 'Escape') query = '';
  }
</script>

<svelte:window onkeydown={(e) => { if (e.key === '/' && document.activeElement?.tagName !== 'INPUT') { e.preventDefault(); (document.querySelector('.search input') as HTMLInputElement | null)?.focus(); } }} />

<div class="window">
  <header class="titlebar">
    <span class="drag" role="presentation"><span></span></span>
    <GraphIcon size={16} />
    <strong>Knowledge graph</strong>
    {#if stats}<span class="stats muted">{statsLine(stats, shown)}</span>{/if}
    <div class="tools">
      <label class="search">
        <Search size={14} aria-hidden="true" />
        <input type="search" placeholder="Find an entity or alias — / focuses, Enter opens" bind:value={query} onkeydown={typeHit} maxlength={256} aria-label="Find an entity" />
        {#if hits.length > 0}
          <ul class="hits" role="listbox" aria-label="Matching entities">
            {#each hits as h (h.id + (h.alias ?? ''))}
              <li role="option" aria-selected="false">
                <button type="button" onclick={() => selectFromSearch(h.id)}>{h.name}{#if h.alias}<span class="muted"> · {h.alias}</span>{/if}</button>
              </li>
            {/each}
          </ul>
        {/if}
      </label>
      <div class="modes" role="group" aria-label="Layout">
        <button type="button" class="mode" aria-pressed={mode === 'orbits'} title="Orbits — each realm a sun, each type a ring, each entity a body" onclick={() => (mode = 'orbits')}>Orbits</button>
        <button type="button" class="mode" aria-pressed={mode === 'field'} title="Field — a force layout, for seeing clusters" onclick={() => (mode = 'field')}>Field</button>
      </div>
      <button type="button" class="icon" title={paused ? 'Resume the layout' : 'Pause the layout'} aria-label={paused ? 'Resume the layout' : 'Pause the layout'} aria-pressed={paused} disabled={mode === 'orbits'} onclick={() => { paused = !paused; if (paused) map?.pause(true); else map?.pause(false); }}>{#if paused}<Play size={15} />{:else}<Pause size={15} />{/if}</button>
      <button type="button" class="icon" title="Re-layout (unpin everything)" aria-label="Re-layout" onclick={() => map?.relayout()}><RefreshCw size={15} /></button>
      <button type="button" class="icon" title="Fit" aria-label="Fit the graph to the window" onclick={() => map?.fit()}><Maximize2 size={15} /></button>
      <button type="button" class="icon" title="Export SVG" aria-label="Export the map as SVG" onclick={exportSVG}><Download size={15} /></button>
      <button type="button" class="icon" title="Export JSON" aria-label="Export the graph as JSON" onclick={exportJSON}><Download size={15} style="transform:rotate(90deg)" /></button>
      <button type="button" class="icon close" title="Close" aria-label="Close the knowledge graph" onclick={close}><X size={16} /></button>
    </div>
  </header>

  {#if error}
    <p class="message" role="alert">Could not read the graph: {error}</p>
    <div class="message-actions"><button type="button" class="secondary" onclick={() => void load()}>Retry</button></div>
  {:else if loading && !graph}
    <p class="message" role="status">Reading the graph…</p>
  {:else if graph && filtered.nodes.length === 0}
    <p class="message" role="status">Nothing matches these filters.</p>
  {:else if graph}
    <div class="stage">
      <ForceMap graph={{ items: filtered.nodes, relationships: filtered.edges, stats: graph.stats }} bind:this={map} {selected} {mode} realmHue={hueOf} onselect={(id) => { selected = id; selectedEdge = null; }} />
      <aside class="legend" aria-label="Legend and filters">
        <p class="grammar muted">A realm is a sun · a type is a ring round it · an entity is a body on its ring, its area its records.</p>
        <h2>State</h2>
        <ul class="legend-list states">
          {#each STATE_ORDER as st (st)}
            <li>
              <button type="button" class="chip" aria-pressed={filters.states.has(st)} onclick={() => (filters.states = toggle(filters.states, st))}>
                <i class="mark {st}"></i>{STATE_LABEL[st]}
              </button>
            </li>
          {/each}
        </ul>
        <h2>Types</h2>
        <ul class="legend-list">
          {#each legend as row (row.type)}
            <li>
              <button type="button" class="chip" aria-pressed={filters.types.has(row.type)} onclick={() => (filters.types = toggle(filters.types, row.type))}>
                <i class="swatch" style={`background:var(${typeRole(row.type)})`}></i>{row.type}<span class="muted">{row.count}</span>
              </button>
            </li>
          {/each}
        </ul>
        <h2>Realms</h2>
        <ul class="legend-list">
          {#each realms as r (r)}
            <li>
              <button type="button" class="chip" aria-pressed={filters.realms.has(r)} onclick={() => (filters.realms = toggle(filters.realms, r))}>
                <i class="ring" style={`border-color:${hueOf(r)}`}></i>{r}
              </button>
            </li>
          {/each}
        </ul>
        <h2>Evidence</h2>
        <ul class="legend-list basis">
          {#each [['stated', ''], ['implied', '6 3'], ['inferred', '2 3'], ['unrecorded', '1 3']] as [b, dash] (b)}
            <li>
              <button type="button" class="chip" aria-pressed={filters.basis.has(b)} onclick={() => (filters.basis = toggle(filters.basis, b))}>
                <svg class="key" viewBox="0 0 32 8" aria-hidden="true"><line x1="1" y1="4" x2="31" y2="4" stroke="currentColor" stroke-dasharray={dash} /></svg>{b}
              </button>
            </li>
          {/each}
        </ul>
        <label class="check"><input type="checkbox" bind:checked={filters.hideIsolated} /> Hide isolated</label>
        <label class="check"><input type="checkbox" bind:checked={filters.showRetired} /> Show retired verbs</label>
        <label class="check"><input type="checkbox" bind:checked={filters.showCandidates} /> Show candidates</label>
      </aside>

      {#if inspector}
        <aside class="inspector" aria-live="polite" aria-label="{inspector.node.name}">
          <header>
            <span class="ring-big" style={`border-color:${hueOf(inspector.realm)}`}></span>
            <div>
              <h2>{inspector.node.name}</h2>
              <p class="muted">{inspector.node.type}{#if inspector.typeParent} · a kind of {inspector.typeParent}{/if} · {inspector.realm}{#if inspector.node.private} · private{/if}</p>
            </div>
            <button type="button" class="icon" aria-label="Close the inspector" onclick={() => (selected = null)}><X size={14} /></button>
          </header>
          {#if inspector.typeDefinition}<p class="definition">{inspector.typeDefinition}</p>{/if}
          <dl class="kv">
            <dt>Relationships</dt><dd>{inspector.out} out · {inspector.in} in</dd>
            <dt>Mentions</dt><dd>{inspector.node.mention_count}</dd>
            <dt>Records</dt><dd>{inspector.node.records}{#if inspector.node.stale_records} <span class="muted">({inspector.node.stale_records} flagged stale)</span>{/if}</dd>
            {#if inspector.node.proposed_records}<dt>Open proposals</dt><dd>{inspector.node.proposed_records} — <a href="#proposals">Settings › Advanced</a></dd>{/if}
            <dt>On the map</dt><dd>{inspector.realm} › {inspector.node.type} ring{#if inspector.states.length} · {inspector.states.map((st) => STATE_LABEL[st]).join(', ')}{/if}</dd>
            {#if inspector.aliases.length}<dt>Aliases</dt><dd>{inspector.aliases.join(', ')}</dd>{/if}
            <dt>Visible in</dt><dd>{inspector.visibleIn.join(', ') || inspector.realm}</dd>
          </dl>
          {#if mergeNote && mergeNote.id === selected}<p class="merge-note" role="status">{mergeNote.text}</p>{/if}
          {#if duplicates.length}
            <section class="duplicates" aria-label="Possible duplicates">
              <h3>Possible duplicates</h3>
              <p class="muted">Rows that answer to this one's name or aliases. Merging folds one <em>into</em> this entity: its records, edges and evidence move here, and it is deleted.</p>
              <ul>
                {#each duplicates as d (d.entity.id)}
                  <li>
                    <span class="name">{d.entity.name}</span> <span class="muted">· shares {d.shared.join(', ')}</span>
                    {#if confirming === d.entity.id}
                      <span class="confirm">
                        <button type="button" class="merge danger" disabled={merging} onclick={() => mergeDuplicate(d)}>Confirm: fold {d.entity.name} into {inspector.node.name}</button>
                        <button type="button" class="merge" disabled={merging} onclick={() => (confirming = null)}>Keep both</button>
                      </span>
                    {:else}
                      <button type="button" class="merge" onclick={() => (confirming = d.entity.id)}>Merge into this…</button>
                    {/if}
                  </li>
                {/each}
              </ul>
            </section>
          {/if}
          {#if inspector.neighbours.length}
            <h3>Connected to</h3>
            <ul class="neighbours">
              {#each inspector.neighbours as n (n.entity.id)}
                <li>
                  <button type="button" class="neighbour" onclick={() => (selected = n.entity.id)}>
                    <span class="dir" aria-label={n.direction}>{n.direction === 'out' ? '→' : n.direction === 'in' ? '←' : '↔'}</span>
                    <span class="name">{n.entity.name}</span>
                  </button>
                  <button type="button" class="rel" onclick={() => (selectedEdge = n.relationshipId)} title="Open the relationship">
                    <span class="verb">{n.verb}</span>
                    <svg class="key" viewBox="0 0 32 8" aria-hidden="true"><line x1="1" y1="4" x2="31" y2="4" stroke="currentColor" stroke-dasharray={dashFor(n.basis, false, 'accepted')} /></svg>
                    <span class="muted">{corroboration(n.support, [[n.basis, 1]])}</span>
                  </button>
                </li>
              {/each}
            </ul>
          {/if}
          {#if inspector.records.length}
            <h3>Records</h3>
            <ul class="records">
              {#each inspector.records as r (r.id)}
                <li><span class="kind">{r.kind}</span> {r.content}</li>
              {/each}
            </ul>
          {/if}
        </aside>
      {/if}

      {#if edgeView}
        <aside class="inspector edge" aria-live="polite" aria-label="Relationship {edgeView.verb}">
          <header>
            <div>
              <h2>{edgeView.from} <span class="verb">{edgeView.verb}</span> {edgeView.to}</h2>
              <p class="muted">{edgeView.status}{#if edgeView.definition} · {edgeView.definition}{/if}</p>
            </div>
            <button type="button" class="icon" aria-label="Close the relationship" onclick={() => (selectedEdge = null)}><X size={14} /></button>
          </header>
          <dl class="kv">
            <dt>Support</dt><dd>{corroboration(edgeView.support, edgeView.basis)}</dd>
            <dt>Confidence</dt><dd>{edgeView.confidence.toFixed(2)} <span class="muted">— corroboration, never a probability</span></dd>
            {#if edgeView.first}<dt>First supported</dt><dd>{edgeView.first}</dd>{/if}
            {#if edgeView.last}<dt>Last supported</dt><dd>{edgeView.last}</dd>{/if}
          </dl>
          {#if edgeView.contributions.length}
            <h3>Contributions</h3>
            <ul class="contribs">
              {#each edgeView.contributions as c, i (i)}
                <li><span class="kind">{c.basis}</span> session <code>{c.session || '(agent)'}</code>{#if c.records.length}<span class="muted"> · on {c.records.length} record{c.records.length === 1 ? '' : 's'}</span>{/if}</li>
              {/each}
            </ul>
          {:else}
            <p class="muted">No recorded evidence — a legacy edge from before the ledger.</p>
          {/if}
        </aside>
      {/if}
    </div>
  {/if}
</div>

<style>
  .window { height: 100dvh; display: flex; flex-direction: column; background: var(--ds-color-work-background); color: var(--ds-color-text); font-family: var(--ds-font-sans); }
  .titlebar { display: flex; align-items: center; gap: var(--ds-space-2); padding: 6px 10px; height: 44px; flex: none; background: var(--ds-color-rail-background); color: var(--ds-color-navigation-text); --wails-draggable: drag; }
  .titlebar .drag { flex: 1; display: grid; place-items: center; cursor: move; }
  .titlebar .drag span { width: 45px; height: 4px; border-radius: 5px; background: var(--ds-color-navigation-border); }
  .titlebar .stats { font-size: var(--ds-font-nav); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; max-width: 40vw; }
  .tools { display: flex; align-items: center; gap: 2px; }
  .tools .icon, .inspector .icon { width: 29px; height: 29px; display: grid; place-items: center; border-radius: 7px; background: none; border: 0; color: inherit; cursor: pointer; }
  .tools .icon:hover, .inspector .icon:hover { background: var(--ds-color-navigation-hover); }
  .tools .icon[aria-pressed='true'] { color: var(--ds-color-rail-selected); }
  .tools .close:hover { background: var(--ds-color-danger-text); color: var(--ds-color-on-danger); }
  .search { position: relative; display: flex; align-items: center; gap: 6px; padding: 0 var(--ds-space-2); }
  .search input { background: var(--ds-color-field); color: var(--ds-color-text); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: 4px 8px; font-size: var(--ds-font-nav); width: 230px; }
  .hits { position: absolute; top: calc(100% + 6px); left: 0; right: 0; margin: 0; padding: 4px; list-style: none; background: var(--ds-color-surface-raised); color: var(--ds-color-text); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); box-shadow: var(--ds-shadow-popover); z-index: 30; max-height: 50vh; overflow-y: auto; }
  .hits button { width: 100%; text-align: left; padding: 6px 8px; border-radius: calc(var(--ds-radius-control) - 2px); background: none; border: 0; color: inherit; cursor: pointer; font-size: var(--ds-font-nav); }
  .hits button:hover { background: var(--ds-color-hover); }
  .message { margin: auto; font-size: var(--ds-font-dialog); color: var(--ds-color-muted); }
  .message-actions { margin: 0 auto var(--ds-space-6); }
  .stage { position: relative; flex: 1; min-height: 0; display: grid; grid-template-columns: 1fr auto; }
  .stage :global(.map) { grid-column: 1; grid-row: 1; }
  .muted { color: var(--ds-color-muted); }
  /* The map and the panels share the stage's cell: the panels must stack
     ABOVE the map's full-size capture layer, or their buttons take no clicks. */
  .legend, .inspector { position: relative; z-index: 2; }
  .legend { grid-column: 2; grid-row: 1; align-self: start; justify-self: end; margin: var(--ds-space-3); padding: var(--ds-space-3); width: 200px; max-height: calc(100% - 2 * var(--ds-space-3)); overflow-y: auto; background: var(--ds-color-surface-raised); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); box-shadow: var(--ds-shadow-popover); font-size: var(--ds-font-nav); }
  .legend h2 { font-size: var(--ds-font-caption); text-transform: uppercase; letter-spacing: 0.06em; color: var(--ds-color-muted); margin: var(--ds-space-2) 0 var(--ds-space-1); }
  .legend h2:first-child { margin-top: 0; }
  .legend-list { list-style: none; margin: 0; padding: 0; display: flex; flex-wrap: wrap; gap: 4px; }
  .chip { display: inline-flex; align-items: center; gap: 6px; padding: 3px 8px; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: none; color: var(--ds-color-text); cursor: pointer; font-size: var(--ds-font-nav); }
  .chip[aria-pressed='false'] { opacity: 0.6; }
  .chip[aria-pressed='true'] { border-color: var(--ds-color-accent); background: var(--ds-color-accent-soft); }
  .grammar { margin: 0 0 var(--ds-space-1); font-size: var(--ds-font-caption); line-height: 1.35; }
  .legend .check { display: flex; align-items: center; gap: var(--ds-space-2); margin: var(--ds-space-1) 0; font-size: var(--ds-font-nav); }
  .legend .check input { width: 14px; height: 14px; margin: 0; flex: none; accent-color: var(--ds-color-accent); }
  .modes { display: inline-flex; border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-pill); overflow: hidden; }
  .mode { border: 0; background: none; color: var(--ds-color-text); padding: 3px 10px; font: inherit; font-size: var(--ds-font-nav); cursor: pointer; }
  .mode[aria-pressed='true'] { background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); }
  .icon:disabled { opacity: 0.4; cursor: default; }
  /* The state marks, drawn as the map draws them. */
  .mark { display: inline-block; width: 12px; height: 12px; border-radius: 50%; box-sizing: border-box; }
  .mark.proposed { border: 1.5px solid var(--ds-color-text); }
  .mark.stale { background: var(--ds-color-text); opacity: 0.5; }
  .mark.candidate { border: 2px solid var(--ds-color-text); }
  .mark.isolated { background: var(--ds-color-text); opacity: 0.6; }
  .mark.untyped { border: 1.5px dashed var(--ds-color-border-strong); }
  .chip .swatch { width: 10px; height: 10px; border-radius: 50%; display: inline-block; }
  .chip .ring { width: 10px; height: 10px; border-radius: 50%; border: 2.5px solid; display: inline-block; }
  .key { width: 32px; height: 8px; }
  .check { display: flex; align-items: center; gap: 6px; margin: var(--ds-space-1) 0; }
  .inspector { grid-column: 1; grid-row: 1; justify-self: end; align-self: start; margin: var(--ds-space-3) calc(200px + 3 * var(--ds-space-3)); width: 360px; max-height: calc(100% - 2 * var(--ds-space-3)); overflow-y: auto; background: var(--ds-color-surface-raised); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); box-shadow: var(--ds-shadow-popover); padding: var(--ds-space-3); font-size: var(--ds-font-nav); }
  .inspector header { display: flex; align-items: flex-start; gap: var(--ds-space-2); }
  .inspector header > div { flex: 1; min-width: 0; }
  .inspector h2 { margin: 0; font-size: var(--ds-font-dialog); line-height: 1.25; overflow-wrap: anywhere; }
  .inspector h3 { margin: var(--ds-space-3) 0 var(--ds-space-1); font-size: var(--ds-font-caption); text-transform: uppercase; letter-spacing: 0.06em; color: var(--ds-color-muted); }
  .inspector .ring-big { width: 14px; height: 14px; border-radius: 50%; border: 3px solid; flex: none; margin-top: 4px; }
  .inspector .definition { margin: var(--ds-space-2) 0; }
  .kv { display: grid; grid-template-columns: max-content 1fr; gap: 2px var(--ds-space-3); margin: var(--ds-space-2) 0; }
  .kv dt { color: var(--ds-color-muted); }
  .kv dd { margin: 0; overflow-wrap: anywhere; }
  .neighbours, .records, .contribs { list-style: none; margin: 0; padding: 0; display: grid; gap: 4px; }
  .neighbours li { display: grid; grid-template-columns: auto 1fr; gap: 6px; align-items: center; }
  .neighbour, .rel { background: none; border: 0; color: inherit; cursor: pointer; text-align: left; padding: 2px 4px; border-radius: 4px; font-size: inherit; }
  .neighbour:hover, .rel:hover { background: var(--ds-color-hover); }
  .neighbour .dir { color: var(--ds-color-muted); }
  .rel { display: flex; align-items: center; gap: 6px; min-width: 0; }
  .rel .verb, .edge .verb { color: var(--ds-color-accent-text); font-family: var(--ds-font-mono); font-size: 0.9em; }
  .rel .muted { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .kind { display: inline-block; padding: 0 6px; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); color: var(--ds-color-muted); font-size: 0.85em; }
  .records li, .contribs li { overflow-wrap: anywhere; }
  .merge-note { margin: var(--ds-space-2) 0; color: var(--ds-color-text); overflow-wrap: anywhere; }
  .duplicates ul { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
  .duplicates li { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 8px; }
  .duplicates .name { font-weight: 500; }
  .duplicates .confirm { display: inline-flex; flex-wrap: wrap; gap: 6px; }
  .merge { font: inherit; font-size: var(--ds-font-caption); padding: 2px 8px; border-radius: var(--ds-radius-pill); cursor: pointer; border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-text); }
  .merge:hover { background: var(--ds-color-hover); }
  .merge.danger { border-color: var(--ds-color-danger); color: var(--ds-color-danger-text); }
  .merge:disabled { opacity: 0.6; cursor: default; }
  code { font-family: var(--ds-font-mono); font-size: 0.9em; }
  @media (max-width: 760px) {
    .stage { grid-template-columns: 1fr; }
    .legend { display: none; }
    .inspector { margin: var(--ds-space-3); justify-self: stretch; width: auto; max-height: 45%; }
  }
</style>
