<script lang="ts">
  // The Search pane (memory-browse): the agent's hybrid recall with its
  // filters. Debounced; a new query aborts the previous request and a
  // latest-request guard drops stale answers; unmount cancels. Honest
  // states: loading, "no memories match" (the one empty state — an empty
  // database is not claimed), daemon unreachable vs an HTTP error, a full
  // page's refine prompt. Read-only.
  import { untrack } from 'svelte';
  import { createLatest, DEFAULT_FILTERS, RECALL_KINDS, toRecallParams, type SearchFilters } from './memory-rules';
  import { searchMemoryRecords, type RecallHit } from '../../shared/api/client';
  import RecordCard from './RecordCard.svelte';
  import { PAGE_SIZE, type WorkspaceReads } from './workspace-reads';
  import LoadedPages from './LoadedPages.svelte';

  let { reads, active, revision, onopenSession, onloaded, sessionKnown, oncentre }: {
    reads: WorkspaceReads;
    active: boolean;
    revision: number;
    onopenSession: (sessionId: string) => void;
    onloaded: (stamp?: number) => void;
    sessionKnown: (id: string) => boolean;
    oncentre: (entityRef: string) => void; // → the Graph pane, centred
  } = $props();

  let filters = $state<SearchFilters>({ ...DEFAULT_FILTERS });
  let hits = $state<RecallHit[] | null>(null);
  let loading = $state(false);
  let transport = $state(''); // a failed call's words (unreachable or HTTP); "" when the data is fresh
  let ran = $state(false);
  let tagsText = $state('');
  let debounce: ReturnType<typeof setTimeout> | undefined;
  let controller: AbortController | undefined;
  const latest = createLatest();
  let page = $state(0);
  let pendingKey: string | undefined;
  let displayedKey: string | undefined;
  let settledRevision = -1;

  async function run() {
    clearTimeout(debounce);
    if (!active) return;
    const params = toRecallParams(filters);
    const key = JSON.stringify(params);
    if (pendingKey === key) return;
    controller?.abort();
    if (!filters.query.trim()) {
      latest.next(); hits = null; ran = false; transport = ''; loading = false; onloaded(); return;
    }
    if (displayedKey !== key) { hits = null; onloaded(); }
    pendingKey = key;
    controller = new AbortController();
    const token = latest.next();
    loading = true;
    transport = ''; // a failed call's words go here; the last data stays
    const startedRevision = revision;
    const res = await reads.get('recall', params, controller.signal, (signal) => searchMemoryRecords(params, signal));
    if (!latest.isCurrent(token)) return;
    pendingKey = undefined;
    loading = false;
    if (!res.ok && res.aborted) return;
    settledRevision = startedRevision;
    ran = true;
    if (res.ok) {
      hits = res.value.items;
      displayedKey = key;
      page = Math.min(page, Math.max(0, Math.ceil(hits.length / PAGE_SIZE) - 1));
      onloaded(res.loadedAt);
    } else {
      transport = res.error; // shown inline; the previous hits stay
    }
  }

  function cancel() {
    clearTimeout(debounce);
    controller?.abort();
    latest.next();
    pendingKey = undefined;
  }

  function schedule() {
    const key = JSON.stringify(toRecallParams(filters));
    if (pendingKey === key) return;
    cancel();
    settledRevision = -1;
    if (displayedKey !== key) { hits = null; transport = ''; onloaded(); }
    page = 0;
    debounce = setTimeout(() => void run(), 200);
  }

  function clearFilters() {
    filters = { ...DEFAULT_FILTERS, query: filters.query };
    schedule();
  }

  function toggleKind(kind: SearchFilters['kinds'][number], on: boolean) {
    filters.kinds = on ? [...filters.kinds, kind] : filters.kinds.filter((k) => k !== kind);
    schedule();
  }

  $effect(() => {
    if (!active) return;
    if (revision !== settledRevision) untrack(() => void run());
    return cancel;
  });

  const full = $derived(!!hits && hits.length >= filters.limit);
  const activeFilters = $derived([
    filters.kinds.length ? `kinds ${filters.kinds.join(', ')}` : '',
    filters.tags.length ? `tags ${filters.tags.join(', ')}` : '',
    filters.subject ? `subject ${filters.subject}` : '',
    filters.entity ? `entity ${filters.entity}` : '',
    filters.since ? `since ${filters.since}` : '',
    filters.until ? `until ${filters.until}` : '',
  ].filter(Boolean).join(' · '));
  const noMatchMessage = $derived(`No memories match “${filters.query.trim()}”${activeFilters ? ` with ${activeFilters}` : ''}.`);
