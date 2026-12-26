<script lang="ts">
  import { tick } from 'svelte';
  import { ArrowDown, ArrowLeft, ArrowUp, Plus, X } from '@lucide/svelte';
  import ResultCard from '../../shared/ui/surface/ResultCard.svelte';
  import { stickers } from '../../shared/ui/surface/visual-data';
  import { listComponentLayouts, mutateComponentLayout, previewComponentLayout,
    type ComponentCatalog, type ComponentLayout, type ComponentLayoutEntry,
    type ComponentMutation, type AgentSurface } from '../../shared/api/client';

  type Block = ComponentLayout['blocks'][number];

  let catalog = $state<ComponentCatalog>();
  let picked = $state<ComponentLayoutEntry>();
  let layout = $state<ComponentLayout>();
  let layoutName = $state<HTMLInputElement>();
  let componentTypes = $state<HTMLUListElement>();
  let librarySearch = $state<HTMLInputElement>();
  let starterKind: Block['component'] | undefined;
  let id = $state('');
  let search = $state('');
  let busy = $state(false);
  let error = $state('');
  let status = $state('');
  let preview = $state<AgentSurface>();
  let samples = $state<Record<string, string[]>>({});
  let matches = $derived((catalog?.layouts ?? []).filter((entry) =>
    (entry.draft?.title ?? entry.published?.title ?? entry.id).toLowerCase().includes(search.trim().toLowerCase())));
  const blockKinds: Block['component'][] = ['Chart', 'Image', 'Sticker', 'Summary', 'Metrics', 'Table', 'Timeline', 'Sources'];

  async function reload() {
    try { catalog = await listComponentLayouts(); }
    catch { error = 'Could not load the component library.'; }
  }

  $effect(() => { void reload(); });

  function open(entry?: ComponentLayoutEntry, { duplicate = false, kind = 'Summary' }: { duplicate?: boolean; kind?: Block['component'] } = {}) {
    picked = duplicate ? undefined : entry;
    const initial = entry?.draft ?? entry?.published;
    layout = initial ? structuredClone($state.snapshot(initial)) :
      { title: '', description: '', blocks: [{ component: kind, title: kind, input: kind.toLowerCase(),
        ...(hasColumns(kind) ? { columns: ['Label', 'Value'] } : {}),
      }] };
    if (duplicate && initial) {
      layout.title = initial.title + ' copy';
      delete layout.agent_ids;
    }
    id = duplicate ? (entry?.id ?? '') + '-copy' : entry?.id ?? '';
    preview = undefined;
    samples = {};
    error = '';
    status = '';
  }

  async function startFrom(kind: Block['component']) {
    open(undefined, { kind });
    starterKind = kind;
    await tick();
    layoutName?.focus();
  }

  async function returnToLibrary() {
    layout = undefined;
    error = '';
    await tick();
    const starter = starterKind
      ? componentTypes?.querySelector<HTMLButtonElement>(`button[data-kind="${starterKind}"]`)
      : undefined;
    (starter ?? librarySearch)?.focus();
    starterKind = undefined;
  }

  function move(from: number, delta: number) {
    if (!layout) return;
    const to = from + delta;
    const block = layout.blocks[from];
    if (!block || to < 0 || to >= layout.blocks.length) return;
    layout.blocks.splice(from, 1);
    layout.blocks.splice(to, 0, block);
    preview = undefined;
  }

  function addBlock() {
    if (!layout || layout.blocks.length >= 8) return;
    let i = layout.blocks.length + 1;
    while (layout.blocks.some((block) => block.input === `block_${i}`)) i++;
    layout.blocks.push({ component: 'Summary', title: '', input: `block_${i}` });
    preview = undefined;
  }

  function sample(block: Block, index: number) {
    return samples[block.input]?.[index] ?? (block.component === 'Summary' ? 'Example summary' : `Example ${index + 1}`);
  }

  function updateSample(block: Block, index: number, value: string) {
    const next = [...(samples[block.input] ?? [])];
    next[index] = value;
    samples[block.input] = next;
    preview = undefined;
  }

  function hasColumns(kind: Block['component']) {
    return kind === 'Metrics' || kind === 'Table' || kind === 'Timeline' || kind === 'Sources';
  }

  const chartExample = JSON.stringify({
    kind: 'bar', unit: 'runs', labels: ['First ODI', 'Second ODI'],
    series: [{ name: 'Player A', values: [42, 61] }, { name: 'Player B', values: [35, 74] }],
  }, null, 2);
  const pinExample = JSON.stringify([{ x: 0.5, y: 0.46, label: 'Detail to review' }], null, 2);

  function sampleValue(block: Block) {
    const values = samples[block.input];
    switch (block.component) {
      case 'Chart': return JSON.parse(values?.[0] ?? chartExample);
      case 'Image': return { file: 'sample.png', alt: values?.[0] ?? 'Sample ward image',
        pins: JSON.parse(values?.[1] ?? pinExample) };
      case 'Sticker': return values?.[0] ?? 'celebrate';
      case 'Summary': return sample(block, 0);
      default: return [(block.columns ?? []).map((_, index) => sample(block, index))];
    }
  }

  async function showPreview() {
    if (!layout || busy) return;
    let values: Record<string, unknown>;
    try { values = Object.fromEntries(layout.blocks.map((block) => [block.input, sampleValue(block)])); }
    catch { preview = undefined; error = 'Check the JSON sample values for your chart or annotations.'; return; }
    busy = true;
    error = '';
    const result = await previewComponentLayout({ layout, sample_values: JSON.stringify(values) });
    if (result.ok) { preview = result.data; status = 'Preview updated.'; }
    else { preview = undefined; error = result.error; }
    busy = false;
  }

  async function mutate(operation: ComponentMutation['operation']) {
    if (!layout || busy) return;
    busy = true;
    error = '';
    const target = id.trim() || layout.title.toLowerCase().trim().replace(/[^a-z0-9]+/g, '-').slice(0, 48).replace(/-+$/, '');
    const result = await mutateComponentLayout({ operation, id: target, generation: picked?.generation ?? 0,
      layout: operation === 'retire' ? undefined : layout });
    if (result.ok) {
      picked = result.data;
      id = result.data.id;
      status = operation === 'publish' ? 'Published for new agent runs.' : operation === 'retire' ?
        'Retired. Saved cards are still available.' : 'Draft saved.';
      await reload();
    } else {
      error = result.error;
      if (result.code === 'layout_conflict') await reload();
    }
    busy = false;
  }

  function setAgent(agentID: string, enabled: boolean) {
    if (!layout?.agent_ids) return;
    layout.agent_ids = enabled ? [...new Set([...layout.agent_ids, agentID])] :
      layout.agent_ids.filter((value) => value !== agentID);
  }
