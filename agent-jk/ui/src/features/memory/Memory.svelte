<script lang="ts">
  // The Memory view (memory-browse): a main-navigation destination with two
  // APG tabs — Search (records, the agent's recall) and Graph (entities and
  // their neighbourhood). Read-only: GETs only. Freshness is honest: an
  // "as of" stamp and a refresh; no live push in this slice. The semantic
  // recall notice comes from /healthz (off with a reason, or unknown).
  import { onMount } from 'svelte';
  import { RefreshCw } from '@lucide/svelte';
  import { getHealth } from '../../shared/api/client';
  import SearchPane from './SearchPane.svelte';
  import GraphPane from './GraphPane.svelte';
  import { WorkspaceReads } from './workspace-reads';

  type Tab = 'search' | 'graph';
  const TABS: Tab[] = ['search', 'graph'];

  let { onopenSession, sessionKnown, onregistry }: {
    onopenSession: (sessionId: string) => void;
    sessionKnown: (id: string) => boolean; // the app's roster — "Open session" only when true
    onregistry?: () => void; // the registry card — through the app (never a cross-feature import)
  } = $props();

  let tab = $state<Tab>('search');
  let visitedGraph = $state(false);
  let navigation = $state<{ ref: string }>();
  const reads = new WorkspaceReads();
  let stamps = $state<Partial<Record<Tab, number>>>({});
  const asOf = $derived(stamps[tab] === undefined ? '' : new Date(stamps[tab]!).toLocaleTimeString());
  let revision = $state(0);
  type Embeddings = { state: 'on' | 'off' | 'unknown'; reason: string };
  let embeddings = $state<Embeddings>({ state: 'unknown', reason: '' });
  const tabEls: Record<Tab, HTMLButtonElement | undefined> = { search: undefined, graph: undefined };

  const tabsLabel: Record<Tab, string> = { search: 'Records', graph: 'Connections' };

  async function loadHealth() {
    try {
      const h = await getHealth();
      const e = h.memory?.embeddings;
      // a health answer WITHOUT an embeddings status is unknown — never "off"
      embeddings = !e ? { state: 'unknown', reason: '' } : e.producer === 'on' ? { state: 'on', reason: '' } : { state: 'off', reason: e.reason ?? '' };
    } catch {
      embeddings = { state: 'unknown', reason: '' };
    }
  }

  function refresh() {
    reads.clear();
    revision += 1;
  }

  onMount(() => { void loadHealth(); return () => reads.clear(); });

  function selectTab(next: Tab) {
    if (next === 'graph') visitedGraph = true;
    tab = next;
  }

  function centreOn(ref: string) {
    navigation = { ref };
    selectTab('graph');
  }

  /** APG tabs: ←/→ wrap, Home/End jump; activation follows focus. */
  function onTabKey(event: KeyboardEvent) {
    const idx = TABS.indexOf(tab);
    let next: Tab | null = null;
    if (event.key === 'ArrowRight') next = TABS[(idx + 1) % TABS.length];
    else if (event.key === 'ArrowLeft') next = TABS[(idx - 1 + TABS.length) % TABS.length];
    else if (event.key === 'Home') next = TABS[0];
    else if (event.key === 'End') next = TABS[TABS.length - 1];
    if (!next) return;
    event.preventDefault();
    selectTab(next);
    tabEls[next]?.focus();
  }

  const recallNotice = $derived(
    embeddings.state === 'on'
      ? 'semantic recall: on'
      : embeddings.state === 'off'
        ? `semantic recall off${embeddings.reason ? ` (${embeddings.reason})` : ''} — keyword and graph lanes only`
        : 'semantic recall: unknown',
  );
</script>

<section class="workspace-page" aria-label="Memory">
  <header class="workspace-page-head">
    <div>
      <h1>Memory</h1>
      <p class="muted">Browse the records and connections your agents have saved.</p>
    </div>
    <div class="head-actions">
      <details class="search-status">
        <summary>Search status</summary>
        <div class="search-status-body">
          <p class="muted recall-state" data-testid="recall-state">{recallNotice}</p>
          <p class="muted as-of" data-testid="as-of">{asOf ? `as of ${asOf}` : ''}</p>
        </div>
      </details>
      <button class="icon-button" onclick={refresh} aria-label="Refresh" title="Refresh"><RefreshCw size={16} aria-hidden="true"></RefreshCw></button>
    </div>
  </header>
  <!-- APG tabs: the tablist itself stays out of the tab order (the tabs carry a roving tabindex). -->
  <div class="tabs" role="tablist" aria-label="Memory panes" tabindex="-1" onkeydown={onTabKey}>
    {#each TABS as t (t)}
      <button
        type="button"
        role="tab"
        id={`memory-tab-${t}`}
        aria-selected={tab === t ? 'true' : 'false'}
        aria-controls={`memory-panel-${t}`}
        tabindex={tab === t ? 0 : -1}
        bind:this={tabEls[t]}
        onclick={() => selectTab(t)}
      >{tabsLabel[t]}</button>
    {/each}
  </div>
  <div id="memory-panel-search" role="tabpanel" aria-labelledby="memory-tab-search" hidden={tab !== 'search'}>
    <SearchPane {reads} active={tab === 'search'} {revision} {onopenSession} {sessionKnown} oncentre={centreOn} onloaded={(stamp) => (stamps.search = stamp)} />
  </div>
  <div id="memory-panel-graph" role="tabpanel" aria-labelledby="memory-tab-graph" hidden={tab !== 'graph'}>
    {#if visitedGraph}<GraphPane {reads} {navigation} active={tab === 'graph'} {revision} {onopenSession} {sessionKnown} {onregistry} onloaded={(stamp) => (stamps.graph = stamp)} />{/if}
  </div>
</section>

<style>
  .workspace-page-head { position: relative; }
  .search-status { font-size: var(--ds-font-nav); }
  .search-status summary { cursor: pointer; }
  .search-status-body { position: absolute; z-index: 2; inset-block-start: calc(100% + 6px); inset-inline-end: 0; width: min(17rem, 68vw); padding: var(--ds-space-2); background: var(--ds-color-surface-raised); box-shadow: var(--ds-shadow-popover); border-radius: var(--ds-radius-control); }
  .head-actions { display: flex; align-items: center; gap: .6rem; flex-wrap: wrap; }
  .recall-state, .as-of { font-size: var(--ds-font-nav); }
  .tabs { border-bottom: 1px solid var(--ds-color-border-subtle); }
  .icon-button { background: var(--ds-color-field); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); color: var(--ds-color-text); padding: .35rem .5rem; cursor: pointer; display: inline-flex; }
  .icon-button:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 2px; }
</style>