</script>

<div class="pane">
  <form class="filters" aria-label="Recall filters" onsubmit={(e) => { e.preventDefault(); void run(); }}>
    <label class="query">
      <span class="visually-hidden">Query</span>
      <input type="search" bind:value={filters.query} oninput={schedule} placeholder="Search memory — the agent's recall" maxlength="512" aria-label="Query" />
    </label>
    <details class="more">
      <summary>Filters{#if activeFilters} · {activeFilters}{/if}</summary>
      <fieldset>
        <legend>Kinds</legend>
        {#each RECALL_KINDS as k (k)}
          <label class="check"><input type="checkbox" checked={filters.kinds.includes(k)} onchange={(e) => toggleKind(k, (e.currentTarget as HTMLInputElement).checked)} /> {k}</label>
        {/each}
      </fieldset>
      <label>Tags (comma-separated)<input bind:value={tagsText} oninput={() => { filters.tags = tagsText.split(',').map((t) => t.trim()).filter(Boolean); schedule(); }} /></label>
      <label>Subject<input bind:value={filters.subject} oninput={schedule} /></label>
      <label>Entity id<input bind:value={filters.entity} oninput={schedule} /></label>
      <label>Since<input type="date" bind:value={filters.since} onchange={schedule} /></label>
      <label>Until<input type="date" bind:value={filters.until} onchange={schedule} /></label>
      <button type="button" onclick={clearFilters}>Clear filters</button>
    </details>
  </form>

  {#if !filters.query.trim()}
    <p class="muted hint">Type to search what Alaya knows. The ranking, filters and lanes are exactly what an agent's <code>memory_recall</code> gets.</p>
  {:else if loading && hits === null}
    <p class="muted" role="status">Searching…</p>
  {:else if transport && hits === null}
    <p class="state" role="alert">{transport} <button class="link" onclick={() => void run()}>retry</button></p>
  {:else if ran && hits && hits.length === 0 && !transport}
    <div class="state" role="status">
      <p>{noMatchMessage}</p>
      <button class="link" onclick={clearFilters}>Clear filters</button>
    </div>
  {:else if hits}
    {#if transport}<p class="state inline" role="alert">Could not refresh — showing the previous results. {transport} <button class="link" onclick={() => void run()}>retry</button></p>{/if}
    <div class="results" aria-label="Memory records" aria-busy={loading}>
      {#each hits.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE) as h (h.record.id)}
        <RecordCard {reads} {active} {revision} hit={h} onopenSession={sessionKnown(h.record.provenance.session_id ?? '') ? onopenSession : undefined} {oncentre} />
      {/each}
    </div>
    <LoadedPages total={hits.length} {page} onchange={(next) => (page = next)} />
    {#if full}<p class="muted refine">Top {hits.length} shown — refine to narrow.</p>{/if}
  {/if}
</div>

<style>
  .pane { display: grid; gap: .8rem; max-inline-size: 54rem; }
  .filters { display: grid; gap: .5rem; }
  .query input { width: 100%; font: inherit; padding: .5rem .7rem; border-radius: var(--ds-radius-control); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); color: var(--ds-color-text); min-height: 2.25rem; }
  .query input:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 1px; }
  .more summary { cursor: pointer; color: var(--ds-color-muted); min-height: 1.5rem; display: flex; align-items: center; }
  .more fieldset { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); display: grid; gap: .5rem; padding: .6rem .8rem; margin: .4rem 0 0; }
  .more label { display: grid; gap: .15rem; font-size: .82rem; color: var(--ds-color-muted); }
  .more label input:not([type='checkbox']) { font: inherit; padding: .25rem .4rem; border-radius: 4px; border: 1px solid var(--ds-color-border); background: var(--ds-color-field); color: var(--ds-color-text); }
  .check { display: inline-flex !important; gap: .35rem; align-items: center; margin-right: .7rem; }
  .results { display: grid; gap: .6rem; }
  .state { border: 1px dashed var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .8rem 1rem; margin: 0; color: var(--ds-color-text); background: var(--ds-color-surface); }
  .state.inline { font-size: .82rem; }
  .state p { margin: 0 0 .3rem; }
  .hint { margin: 0; }
  .refine { margin: 0; font-size: .8rem; }
  .link { background: none; border: none; color: var(--ds-color-accent-text); padding: 0; font: inherit; cursor: pointer; text-decoration: underline; }
  .visually-hidden { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); }
</style>
