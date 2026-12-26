<script lang="ts">
  // The Flagged pane (knowledge-graph F): the dream flags, the operator
  // decides. Every record the dream marked for a decision, filed by its first
  // flag; Delete is the bulk forget (hard, permanent — it asks through the
  // app's shared confirm card), Keep removes one flag and leaves the record
  // (it does not ask: a flag comes back if the reason stands). A
  // latest-request guard drops stale answers; a decision reloads the list.
  // The first pane here that MUTATES: every action is said, and nothing
  // happens without a click. Its buttons are the app's one system
  // (base.css: .studio-btn, the confirm card) — never rules of its own.
  import { tick, untrack } from 'svelte';
  import { FLAG_TEXT, flagGroups, flagSummary, selectionKeepable, type Flag, type KeepableFlag } from './memory-rules';
  import { forgetMemoryRecords, readFlaggedMemory, unflagMemoryRecords, type FlaggedList, type FlaggedRecord, type RecallHit } from '../../shared/api/client';
  import RecordCard from './RecordCard.svelte';
  import type { WorkspaceReads } from './workspace-reads';

  let { reads, active, revision, onloaded, oncount, onopenSession, sessionKnown, oncentre }: {
    reads: WorkspaceReads;
    active: boolean;
    revision: number;
    onloaded: (stamp?: number) => void;
    oncount?: (n: number) => void;
    onopenSession: (sessionId: string) => void;
    sessionKnown: (id: string) => boolean;
    oncentre: (entityRef: string) => void;
  } = $props();

  let list = $state<FlaggedList | null>(null);
  let loading = $state(false);
  let transport = $state('');
  let again = $state(0); // bumped after a decision, so the list is read afresh
  let selected = $state<Set<string>>(new Set());
  let busy = $state(false);
  let error = $state('');
  let said = $state('');
  // Delete asks through the app's shared confirm card (the session-removal
  // card's own): a hard delete cannot be undone.
  let confirmingDelete = $state(false);
  let deleteDialog = $state<HTMLDialogElement | null>(null);
  let deleteButton = $state<HTMLButtonElement | null>(null);
  let controller: AbortController | undefined;
  let token = 0;

  const groups = $derived(list ? flagGroups(list.items) : []);
  const chosen = $derived((list?.items ?? []).filter((it) => selected.has(it.record.id)));
  const canKeep = $derived(selectionKeepable(chosen));

  $effect(() => {
    revision;
    again;
    if (!active) return;
    untrack(() => { void load(); });
  });
  $effect(() => () => controller?.abort());
  $effect(() => { deleteDialog?.showModal(); }); // the card opens as it mounts

  async function load() {
    controller?.abort();
    controller = new AbortController();
    const mine = ++token;
    loading = true;
    const res = await reads.get('flagged', { again }, controller.signal, (signal) => readFlaggedMemory(signal));
    if (mine !== token) return;
    loading = false;
    if (!res.ok) {
      if (!res.aborted) transport = res.error;
      return;
    }
    transport = '';
    list = res.value;
    // A row that is gone is no longer selected.
    const ids = new Set(res.value.items.map((it) => it.record.id));
    selected = new Set([...selected].filter((id) => ids.has(id)));
    onloaded(res.loadedAt);
    oncount?.(res.value.items.length);
  }

  function askDelete() {
    if (chosen.length === 0) return;
    error = '';
    said = '';
    confirmingDelete = true;
  }

  // Cancel (or Escape) closes the card and gives focus back to the button
  // that opened it — the app's rule for its confirm card.
  async function cancelDelete() {
    deleteDialog?.close();
    confirmingDelete = false;
    await tick();
    deleteButton?.focus();
  }

  async function decide(action: 'delete' | 'keep') {
    if (chosen.length === 0) return;
    busy = true;
    error = '';
    said = '';
    try {
      if (action === 'delete') {
        const out = await forgetMemoryRecords(chosen.map((it) => it.record.id));
        said = `Deleted ${out.forgotten} record${out.forgotten === 1 ? '' : 's'} — permanently${out.unknown ? `; ${out.unknown} were already gone` : ''}.`;
        deleteDialog?.close();
        confirmingDelete = false;
      } else {
        // One flag per request: the rows' first flags, grouped.
        let kept = 0;
        const keepable: KeepableFlag[] = ['stale', 'consolidated', 'merge_candidate'];
        for (const flag of keepable) {
          const ids = chosen.filter((it) => it.flags[0] === flag).map((it) => it.record.id);
          if (ids.length) kept += (await unflagMemoryRecords(ids, flag)).unflagged;
        }
        said = `Kept ${kept} record${kept === 1 ? '' : 's'} — the flag is gone, the record stays.`;
      }
      selected = new Set();
      reads.clear(); // the list changed: nothing cached about it is true any more
      again += 1;
    } catch (e) {
      error = e instanceof Error ? e.message : 'The decision failed';
    } finally {
      busy = false;
    }
    await tick();
    deleteButton?.focus();
  }

  function toggle(id: string, on: boolean) {
    const next = new Set(selected);
    if (on) next.add(id); else next.delete(id);
    selected = next;
  }
  function toggleGroup(rows: FlaggedRecord[], on: boolean) {
    const next = new Set(selected);
    for (const r of rows) { if (on) next.add(r.record.id); else next.delete(r.record.id); }
    selected = next;
  }
  const allOn = (rows: FlaggedRecord[]) => rows.every((r) => selected.has(r.record.id));
  const someOn = (rows: FlaggedRecord[]) => rows.some((r) => selected.has(r.record.id));
  const asHit = (it: FlaggedRecord): RecallHit => ({ record: it.record, score: 0, lanes: [] });
  const plural = (n: number) => (n === 1 ? 'record' : 'records');
