<script lang="ts">
  // The Graph pane (memory-browse): browse (prefix, coarse root — `other`
  // included — or a precise type expanded to its descendants) and a centred
  // view: the anchor, its depth-1 neighbourhood (drawing + list), the
  // records referencing it, a breadcrumb with back. The list is the
  // keyboard surface: ↑/↓ move, Enter opens, Backspace/Alt+← goes back (at
  // the root, back to the listing); a persistent status line names the
  // centre. Every async path carries a captured signal and a latest check;
  // refresh re-runs what is on screen. Read-only.
  import { createLatest, entityNames, neighbourRows, statusLine, typeLabel, type Entity, type NeighbourRel, type NeighbourRow, type Dossier } from './memory-rules';
  import { tick, untrack } from 'svelte';
  import LoadedPages from './LoadedPages.svelte';
  import { PAGE_SIZE, type WorkspaceReads } from './workspace-reads';
  import { getKnowledgeEntity, searchKnowledgeEntities, type MemoryRecord } from '../../shared/api/client';
  import Neighbourhood from './Neighbourhood.svelte';
  import RelationshipEvidence from './RelationshipEvidence.svelte';

  let { reads, active, navigation, revision, onloaded, onopenSession, sessionKnown, onregistry }: {
    reads: WorkspaceReads;
    active: boolean;
    navigation?: { ref: string };
    revision: number;
    onloaded: (stamp?: number) => void;
    onopenSession?: (sessionId: string) => void;
    sessionKnown: (id: string) => boolean;
    onregistry?: () => void; // the registry card, through the app
  } = $props();

  // the seven coarse roots (domain.EntityRoots' canonical order); an empty value browses any
  const ROOTS = ['', 'person', 'project', 'tool', 'organization', 'place', 'concept', 'document', 'event', 'claim', 'other']; // the ten entity roots (knowledge-graph B5)
  const BROWSE_LIMIT = 24;

  let query = $state('');
  let root = $state('');
  let precise = $state('');
  let listing = $state<Entity[] | null>(null);
  let listingLoading = $state(false);
  let listingError = $state('');
  let dossierError = $state(''); // the centred view's own error, cleared on its success
  let centreId = $state<string | null>(null);
  let dossier = $state<Dossier | null>(null);
  let centreState = $state<'idle' | 'loading' | 'loaded' | 'failed' | 'notfound'>('idle');
  let rows = $state<NeighbourRow[]>([]);
  let history = $state<{ id: string; name: string }[]>([]);
  let cursor = $state(-1);
  let listEls: HTMLButtonElement[] = [];
  let selected: string | null = $state(null); // the selected relationship id (the inspector)
  let invokingRowId: string | undefined;
  let headerEl = $state<HTMLElement>();
  let searchEl = $state<HTMLInputElement>();
  let listController: AbortController | undefined;
  let centreController: AbortController | undefined;
  let lookupController: AbortController | undefined;
  const listLatest = createLatest();
  const centreLatest = createLatest();
  const lookupLatest = createLatest();
  let page = $state(0);
  let recordPage = $state(0);
  let paneWidth = $state(0);
  let showMap = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  let listingRevision = -1;
  let dossierRevision = -1;
  let listStamp: number | undefined;
  let pendingListKey: string | undefined;
  let displayedListKey: string | undefined;
  let handledNavigation: { ref: string } | undefined;
  let pendingRef = $state<string>();

  function scheduleBrowse() {
    clearTimeout(timer);
    const key = JSON.stringify(entityParams());
    if (pendingListKey !== key) {
      listController?.abort();
      listLatest.next();
      pendingListKey = undefined;
    }
    invalidateLookup();
    if (displayedListKey !== key) { listing = null; listStamp = undefined; onloaded(); }
    listingError = '';
    page = 0;
    listingRevision = -1;
    timer = setTimeout(() => void browse(), 200);
  }

  function entityParams() {
    return { q: query.trim() || undefined, type: root || undefined, ontology_type: precise.trim() || undefined, limit: BROWSE_LIMIT };
  }

  async function browse() {
    clearTimeout(timer);
    if (!active || centreId) return;
    const params = entityParams();
    const key = JSON.stringify(params);
    if (pendingListKey === key) return;
    invalidateLookup();
    listController?.abort();
    pendingListKey = key;
    listController = new AbortController();
    const token = listLatest.next();
    listingLoading = true;
    listingError = '';
    const startedRevision = revision;
    const res = await reads.get('entities', params, listController.signal, (signal) => searchKnowledgeEntities(params, signal));
    if (!listLatest.isCurrent(token)) return;
    pendingListKey = undefined;
    listingLoading = false;
    if (!res.ok && res.aborted) return;
    listingRevision = startedRevision;
    if (res.ok) {
      listing = res.value.items;
      displayedListKey = key;
      page = Math.min(page, Math.max(0, Math.ceil(listing.length / PAGE_SIZE) - 1));
      listStamp = res.loadedAt;
      if (!centreId) onloaded(listStamp);
    } else {
      listingError = res.error; // the last listing stays
    }
  }

  // Any newer navigation owns the pane: a pending chip lookup is aborted and
  // invalidated (its late answer must never move the view — G2c P1-3).
  function invalidateLookup() {
    lookupController?.abort();
    lookupLatest.next();
    pendingRef = undefined;
    selected = null; // leaving the edge dismounts its read owner
    invokingRowId = undefined;
  }

  async function centre(id: string, push = true, reloading = false) {
    if (!reloading) invalidateLookup();
    clearTimeout(timer);
    listController?.abort();
    listLatest.next();
    pendingListKey = undefined;
    centreController?.abort();
    centreController = new AbortController();
    const token = centreLatest.next();
    if (push) { // the visited stack INCLUDING the current (its name fills in once loaded)
      history = [...history.slice(0, cursor + 1), { id, name: id }];
      cursor = history.length - 1;
    }
    centreId = id;
    // ONLY a same-entity refresh keeps the current dossier on screen while the
    // new one loads; Back or a breadcrumb to ANOTHER entity clears it, so a
    // failed navigation never shows the wrong entity (G2c P1-2).
    const refresh = !push && dossier?.entity?.id === id;
    dossierError = '';
    if (!refresh) {
      centreState = 'loading';
      dossier = null;
      rows = [];
      recordPage = 0;
      onloaded();
    }
    const params = { depth: 1, limit: 24 };
    const startedRevision = revision;
    dossierRevision = -1;
    const res = await reads.get('dossier', [id, params], centreController.signal, (signal) => getKnowledgeEntity(id, params, signal));
    if (!centreLatest.isCurrent(token) || (!res.ok && res.aborted)) return;
    dossierRevision = startedRevision;
    if (res.ok && res.value.entity?.id === id) {
      dossier = res.value;
      rows = neighbourRows(res.value, res.value.entity.id, entityNames(res.value));
      recordPage = Math.min(recordPage, Math.max(0, Math.ceil(res.value.records.items.length / PAGE_SIZE) - 1));
      if (selected && !rows.some((row) => row.rels.some((rel) => rel.id === selected))) discardEvidence();
      if (history[cursor]?.id === id) history[cursor] = { id, name: res.value.entity.name };
      centreState = 'loaded';
      onloaded(res.loadedAt);
      if (!reloading) void tick().then(() => { if (active && centreLatest.isCurrent(token)) headerEl?.focus(); });
    } else if (!res.ok && refresh && !res.error.includes('does not exist')) {
      dossierError = res.error; // the same dossier stays; the error is shown beside it
    } else {
      centreState = res.ok || res.error.includes('does not exist') ? 'notfound' : 'failed';
      discardEvidence();
      dossier = null;
      rows = [];
      onloaded();
      dossierError = res.ok ? '' : res.error;
    }
  }

  /** Back: to the previous centre; at the root, to the listing. */
  function back() {
    invalidateLookup();
    if (cursor > 0) {
      cursor -= 1;
      void centre(history[cursor].id, false);
      return;
    }
    if (cursor === 0) {
      centreController?.abort();
      centreLatest.next();
      centreId = null;
      centreState = 'idle';
      dossier = null;
      history = [];
      cursor = -1;
      onloaded(listStamp);
      if (listingRevision !== revision) void browse();
      void tick().then(() => searchEl?.focus());
    }
  }

  /** Called by the view when a record's entity chip is activated: a name
   *  resolves through prefix search; an id centres directly. */
  async function centreOn(ref: string) {
    if (ref.startsWith('ent_')) { void centre(ref); return; }
    invalidateLookup();
    clearTimeout(timer);
    listController?.abort(); listLatest.next(); pendingListKey = undefined; listingLoading = false;
    centreController?.abort(); centreLatest.next();
    // This is a new navigation from Records, not a refresh of the old dossier.
    centreId = null; dossier = null; rows = []; history = []; cursor = -1;
    pendingRef = ref;
    onloaded();
    lookupController = new AbortController();
    const token = lookupLatest.next();
    const params = { q: ref.trim(), limit: BROWSE_LIMIT };
    const res = await reads.get('entities', params, lookupController.signal, (signal) => searchKnowledgeEntities(params, signal));
    if (!lookupLatest.isCurrent(token) || (!res.ok && res.aborted)) return;
    pendingRef = undefined;
    const normalized = (name: string) => name.trim().toLowerCase().replace(/\s+/g, ' ');
    const exact = res.ok && res.value.items.find((item) => [item.normalized_name, item.name, ...(item.aliases ?? [])].some((name) => normalized(name) === normalized(ref)));
    if (exact) { void centre(exact.id); return; }
    // The lookup result is already the fallback page. A miss needs no second GET.
    query = ref; root = ''; precise = ''; page = 0;
    listing = res.ok ? res.value.items : null;
    listingError = res.ok ? '' : res.error;
    displayedListKey = JSON.stringify(params);
    listingRevision = revision;
    listStamp = res.loadedAt;
    onloaded(listStamp);
  }

  function relationshipButtons(rowIndex: number) {
    return Array.from(listEls[rowIndex]?.parentElement?.querySelectorAll<HTMLButtonElement>('.chip.rel') ?? []);
  }

  function onListKey(event: KeyboardEvent, index: number) {
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      const next = (index + (event.key === 'ArrowDown' ? 1 : rows.length - 1)) % rows.length;
      listEls[next]?.focus();
    } else if (event.key === 'Enter') {
      event.preventDefault();
      void centre(rows[index].id);
    } else if (event.key === 'ArrowRight') { // → on a row: its relationship chips (the evidence)
      event.preventDefault();
      relationshipButtons(index)[0]?.focus();
    } else if (event.key === 'Backspace' || (event.altKey && event.key === 'ArrowLeft')) {
      event.preventDefault();
      back();
    }
  }

  /** A chip: Enter/Space opens the inspector for that relationship; ← returns
   *  to the row; ↑/↓ move between the row's chips (wrapping) — and a newer
   *  selection cancels the inspector's pending request (its latest guard). */
  function onChipKey(event: KeyboardEvent, rowIndex: number, chipIndex: number, rel: NeighbourRel) {
    const chips = relationshipButtons(rowIndex);
    switch (event.key) {
      case 'Enter':
      case ' ':
        event.preventDefault();
        activateEvidence(rows[rowIndex].id, rel.id);
        break;
      case 'ArrowLeft':
      case 'Escape':
        event.preventDefault();
        if (selected) closeInspector();
        else listEls[rowIndex]?.focus();
        break;
      case 'ArrowDown':
      case 'ArrowRight':
        event.preventDefault();
        chips[(chipIndex + 1) % chips.length]?.focus();
        break;
      case 'ArrowUp':
        event.preventDefault();
        chips[(chipIndex - 1 + chips.length) % chips.length]?.focus();
        break;
    }
  }

  function activateEvidence(rowId: string, id: string) {
    invokingRowId = rowId;
    selected = id;
  }

  function discardEvidence() {
    if (selected && document.activeElement?.closest('[aria-label="Relationship evidence"]')) closeInspector();
    else { selected = null; invokingRowId = undefined; }
  }

  function closeInspector() {
    const rowId = invokingRowId;
    selected = null;
    invokingRowId = undefined;
    void tick().then(() => {
      if (!active || selected !== null) return;
      const index = rows.findIndex((row) => row.id === rowId);
      (listEls[index] ?? headerEl)?.focus();
    });
  }

  // The header's shortcuts act only when the header ITSELF is the target —
  // a button inside it keeps its own Enter/Space.
  function onHeaderKey(event: KeyboardEvent) {
    if (event.target !== event.currentTarget) return;
    if (event.key === 'Backspace' || (event.altKey && event.key === 'ArrowLeft')) { event.preventDefault(); back(); }
    else if (event.key === 'ArrowDown' || event.key === 'Enter') { event.preventDefault(); listEls[0]?.focus(); }
  }

  $effect(() => {
    if (!active) return;
    const intent = navigation;
    const currentRevision = revision;
    untrack(() => {
      if (intent && intent !== handledNavigation) {
        handledNavigation = intent;
        void centreOn(intent.ref);
      } else if (pendingRef) void centreOn(pendingRef);
      else if (centreId && dossierRevision !== currentRevision) void centre(centreId, false, true);
      else if (!centreId && listingRevision !== currentRevision) void browse();
    });
    return () => {
      clearTimeout(timer);
      listController?.abort(); listLatest.next(); pendingListKey = undefined;
      centreController?.abort(); centreLatest.next();
      lookupController?.abort(); lookupLatest.next();
    };
  });

  const listingMessage = $derived.by(() => {
    const parts = [query.trim() ? `prefix “${query.trim()}”` : '', root ? `the root ${root}` : '', precise.trim() ? `the type ${precise.trim()}` : ''].filter(Boolean);
    return parts.length ? `No entities match ${parts.join(', ')}.` : 'No entities yet.';
  });
  const header = $derived(dossier?.entity ? { name: dossier.entity.name, type: typeLabel(dossier.entity), aliases: dossier.entity.aliases ?? [], mentions: dossier.entity.mention_count } : null);
  const records = $derived<MemoryRecord[]>(dossier?.records.items ?? []);
  const names = $derived(dossier ? entityNames(dossier) : new Map<string, string>());
  const wide = $derived(paneWidth >= 760);
  const backLabel = $derived(cursor > 0 ? '← back' : '← all entities');