</script>

{#if !layout}
  <h3>Installed components</h3>
  <ul class="component-types" bind:this={componentTypes} aria-label="Installed components">
    {#each blockKinds as kind}
      <li><button type="button" class="studio-btn" data-kind={kind} aria-label={`Start with ${kind}`} onclick={() => void startFrom(kind)}>{kind}</button></li>
    {/each}
  </ul>
  <h3>Layouts</h3>
  <div class="toolbar">
    <input type="search" aria-label="Search layouts" placeholder="Search layouts" bind:this={librarySearch} bind:value={search} />
    <button type="button" class="studio-btn primary" onclick={() => open()}><Plus size={16} /> New layout</button>
  </div>
  {#if error}<p role="alert">{error} <button type="button" class="studio-btn" onclick={reload}>Retry</button></p>{/if}
  {#if catalog?.load_error}<p role="alert">{catalog.load_error}</p>{/if}
  {#if !catalog && !error}<p role="status">Loading components…</p>
  {:else if catalog && !matches.length}<p>No matching layouts.</p>{/if}
  <ul class="library">
    {#each matches as entry (entry.id)}
      <li>
        <button type="button" class="entry" onclick={() => open(entry)}>
          <strong>{entry.draft?.title || entry.published?.title || entry.id}</strong>
          <span>{entry.built_in ? 'Built-in' : entry.retired ? 'Retired' : entry.draft ? 'Draft' : 'Published'}</span>
        </button>
        <button type="button" class="studio-btn" aria-label={`Duplicate ${entry.published?.title ?? entry.id}`} onclick={() => open(entry, { duplicate: true })}>Duplicate</button>
      </li>
    {/each}
  </ul>
{:else}
  <div class="toolbar">
    <button type="button" class="studio-btn" onclick={() => void returnToLibrary()} disabled={busy}><ArrowLeft size={16} /> Components</button>
    {#if !picked?.built_in}
      <button type="button" class="studio-btn" disabled={busy} onclick={() => void mutate('save')}>Save draft</button>
      <button type="button" class="studio-btn primary" disabled={busy} onclick={() => void mutate('publish')}>Publish</button>
    {/if}
  </div>
  {#if error}
    <p role="alert">{error}</p>
    {@const latest = catalog?.layouts.find((entry) => entry.id === id && entry.generation !== picked?.generation)}
    {#if latest}<button type="button" class="studio-btn" onclick={() => open(latest)}>Reload saved layout</button>{/if}
  {/if}
  <p role="status">{status}</p>
  <div class="editor">
    <fieldset disabled={busy || picked?.built_in}>
      <legend>Layout</legend>
      <label>Name <input maxlength="100" bind:this={layoutName} bind:value={layout.title} /></label>
      <label>Layout ID <input maxlength="48" bind:value={id} disabled={!!picked} placeholder="Generated from the name" /></label>
      <label>When agents should use it <textarea maxlength="240" rows="2" bind:value={layout.description}></textarea></label>
      {#each layout.blocks as block, index}
        <details class="block">
          <summary>{block.title || block.component}</summary>
          <label>Block type
            <select bind:value={block.component} onchange={() => {
              block.columns = hasColumns(block.component) ? block.columns ?? ['Label', 'Value'] : undefined;
              delete samples[block.input];
              preview = undefined;
            }}>
              {#each blockKinds as kind}<option value={kind}>{kind}</option>{/each}
            </select>
          </label>
          <label>Title <input maxlength="100" bind:value={block.title} /></label>
          <label>Input field <input maxlength="32" bind:value={block.input} /></label>
          {#if hasColumns(block.component)}
            <label>Columns, separated by commas
              <input value={block.columns?.join(', ') ?? ''} onchange={(event) => { block.columns = event.currentTarget.value.split(',').map((v) => v.trim()); }} />
            </label>
          {/if}
          <div class="toolbar">
            <button type="button" class="studio-btn" aria-label={`Move ${block.title || block.component} up`} disabled={index === 0} onclick={() => move(index, -1)}><ArrowUp size={14} /></button>
            <button type="button" class="studio-btn" aria-label={`Move ${block.title || block.component} down`} disabled={index === (layout?.blocks.length ?? 1) - 1} onclick={() => move(index, 1)}><ArrowDown size={14} /></button>
            <button type="button" class="studio-btn" aria-label={`Remove ${block.title || block.component}`} onclick={() => { layout?.blocks.splice(index, 1); preview = undefined; }}><X size={14} /></button>
          </div>
        </details>
      {/each}
      <button type="button" class="studio-btn" disabled={layout.blocks.length >= 8} onclick={addBlock}><Plus size={14} /> Add block</button>
      <label>Available to
        <select value={layout.agent_ids === undefined ? 'all' : 'selected'} onchange={(event) => {
          if (layout) layout.agent_ids = event.currentTarget.value === 'all' ? undefined : [];
        }}>
          <option value="all">All eligible agents</option>
          <option value="selected">Selected agents</option>
        </select>
      </label>
      {#if layout.agent_ids}
        {#each catalog?.agents ?? [] as agent (agent.id)}
          <label class="choice"><input type="checkbox" checked={layout.agent_ids.includes(agent.id)} onchange={(e) => setAgent(agent.id, e.currentTarget.checked)} />{agent.name}</label>
        {/each}
        {#each layout.agent_ids.filter((value) => !catalog?.agents.some((agent) => agent.id === value)) as unavailable (unavailable)}
          <button type="button" class="studio-btn" onclick={() => setAgent(unavailable, false)}>Remove unavailable agent</button>
        {/each}
      {/if}
      {#if picked?.published && !picked.retired && !picked.built_in}
        <button type="button" class="studio-btn" onclick={() => void mutate('retire')}>Retire layout</button>
      {/if}
    </fieldset>
    <fieldset disabled={busy}>
      <legend>Preview</legend>
      <button type="button" class="studio-btn" onclick={() => void showPreview()}>Preview sample values</button>
      {#if preview}<ResultCard surface={preview} preview />{/if}
      <details class="block">
        <summary>Sample values</summary>
        {#each layout.blocks as block}
          {#if block.component === 'Chart'}
            <label>{block.title || 'Chart'} data
              <textarea rows="7" spellcheck="false" value={samples[block.input]?.[0] ?? chartExample}
                oninput={(event) => updateSample(block, 0, event.currentTarget.value)}></textarea>
            </label>
          {:else if block.component === 'Image'}
            <label>{block.title || 'Image'} alternative text
              <input value={samples[block.input]?.[0] ?? 'Sample ward image'}
                oninput={(event) => updateSample(block, 0, event.currentTarget.value)} />
            </label>
            <label>Annotations
              <textarea rows="4" spellcheck="false" value={samples[block.input]?.[1] ?? pinExample}
                oninput={(event) => updateSample(block, 1, event.currentTarget.value)}></textarea>
            </label>
          {:else if block.component === 'Sticker'}
            <label>{block.title || 'Sticker'}
              <select value={samples[block.input]?.[0] ?? 'celebrate'} onchange={(event) => updateSample(block, 0, event.currentTarget.value)}>
                {#each Object.entries(stickers) as [id, sticker]}<option value={id}>{sticker.symbol} {sticker.label}</option>{/each}
              </select>
            </label>
          {:else}
            {#each (block.component === 'Summary' ? [block.title] : block.columns ?? []) as column, index}
              <label>{column || block.input}
                <input value={sample(block, index)} oninput={(event) => updateSample(block, index, event.currentTarget.value)} />
              </label>
            {/each}
          {/if}
        {/each}
      </details>
    </fieldset>
  </div>
{/if}

<style>
  h3 { margin: 0 0 var(--ds-space-2); font-size: var(--ds-font-body); font-weight: 600; }
  .component-types { display: flex; flex-wrap: wrap; gap: var(--ds-space-2);
    list-style: none; padding: 0; margin: 0 0 var(--ds-space-5); }
  .toolbar { display: flex; align-items: center; flex-wrap: wrap; gap: var(--ds-space-2); margin-block-end: var(--ds-space-3); }
  .toolbar input { flex: 1; }
  .library { margin: 0; padding: 0; list-style: none; }
  .library li { display: flex; align-items: center; gap: var(--ds-space-3); padding-block: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border); }
  .entry { display: flex; align-items: center; gap: var(--ds-space-3); justify-content: space-between; flex: 1; min-width: 0; text-align: left; padding: var(--ds-space-2); }
  .entry:hover { background: var(--ds-color-hover); }
  span { color: var(--ds-color-muted); }
  .editor { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr)); gap: var(--ds-space-5); }
  fieldset { min-width: 0; display: grid; align-content: start; gap: var(--ds-space-3); }
  legend { font-weight: 600; margin-block-end: var(--ds-space-3); }
  label { display: grid; gap: var(--ds-space-1); }
  .choice { display: flex; align-items: center; gap: var(--ds-space-2); }
  .block { padding: var(--ds-space-2); border: 1px solid var(--ds-color-border); }
  .block label { margin-block: var(--ds-space-2); }
  input:not([type='checkbox']), textarea, select {
    min-width: 0; min-height: var(--ds-control-standard); padding-inline: var(--ds-space-2);
    background: var(--ds-color-field); border: 1px solid var(--ds-color-border);
  }
  summary { cursor: pointer; }
  [role='alert'] { color: var(--ds-color-danger-text); }
</style>