</script>

<div class="pane" aria-busy={loading}>
  {#if transport}
    <div class="state" role="alert"><p>Could not read the flagged records: {transport}</p><button type="button" class="studio-btn" onclick={() => void load()}>Retry</button></div>
  {:else if !list}
    <p class="state" role="status">Reading…</p>
  {:else if list.items.length === 0}
    <p class="state" role="status">Nothing is flagged. When the dream finds a record no recall has returned, one whose knowledge lives in the graph, or two that say the same thing, it leaves it here.</p>
  {:else}
    <header class="head">
      <p class="muted summary">{flagSummary(list.counts)}</p>
      <div class="actions" role="group" aria-label="Decide on the selected records">
        <button type="button" class="studio-btn danger" disabled={busy || chosen.length === 0} bind:this={deleteButton} onclick={askDelete}>Delete {chosen.length || ''} selected…</button>
        <button type="button" class="studio-btn" disabled={busy || !canKeep} title={canKeep ? 'Remove the flag; the records stay' : 'A proposed correction is applied or dismissed in Settings › Advanced › Proposals'} onclick={() => void decide('keep')}>Keep {chosen.length || ''} selected</button>
        {#if selected.size}<button type="button" class="studio-btn" disabled={busy} onclick={() => (selected = new Set())}>Select none</button>{/if}
      </div>
    </header>
    {#if confirmingDelete}
      <!-- The app's shared confirm card (the session-removal card's): Cancel takes focus when it opens. -->
      <dialog bind:this={deleteDialog} class="confirm-card" role="alertdialog" aria-labelledby="flagged-delete-title" aria-describedby="flagged-delete-text" oncancel={(ev) => { ev.preventDefault(); void cancelDelete(); }}>
        <h3 id="flagged-delete-title">Delete {chosen.length} {plural(chosen.length)}?</h3>
        <p id="flagged-delete-text" class="muted">The {chosen.length === 1 ? 'record, its evidence and its citations' : 'records, their evidence and their citations'} will be permanently deleted. This cannot be undone.</p>
        {#if error}<p role="alert">{error}</p>{/if}
        <div class="confirm-actions">
          <button class="cancel" disabled={busy} onclick={() => void cancelDelete()}>Cancel</button>
          <button class="danger" disabled={busy} onclick={() => void decide('delete')}>Delete {chosen.length} {plural(chosen.length)}</button>
        </div>
      </dialog>
    {/if}
    {#if error && !confirmingDelete}<p class="state inline" role="alert">{error}</p>{/if}
    {#if said}<p class="state inline" role="status">{said}</p>{/if}
    {#each groups as g (g.flag)}
      {@const text = FLAG_TEXT[g.flag]}
      <section class="group" aria-labelledby="flag-{g.flag}">
        <h2 id="flag-{g.flag}">{text.title} <span class="muted">{g.rows.length}</span></h2>
        <p class="muted why">{text.why}</p>
        <label class="select-all"><input type="checkbox" checked={allOn(g.rows)} indeterminate={someOn(g.rows) && !allOn(g.rows)} onchange={(ev) => toggleGroup(g.rows, (ev.currentTarget as HTMLInputElement).checked)} /> Select all {text.title.toLowerCase()}</label>
        <div class="rows">
          {#each g.rows as it (it.record.id)}
            <div class="row" class:selected={selected.has(it.record.id)}>
              <input type="checkbox" aria-label="Select {it.record.content.slice(0, 60)}" checked={selected.has(it.record.id)} onchange={(ev) => toggle(it.record.id, (ev.currentTarget as HTMLInputElement).checked)} />
              <div class="card">
                <RecordCard {reads} {active} {revision} hit={asHit(it)} why={false} onopenSession={sessionKnown(it.record.provenance?.session_id ?? '') ? onopenSession : undefined} {oncentre} />
                {#if it.flags.length > 1}<p class="muted also">Also: {it.flags.slice(1).map((f) => FLAG_TEXT[f].title.toLowerCase()).join(', ')}</p>{/if}
              </div>
            </div>
          {/each}
        </div>
      </section>
    {/each}
  {/if}
</div>

<style>
  .pane { display: grid; gap: var(--ds-space-3); }
  /* The honest states, drawn as the Search and Graph panes draw theirs. */
  .state { border: 1px dashed var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .8rem 1rem; margin: 0; color: var(--ds-color-text); background: var(--ds-color-surface); }
  .state p { margin: 0 0 .3rem; }
  .state.inline { font-size: .82rem; padding: .5rem .8rem; }
  .head { display: grid; gap: var(--ds-space-2); }
  .summary { margin: 0; }
  .actions { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; }
  /* Buttons come from the app's one system (base.css: .studio-btn, the confirm card) — nothing of the pane's own. */
  .group h2 { margin: 0; font-size: var(--ds-font-nav); text-transform: uppercase; letter-spacing: 0.06em; }
  .why { margin: 0; }
  .select-all { display: inline-flex; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-nav); }
  .rows { display: grid; gap: var(--ds-space-2); }
  .row { display: grid; grid-template-columns: auto 1fr; gap: var(--ds-space-2); align-items: start; padding: var(--ds-space-1); border-radius: var(--ds-radius-md); }
  .row.selected { background: var(--ds-color-accent-soft); }
  .row input, .select-all input { width: 16px; height: 16px; margin: var(--ds-space-2) 0 0; accent-color: var(--ds-color-accent); }
  .also { margin: var(--ds-space-1) 0 0; font-size: var(--ds-font-nav); }
</style>