</script>

<div class="pane" bind:clientWidth={paneWidth}>
  {#if !centreId}
    <form class="browse" aria-label="Browse entities" onsubmit={(e) => { e.preventDefault(); void browse(); }}>
      <label class="q"><span>Find an entity</span><input type="search" bind:this={searchEl} bind:value={query} oninput={scheduleBrowse} maxlength="512" placeholder="Browse entities by name" /></label>
      <label><span>Root</span>
        <select bind:value={root} onchange={scheduleBrowse}>
          {#each ROOTS as r (r)}<option value={r}>{r === '' ? 'any root' : r}</option>{/each}
        </select>
      </label>
      <label><span>Precise type</span><input bind:value={precise} oninput={scheduleBrowse} maxlength="64" placeholder="expanded to descendants" /></label>
    </form>
    {#if pendingRef}<p class="muted" role="status">Looking for {pendingRef}…</p>{/if}
    {#if listingLoading && listing === null}
      <p class="muted" role="status">Loading entities…</p>
    {:else if listingError}
      <p class="state" role="alert">{listingError} <button class="link" onclick={() => void browse()}>retry</button></p>
    {/if}
    {#if listing}
      {#if listing.length === 0 && !listingError}
        <p class="state" role="status">{listingMessage}</p>
      {:else}
        <ul class="listing" aria-label="Entities" aria-busy={listingLoading}>
          {#each listing.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE) as e (e.id)}
            <li><button class="entity-row" onclick={() => centre(e.id)}><span class="name">{e.name}</span><span class="muted"> · {typeLabel(e)} · {e.mention_count} mention{e.mention_count === 1 ? '' : 's'}</span></button></li>
          {/each}
        </ul>
        <LoadedPages total={listing.length} {page} onchange={(next) => (page = next)} />
        {#if listing.length >= BROWSE_LIMIT}<p class="muted refine">Top {listing.length} shown — refine to narrow.</p>{/if}
      {/if}
    {/if}
  {:else if centreState === 'loading'}
    <p class="muted" role="status">Loading entity…</p>
  {:else if centreState === 'notfound'}
    <p class="state" role="alert">That entity no longer exists. <button class="link" onclick={back}>{backLabel}</button></p>
  {:else if centreState === 'failed'}
    <p class="state" role="alert">{dossierError} <button class="link" onclick={() => centreId && centre(centreId, false)}>retry</button></p>
  {:else if header && dossier}
    <!-- The centre header is the focus target after a re-centre; its keys
         route (Backspace/Alt+← back, ↓/Enter into the neighbour list) — a
         focusable group by design (memory-browse "Keyboard and screen reader"). -->
    <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
    <div class="centre" role="group" aria-label="Centred entity" tabindex="-1" bind:this={headerEl} onkeydown={onHeaderKey} aria-describedby="mem-status">
      <div class="crumbs">
        <button class="link" onclick={back}>{backLabel}</button>
        {#if history.length > 1}
          <nav aria-label="Visited entities">{#each history.slice(0, cursor + 1) as h, i (h.id + i)}<span class="crumb">{#if i < cursor}<button class="link" onclick={() => { cursor = i; centre(h.id, false); }}>{h.name}</button>{:else}<b>{header.name}</b>{/if}{#if i < cursor} ›{/if}</span>{/each}</nav>
        {/if}
      </div>
      <h2>{header.name}</h2>
      <p class="muted">{header.type}{#if header.aliases.length} · aliases: {header.aliases.join(', ')}{/if} · {header.mentions} mention{header.mentions === 1 ? '' : 's'}</p>
      <p id="mem-status" class="muted status">{statusLine(header.name, header.type, rows.length)}</p>
    </div>
    {#if dossierError}<p class="state inline" role="alert">Could not refresh — showing the previous view. {dossierError} <button class="link" onclick={() => centreId && centre(centreId, false)}>retry</button></p>{/if}
    <div class="connection-workspace" class:split={wide && selected !== null}>
      <div class="neighbourhood">
        <div class="entity-data">
          {#if rows.length && !wide}
            <button class="link map-toggle" aria-expanded={showMap} onclick={() => (showMap = !showMap)}>{showMap ? 'Hide map' : 'Show map'}</button>
          {/if}

          {#if rows.length === 0}
            <p class="muted">No relationships link this entity yet.</p>
          {:else}
            <ul class="neighbours" aria-label="Neighbours">
              {#each rows as row, i (row.id)}
                <li class="neighbour-row">
                  <button class="neighbour" bind:this={listEls[i]} onclick={() => centre(row.id)} onkeydown={(e) => onListKey(e, i)} aria-describedby={row.rels.length ? `chips-${i}` : undefined}>
                    <span class="dir" aria-label={row.rels.every((r) => r.direction === 'out') ? 'to' : row.rels.every((r) => r.direction === 'in') ? 'from' : 'both'}>{row.rels.every((r) => r.direction === 'out') ? '→' : row.rels.every((r) => r.direction === 'in') ? '←' : '↔'}</span>
                    <span class="name">{row.name}</span>
                    <span class="verb">{row.rels.map((r) => r.verb).join(', ')}</span>
                    <span class="muted">confidence {Math.max(...row.rels.map((r) => r.confidence)).toFixed(2)}</span>
                  </button>
                  {#if row.rels.length}
                    <span class="chips" id={`chips-${i}`} aria-label="Relationships — press → on the row to reach them">
                      {#each row.rels as rel, j (rel.id)}
                        <button
                          class="chip rel"
                          aria-pressed={selected === rel.id ? 'true' : 'false'}
                          aria-label={`${rel.verb} ${rel.direction === 'out' ? 'to' : 'from'} ${row.name} — evidence`}
                          onclick={() => activateEvidence(row.id, rel.id)}
                          onkeydown={(e) => onChipKey(e, i, j, rel)}
                          title="Inspect the evidence">{rel.verb}</button>
                      {/each}
                    </span>
                  {/if}
                </li>
              {/each}
            </ul>
          {/if}
          <section class="records" aria-label="Records referencing {header.name}">
            <h3>Records referencing {header.name} ({records.length})</h3>
            {#if records.length === 0}<p class="muted">None.</p>{/if}
            <ul>
              {#each records.slice(recordPage * PAGE_SIZE, (recordPage + 1) * PAGE_SIZE) as rec (rec.id)}
                <li><span class="chip">{rec.kind}</span> {rec.content} <span class="muted">· confidence {rec.confidence.toFixed(2)}</span></li>
              {/each}
            </ul>
            <LoadedPages total={records.length} page={recordPage} onchange={(next) => (recordPage = next)} />
          </section>
        </div>
        {#if rows.length && (wide || showMap)}
          <figure class="graph">
            <figcaption class="studio-section-label">Entity graph</figcaption>
            <Neighbourhood anchorName={header.name} {rows} selectedId={selected} />
          </figure>
        {/if}
      </div>
      {#if selected !== null && active}
        <RelationshipEvidence {reads} {revision} relationshipId={selected} {names} {wide} {onopenSession} {sessionKnown} {onregistry} onclose={closeInspector} />
      {/if}
    </div>
  {/if}
</div>

<style>
  .pane { display: grid; gap: .8rem; }
  .browse { display: flex; flex-wrap: wrap; gap: .6rem; align-items: end; }
  .browse label { display: grid; gap: .15rem; font-size: .78rem; color: var(--ds-color-muted); }
  .browse .q { flex: 1 1 16rem; }
  .browse input, .browse select { font: inherit; padding: .4rem .6rem; border-radius: var(--ds-radius-control); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); color: var(--ds-color-text); min-height: 2.25rem; }
  .browse input:focus-visible, .browse select:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 1px; }
  .listing { list-style: none; margin: 0; padding: 0; display: grid; gap: .3rem; }
  .entity-row { width: 100%; text-align: left; background: var(--ds-color-surface); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .5rem .8rem; color: var(--ds-color-text); font: inherit; cursor: pointer; min-height: 2.25rem; }
  .entity-row:hover, .entity-row:focus-visible { border-color: var(--ds-color-accent); }
  .entity-row:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 1px; }
  .centre:focus { outline: none; }
  .centre h2 { margin: var(--ds-space-2) 0 var(--ds-space-1); font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-heading); overflow-wrap: anywhere; }
  .centre { min-width: 0; overflow-wrap: anywhere; }
  .crumbs { display: flex; gap: .8rem; align-items: center; font-size: .8rem; flex-wrap: wrap; }
  .crumb .link, .link { background: none; border: none; color: var(--ds-color-accent-text); padding: 0; font: inherit; cursor: pointer; }
  .status { font-size: .8rem; margin: .2rem 0 0; }
  .connection-workspace, .neighbourhood, .entity-data { display: grid; gap: var(--ds-space-4); align-items: start; min-width: 0; }
  .graph { min-width: 0; margin: 0; padding: var(--ds-space-3); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); }
  .connection-workspace.split { grid-template-columns: minmax(0, 1fr) minmax(0, 22rem); }
  .pane { container-type: inline-size; }
  @container (min-width: 48rem) { .neighbourhood { grid-template-columns: minmax(0, 1fr) minmax(0, 20rem); } }
  @container (max-width: 64rem) { .split .neighbourhood { grid-template-columns: minmax(0, 1fr); } }
  .map-toggle { justify-self: start; }
  .neighbours { list-style: none; margin: 0; padding: 0; border-block-start: 1px solid var(--ds-color-border); }
  .neighbour { display: grid; grid-template-columns: auto minmax(0, 1fr) minmax(0, 1fr) auto; gap: var(--ds-space-2); align-items: baseline; width: 100%; text-align: left; border-radius: var(--ds-radius-control); padding: var(--ds-space-2); color: var(--ds-color-text); font: inherit; cursor: pointer; min-height: 2.25rem; }
  .neighbour:hover { background: var(--ds-color-hover); }
  .neighbour:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 1px; }
  .dir { color: var(--ds-color-muted); }
  .verb { font-size: var(--ds-font-caption); color: var(--ds-color-muted); overflow-wrap: anywhere; }
  .name { min-width: 0; overflow-wrap: anywhere; }
  @container (max-width: 28rem) { .neighbour { grid-template-columns: 1rem minmax(0, 1fr); } .neighbour .verb, .neighbour .muted { grid-column: 2; } }
  .neighbour-row { display: grid; grid-template-columns: minmax(0, 1fr); border-block-end: 1px solid var(--ds-color-border); padding-block: var(--ds-space-1); }
  .chips { display: flex; flex-wrap: wrap; gap: .3rem; padding-left: 1.7rem; }
  .chip.rel { font: inherit; font-size: .72rem; font-family: var(--ds-font-control); padding: .1rem .5rem; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); color: var(--ds-color-text); cursor: pointer; min-height: 1.5rem; }
  .chip.rel[aria-pressed='true'] { border-color: var(--ds-color-accent); background: var(--ds-color-accent-soft); }
  .chip.rel:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 1px; }
  .records { margin-block-start: var(--ds-space-2); overflow-wrap: anywhere; }
  .records h3 { margin: 0 0 var(--ds-space-2); font-size: var(--ds-font-control); font-weight: var(--ds-weight-semibold); }
  .records ul { margin: 0; padding: 0; list-style: none; font-size: var(--ds-font-nav); }
  .records li { padding-block: var(--ds-space-2); border-block-start: 1px solid var(--ds-color-border); }
  .chip { font-size: .72rem; padding: .05rem .45rem; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); }
  .state { border: 1px dashed var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .8rem 1rem; margin: 0; background: var(--ds-color-surface); }
  .state.inline { font-size: .82rem; }
  .refine { margin: 0; font-size: .8rem; }
</style>
