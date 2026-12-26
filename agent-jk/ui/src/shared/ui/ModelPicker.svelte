<script lang="ts">
  import { tick } from 'svelte';
  import { Check, ChevronDown, ChevronRight, Search, X } from '@lucide/svelte';
  import { getModelCatalog, type CatalogModel } from '../api/client';

  let {
    value = '', id, label = 'Model', recent = [], onchoose, onmissing, onstatus, effort = "", oneffort, effortPending = false,
  }: {
    value?: string; id: string; label?: string; recent?: string[];
    onchoose?: (model: string) => void;
    effort?: string;
    effortPending?: boolean;
    oneffort?: (model: string, effort: string) => void;
    onmissing?: (model: string) => void;
    onstatus?: (status: 'loading' | 'failed' | 'empty' | 'ready') => void;
  } = $props();

  let models = $state<CatalogModel[]>([]);
 let accountProviders = $state<string[]>([]);
  let loading = $state(true);
  let failed = $state(false);
  let root: HTMLDivElement;
  let trigger: HTMLButtonElement;
  let searchInput = $state<HTMLInputElement>();
  let expanded = $state(false);
  let query = $state('');
  let active = $state('');
  let showUnverified = $state(false);
  let requestGen = 0;

  const qualified = (m: CatalogModel) => `${m.provider}/${m.id}`;
  const eligible = $derived(models.filter(model => model.chat_capability !== 'non_chat'));
  const verified = $derived(eligible.filter(model => model.chat_capability === 'chat'));
  const unknown = $derived(eligible.filter(model => model.chat_capability !== 'chat'));
  const current = $derived(eligible.find(model => qualified(model) === value));
  const efforts = $derived(current?.accepted_efforts ?? []);
  const selectedEffort = $derived(effort === 'default' ? '' : effort);
  const staleEffort = $derived(!!selectedEffort && !efforts.includes(selectedEffort));
  const effortLabel = (level: string) => level === '' ? 'Default' : level === 'xhigh' ? 'X-High' : level.charAt(0).toUpperCase() + level.slice(1);
  const effortOrder = ['off', 'none', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max', 'on'];
  const orderedEfforts = $derived([...efforts].sort((a, b) => {
    const order = (level: string) => effortOrder.includes(level) ? effortOrder.indexOf(level) : effortOrder.length;
    return order(a) - order(b);
  }));
  const missingAccount = $derived(!!value && !current && accountProviders.includes(value.split('/')[0]));
 const ready = $derived(!loading && !failed && eligible.length > 0);
  const display = $derived(loading ? 'Loading models…' : failed ? 'Models unavailable' : missingAccount ? `${value} · unavailable` : !eligible.length ? (models.length ? 'No chat models' : 'No models') : current?.display_name ?? current?.id ?? (value ? `${value} · unavailable` : 'Select a model'));
  const tokens = $derived(query.toLocaleLowerCase().trim().split(/\s+/).filter(Boolean));
  const matches = (m: CatalogModel) => tokens.every(token => `${qualified(m)} ${m.display_name ?? ""}`.toLocaleLowerCase().includes(token));
  const currentRows = $derived(!tokens.length && current ? [current] : []);
  const recentRows = $derived(!tokens.length ? recent.flatMap(key => {
    const match = eligible.find(model => qualified(model) === key);
    return match && key !== value ? [match] : [];
  }).slice(0, 3) : []);
  const pinned = $derived(new Set([...currentRows, ...recentRows].map(qualified)));
  const groups = $derived.by(() => {
    const byProvider = new Map<string, CatalogModel[]>();
    for (const model of verified.filter(matches)) {
      if (pinned.has(qualified(model))) continue;
      const list = byProvider.get(model.provider) ?? [];
      list.push(model);
      byProvider.set(model.provider, list);
    }
    return [...byProvider.entries()];
  });
  const unknownMatches = $derived(unknown.filter(model => !pinned.has(qualified(model)) && matches(model)));
  const unverifiedOpen = $derived(showUnverified || tokens.length > 0 || verified.length === 0);
  const options = $derived([...currentRows, ...recentRows, ...groups.flatMap(([, entries]) => entries), ...(unverifiedOpen ? unknownMatches : [])]);
  const matchingCount = $derived(eligible.filter(matches).length);
  const listId = $derived(`${id}-options`);
  const panelId = $derived(`${id}-picker`);
  const optionId = (key: string) => `${listId}-${encodeURIComponent(key)}`;

  $effect(() => {
    void load();
    window.addEventListener('karta:models-refreshed', handleRefreshed);
    return () => {
      window.removeEventListener('karta:models-refreshed', handleRefreshed);
      requestGen++;
    };
  });
  function handleRefreshed() {
    dismiss();
    void load();
  }
  async function load() {
    const gen = ++requestGen;
    loading = true;
    try {
      const fetched = await getModelCatalog();
      if (gen !== requestGen) return;
      models = fetched.models ?? [];
 accountProviders=fetched.account_providers ?? [];
      failed = false;
    } catch {
      if (gen !== requestGen) return;
      failed = true;
    } finally {
      if (gen === requestGen) loading = false;
    }
  }

  $effect(() => onstatus?.(loading ? 'loading' : failed ? 'failed' : eligible.length ? 'ready' : 'empty'));
  $effect(() => {
    if (!loading && !failed && value && !missingAccount && !eligible.some(model => qualified(model) === value)) onmissing?.(value);
  });

  async function show(keyboard = false, initial = '') {
    if (!ready) return;
    expanded = true;
    query = initial;
    showUnverified = false;
    active = current && !initial ? qualified(current) : options[0] ? qualified(options[0]) : '';
    await tick();
    if (expanded && (keyboard || !window.matchMedia('(max-width:800px), (max-width:1000px) and (max-height:500px)').matches)) searchInput?.focus({ preventScroll: true });
  }

  function dismiss(restoreFocus = false) {
    expanded = false;
    query = '';
    active = '';
    if (restoreFocus) trigger?.focus({ preventScroll: true });
  }
  async function choose(key: string) {
    const model = eligible.find(model => qualified(model) === key);
    if (!model) return;
    onchoose?.(key);
    if (oneffort && model.accepted_efforts?.length) {
      query = '';
      active = key;
      await tick();
      root.querySelector<HTMLButtonElement>('.effort-option[aria-pressed="true"]')?.focus({ preventScroll: true });
    } else {
      dismiss(true);
    }
  }
  function changeQuery(next: string) {
    query = next;
    active = options[0] ? qualified(options[0]) : '';
  }
  function move(delta: number) {
    const index = options.findIndex(model => qualified(model) === active);
    const next = index < 0 ? (delta > 0 ? 0 : options.length - 1) : Math.max(0, Math.min(options.length - 1, index + delta));
    active = options[next] ? qualified(options[next]) : '';
  }
  function triggerKey(event: KeyboardEvent) {
    if (!ready || event.isComposing) return;
    if (event.key === 'Escape' && expanded) { event.preventDefault(); dismiss(true); return; }
    if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
      event.preventDefault();
      if (expanded) searchInput?.focus();
      else void show(true);
    } else if (!expanded && event.key.length === 1 && event.key !== ' ' && !event.ctrlKey && !event.metaKey && !event.altKey) {
      event.preventDefault();
      void show(true, event.key);
    }
  }
  function searchKey(event: KeyboardEvent) {
    if (event.isComposing) return;
    switch (event.key) {
      case 'Escape': event.preventDefault(); dismiss(true); return;
      case 'ArrowDown': event.preventDefault(); move(1); return;
      case 'ArrowUp': event.preventDefault(); move(-1); return;
      case 'Home': case 'End':
        if (event.ctrlKey || event.metaKey || query) return;
        event.preventDefault();
        { const model = event.key === 'Home' ? options[0] : options.at(-1); active = model ? qualified(model) : ''; }
        return;
      case 'Enter': event.preventDefault(); if (active) choose(active); return;
    }
  }
  $effect(() => {
    if (expanded && active) document.getElementById(optionId(active))?.scrollIntoView({ block: 'nearest' });
  });
  async function toggleUnverified() {
    showUnverified=!showUnverified;
    if (unverifiedOpen && unknownMatches.length) {
      active=qualified(unknownMatches[0]);
      await tick();
      document.getElementById(optionId(active))?.scrollIntoView({ block:'nearest' });
    } else if (!options.some(m=>qualified(m)===active)) active=options[0] ? qualified(options[0]) : '';
  }
  function outside(event: PointerEvent) {
    if (expanded && event.target instanceof Node && !root.contains(event.target)) dismiss();
  }
  function focusOut(event: FocusEvent) {
    if (expanded && event.relatedTarget instanceof Node && !root.contains(event.relatedTarget)) dismiss();
  }
