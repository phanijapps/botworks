<script lang="ts">
  // One memory record as the Search pane shows it (memory-browse design):
  // kind and confidence, content, tags, status, provenance (who learned it,
  // from which session — "Open session" only when the app can resolve it),
  // confirmations, linked entities (→ the Graph pane), and the revision
  // chain behind an expander. Read-only.
  import { cardModel, createLatest, formatWhen, recordPreview, type RecallHit } from './memory-rules';
  import { getMemoryRecordHistory, type MemoryRecord } from '../../shared/api/client';

  import { untrack } from 'svelte';
  import type { WorkspaceReads } from './workspace-reads';

  let { reads, active, revision, hit, onopenSession, oncentre }: {
    reads: WorkspaceReads;
    active: boolean;
    revision: number;
    hit: RecallHit;
    onopenSession?: (sessionId: string) => void; // only when the app can resolve the session
    oncentre: (entityRef: string) => void;
  } = $props();

  const model = $derived(cardModel(hit));
  const learned = $derived(formatWhen(hit.record.updated_at));
  let open = $state(false);
  let stepsOpen = $state(false);
  let fullOpen = $state(false);
  let chain = $state<MemoryRecord[] | null>(null);
  let truncated = $state(false);
  let chainError = $state('');
  let controller: AbortController | undefined;
  const latest = createLatest(); // a newer toggle owns the card; unmount cancels

  const preview = $derived(recordPreview(hit.record.kind, hit.record.content));
  let settledRevision = -1;

  async function load() {
    controller?.abort();
    controller = new AbortController();
    const token = latest.next();
    chainError = '';
    const requestedRevision = revision;
    const id = hit.record.id;
    const res = await reads.get('history', id, controller.signal, (signal) => getMemoryRecordHistory(id, signal));
    if (!latest.isCurrent(token) || (!res.ok && res.aborted)) return;
    settledRevision = requestedRevision;
    if (res.ok) {
      chain = res.value.items;
      truncated = res.value.truncated;
    } else {
      chainError = res.error;
    }
  }

  $effect(() => {
    if (!active || !open) return;
    if (revision !== settledRevision) untrack(() => void load());
    return () => { controller?.abort(); latest.next(); };
  });
</script>

<article class="card" class:superseded={model.superseded} aria-label={`${model.kindLabel}: ${preview.title || preview.text}`}>
  <div class="row">
    <span class="chip kind">{model.kindLabel}</span>
    <span class="chip band {model.band}" title={model.bandLabel}>{model.bandLabel}</span>
    {#if model.superseded}<span class="chip status">superseded</span>{/if}
  </div>
  {#if preview.title}<h3>{preview.title}</h3>{/if}
  <p class="content">{preview.text}</p>
  <p class="meta muted">
    {#if hit.record.tags?.length}{#each hit.record.tags as t (t)}<span class="tag">#{t}</span>{/each} · {/if}
    {model.provenance}{#if learned} · {learned}{/if} · confirmed {model.confirmed}×
    {#if model.sourceSession && onopenSession}
      · <button class="link" onclick={() => onopenSession(model.sourceSession)}>Open session</button>
    {/if}
  </p>
  {#if hit.record.entities?.length}
    <p class="entities">
      {#each hit.record.entities as ref (ref)}
        <button class="chip entity" onclick={() => oncentre(ref)} title="Centre the graph on this entity">{ref}</button>
      {/each}
    </p>
  {/if}
  {#if preview.steps.length}
    <details bind:open={stepsOpen}><summary>Show steps</summary>{#if stepsOpen}<ol>{#each preview.steps as step}<li>{step}</li>{/each}</ol>{/if}</details>
  {/if}
  {#if preview.structured || preview.text !== hit.record.content}
    <details bind:open={fullOpen}><summary>{preview.structured ? 'View raw record' : 'Read full record'}</summary>{#if fullOpen}<p class="content">{hit.record.content}</p>{/if}</details>
  {/if}
  <details><summary>Why this matched</summary>
    <span class="score" title="recall score">score {hit.score.toFixed(2)}</span>
    <span class="lanes" aria-label="lanes">{#each hit.lanes as lane (lane)}<span class="chip lane">{lane}</span>{/each}</span>
  </details>
  <button class="expander" onclick={() => (open = !open)} aria-expanded={open ? 'true' : 'false'}>
    {open ? '▾' : '▸'} history
  </button>
  {#if open}
    {#if chain === null && !chainError}
      <p class="muted" role="status">Loading history…</p>
    {:else if chainError}
      <p class="error" role="alert">{chainError} <button type="button" class="link" onclick={() => void load()}>Retry history</button></p>
    {:else if chain && chain.length <= 1}
      <p class="muted">No corrections — this is the only version.</p>
    {:else if chain}
      <ol class="chain" aria-label="Revision chain, oldest first">
        {#each chain as rec (rec.id)}
          <li>
            <span class="chip kind">{rec.kind}</span>
            <span class="content">{rec.content}</span>
            <span class="muted"> · {formatWhen(rec.created_at)}{#if rec.status === 'superseded'} · superseded{/if}</span>
          </li>
        {/each}
      </ol>
      {#if truncated}<p class="muted">Chain truncated at 20.</p>{/if}
    {/if}
  {/if}
</article>

<style>
  .card { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .7rem .9rem; display: grid; gap: .35rem; background: var(--ds-color-surface); }
  .card.superseded { opacity: .8; border-style: dashed; }
  .row { display: flex; flex-wrap: wrap; gap: .4rem; align-items: center; }
  .chip { font-size: .72rem; padding: .1rem .5rem; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); color: var(--ds-color-text); }
  .chip.band.high { color: var(--ds-color-success-text); }
  .chip.band.low { color: var(--ds-color-danger-text); }
  .chip.entity { cursor: pointer; }
  .chip.entity:hover, .chip.entity:focus-visible { border-color: var(--ds-color-accent); }
  .score, .lanes { font-size: .75rem; color: var(--ds-color-muted); }
  .lanes { display: inline-flex; gap: .3rem; }
  h3 { margin: 0; font-size: 1rem; }
  .content { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  summary { cursor: pointer; }
  .meta { margin: 0; font-size: .78rem; }
  .tag { font-family: var(--ds-font-control); }
  .link { background: none; border: none; color: var(--ds-color-accent-text); padding: 0; font: inherit; cursor: pointer; text-decoration: underline; }
  .entities { margin: 0; display: flex; flex-wrap: wrap; gap: .3rem; }
  .expander { justify-self: start; background: none; border: none; color: var(--ds-color-muted); cursor: pointer; font: inherit; font-size: .78rem; padding: .15rem 0; min-height: 1.5rem; }
  .expander:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 2px; border-radius: 3px; }
  .chain { margin: .2rem 0 0; padding-left: 1.2rem; display: grid; gap: .3rem; font-size: .85rem; }
  .chain li { display: flex; flex-wrap: wrap; gap: .4rem; align-items: baseline; }
  .error { color: var(--ds-color-danger-text); margin: 0; font-size: .8rem; }
</style>