</script>

<svelte:window onpointerdown={outside} onkeydown={event=>{if(expanded&&event.key==="Escape"&&!event.defaultPrevented){event.preventDefault();dismiss(true);}}} />
<div class="model-picker" bind:this={root!} onfocusout={focusOut}>
  <button type="button" {id} role="combobox" class="trigger"
    aria-label={label} aria-describedby={`${id}-value`} aria-busy={loading || undefined}
    aria-expanded={expanded} aria-controls={expanded ? listId : undefined}
    aria-activedescendant={expanded && active ? optionId(active) : undefined}
    disabled={!ready} bind:this={trigger!} onkeydown={triggerKey}
    onclick={event => expanded ? dismiss(true) : void show(event.detail === 0)}
    title={current ? qualified(current) + (selectedEffort ? " · " + effortLabel(selectedEffort) : "") : display}>
    <span id={current && ready ? undefined : `${id}-value`}>{display}</span>
    {#if selectedEffort}<span class="effort-trigger">{effortLabel(selectedEffort)}</span>{/if}
    {#if current && ready}<span class="sr-only" id={`${id}-value`}>{current.provider} · {current.id}{selectedEffort ? " · Reasoning " + effortLabel(selectedEffort) : ""}</span>{/if}
    {#if ready}<ChevronDown size={14} aria-hidden="true" />{/if}
  </button>
  {#if expanded}
    <div class="picker-panel" id={panelId}>
      <div class="search-row">
        <div class="search-field">
        <Search size={17} aria-hidden="true" />
        <input type="search" role="combobox" aria-label="Search models" aria-expanded="true" aria-controls={listId} aria-autocomplete="list"
          aria-activedescendant={active ? optionId(active) : undefined} placeholder="Search models…" autocomplete="off"
          bind:this={searchInput!} value={query} oninput={event => changeQuery(event.currentTarget.value)} onkeydown={searchKey} />
        {#if query}<button class="search-clear" type="button" aria-label="Clear search" onclick={() => { changeQuery(''); searchInput?.focus(); }}><X size={16}/></button>{/if}
        </div>
        <button class="sheet-close" type="button" aria-label="Cancel, close model picker" onclick={() => dismiss(true)}>Cancel</button>
      </div>
      {#if current && oneffort && (orderedEfforts.length || staleEffort)}
        <div class="effort-section" role="group" aria-label="Reasoning effort">
          <div class="effort-heading"><span>Reasoning effort</span><small>{current.display_name ?? current.id}</small></div>
          {#if effortPending}<p class="effort-unavailable" role="status">Loading saved preferences…</p>{:else if staleEffort}<p class="effort-unavailable">{effortLabel(selectedEffort)} is unavailable. Choose a supported effort or Default.</p>{/if}
          <div class="effort-options">
            {#each ['', ...orderedEfforts] as level (level)}
              <button type="button" class="effort-option" aria-pressed={selectedEffort === level} disabled={effortPending}
                onclick={() => { oneffort?.(qualified(current!), level); dismiss(true); }}>{effortLabel(level)}</button>
            {/each}
          </div>
        </div>
      {/if}
      {#if tokens.length}<p class="result-count" role="status">{matchingCount} {matchingCount === 1 ? 'model' : 'models'} found</p>{/if}
      <div role="listbox" aria-label={label} id={listId} class="options">
        {#snippet row(model: CatalogModel, showProvider = false)}
          {@const key = qualified(model)}
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <div role="option" tabindex="-1" id={optionId(key)} aria-selected={value === key}
            class="option" class:active={active === key} onmousedown={event => event.preventDefault()}
            onclick={() => choose(key)}>
            <div class="option-text"><span title={model.id}>{model.display_name ?? model.id}</span>{#if showProvider}<small>{model.provider}{model.chat_capability !== 'chat' ? ' · Unverified' : ''}</small>{/if}</div>
            {#if value === key}<Check size={16} aria-hidden="true" />{/if}
          </div>
        {/snippet}
        {#if currentRows.length}
          <div role="group" aria-label="Current model" class="provider"><div class="provider-label">Current</div>
            {#each currentRows as model (qualified(model))}{@render row(model, true)}{/each}
          </div>
        {/if}
        {#if recentRows.length}
          <div role="group" aria-label="Recent models" class="provider"><div class="provider-label">Recent</div>
            {#each recentRows as model (qualified(model))}{@render row(model, true)}{/each}
          </div>
        {/if}
        {#each groups as [provider, entries], groupIndex (provider)}
          <div role="group" aria-labelledby={`${listId}-provider-${groupIndex}`} class="provider">
            <div id={`${listId}-provider-${groupIndex}`} class="provider-label">{provider}</div>
            {#each entries as model (qualified(model))}{@render row(model)}{/each}
          </div>
        {/each}
        {#if unverifiedOpen && unknownMatches.length}
          <div role="group" aria-label="Unverified models" class="provider">
            <div class="provider-label">Unverified</div>
            {#each unknownMatches as model (qualified(model))}{@render row(model, true)}{/each}
          </div>
        {/if}
        {#if !matchingCount}<p class="empty">No models match your search.</p>{/if}
      </div>
      {#if unknownMatches.length && !tokens.length && verified.length}
        <button type="button" class="unverified-toggle" aria-expanded={unverifiedOpen} onclick={toggleUnverified}>
          {#if unverifiedOpen}<ChevronDown size={15}/>{:else}<ChevronRight size={15}/>{/if}
          Unverified models <span>{unknownMatches.length}</span>
        </button>
      {/if}
    </div>
  {/if}
</div>

<style>
  .model-picker{min-width:0;max-width:100%;}
  .trigger{display:flex;align-items:center;gap:2px;justify-content:space-between;height:28px;width:clamp(91px,13vw,160px);max-width:100%;border:1px solid var(--ds-color-border-subtle);padding-inline:5px;border-radius:var(--ds-radius-control);color:var(--ds-color-muted);font-size:calc(11px * var(--ds-type-scale));cursor:pointer;}
  .trigger .effort-trigger{flex:none;max-width:45%;color:var(--ds-color-text);border-inline-start:1px solid var(--ds-color-border-subtle);padding-inline-start:4px;}
  .trigger span{overflow:hidden;white-space:nowrap;text-overflow:ellipsis;}
  .trigger :global(svg),.option :global(svg),.search-row :global(svg){flex:none;}
  .trigger:hover:not(:disabled),.trigger[aria-expanded='true']{background:var(--ds-color-hover);color:var(--ds-color-text);}
  .trigger:disabled{color:var(--ds-color-muted);cursor:default;background:transparent;}
  .picker-panel{position:absolute;z-index:25;inset-block-end:calc(100% + var(--ds-space-2));inset-inline-end:var(--ds-space-3);width:min(360px,calc(100vw - 24px));max-height:min(420px,calc(100dvh - 72px));display:flex;flex-direction:column;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-surface-raised);box-shadow:var(--ds-shadow-popover);overflow:hidden;}
  .search-row{display:flex;align-items:center;gap:8px;padding:8px 12px;border-bottom:1px solid var(--ds-color-border);color:var(--ds-color-muted);flex:none;}
  .search-row input{flex:1;min-width:0;border:0;background:transparent;color:var(--ds-color-text);height:36px;font:inherit;font-size:var(--ds-font-control);outline:none;}
  .search-field{display:flex;align-items:center;gap:8px;flex:1;min-width:0;padding-inline:10px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-field);}
  .search-field:focus-within{outline:2px solid var(--ds-color-focus);outline-offset:1px;}
  .search-row input::-webkit-search-cancel-button{display:none;}
  .search-clear,.sheet-close{display:grid;place-items:center;width:32px;height:36px;border-radius:var(--ds-radius-control);}
  .search-clear:hover,.sheet-close:hover{background:var(--ds-color-hover);}
  .sheet-close{display:none;}
  .effort-section{flex:none;padding:8px 12px;border-bottom:1px solid var(--ds-color-border);display:grid;gap:6px;}
  .effort-heading{display:flex;align-items:center;gap:8px;justify-content:space-between;font-size:var(--ds-font-caption);font-weight:var(--ds-weight-semibold);}
  .effort-heading small{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;color:var(--ds-color-muted);font-weight:400;}
  .effort-unavailable{margin:0;color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
  .effort-options{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:4px;}
  .effort-option{min-height:32px;border:1px solid var(--ds-color-border-subtle);border-radius:var(--ds-radius-control);font-size:var(--ds-font-caption);overflow-wrap:anywhere;cursor:pointer;}
  .effort-option:disabled{opacity:.6;cursor:default;}
  .effort-option:hover:not(:disabled){background:var(--ds-color-hover);}
  .effort-option[aria-pressed='true']{background:var(--ds-color-accent-soft);border-color:var(--ds-color-focus);color:var(--ds-color-text);font-weight:var(--ds-weight-semibold);}
  .result-count{margin:0;padding:6px 12px;color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
  .options{overflow:auto;overscroll-behavior:contain;min-height:0;padding:4px;}
  .provider+.provider{border-block-start:1px solid var(--ds-color-border);margin-block-start:4px;}
  .provider-label{padding:8px 8px 3px;color:var(--ds-color-muted);overflow-wrap:anywhere;font-size:var(--ds-font-caption);font-weight:var(--ds-weight-semibold);}
  .option{display:flex;align-items:center;justify-content:space-between;gap:8px;min-height:36px;padding:6px 8px;border-radius:var(--ds-radius-control);font-size:var(--ds-font-nav);cursor:pointer;}
  .option-text{display:grid;min-width:0;gap:2px;}
  .option-text span{overflow-wrap:anywhere;}
  .option-text small{color:var(--ds-color-muted);font-size:var(--ds-font-caption);font-weight:400;}
  .option[aria-selected='true']{font-weight:var(--ds-weight-semibold);}
  .option.active{background:var(--ds-color-hover);}
  .option:hover{background:var(--ds-color-accent-soft);}
  .unverified-toggle{display:flex;align-items:center;gap:6px;justify-content:flex-start;min-height:40px;padding:8px 12px;border-top:1px solid var(--ds-color-border);font-size:var(--ds-font-nav);color:var(--ds-color-muted);flex:none;}
  .unverified-toggle span{margin-inline-start:auto;}
  .unverified-toggle:hover{background:var(--ds-color-hover);}
  .empty{padding:16px 12px;color:var(--ds-color-muted);font-size:var(--ds-font-control);}
  @media(max-width:800px), (max-width:1000px) and (max-height:500px){
    .picker-panel{position:fixed;inset-inline:0;inset-block-end:max(0px,calc(100dvh - var(--workspace-visible-height,100dvh)));width:100%;max-height:min(85dvh,calc(var(--workspace-visible-height,100dvh) - 56px));border-radius:14px 14px 0 0;padding-bottom:env(safe-area-inset-bottom);}
    .search-row input{font-size:16px;height:44px;}
    .search-clear{display:grid;width:44px;height:44px;}
    .sheet-close{display:grid;min-width:44px;width:auto;height:44px;padding-inline:6px;color:var(--ds-color-text);font-size:var(--ds-font-control);}
    .option,.unverified-toggle,.effort-option{min-height:44px;}
  }
  @media(forced-colors:active){.option.active{outline:1px solid Highlight;outline-offset:-1px;}}
</style>
