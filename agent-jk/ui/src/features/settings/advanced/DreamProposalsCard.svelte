<script lang="ts">
  import { ListChecks } from '@lucide/svelte';
  import CapabilityCard from './CapabilityCard.svelte';
  import {
    decideMemoryProposal,
    listMemoryProposals,
    type ProposalCorrection,
    type ProposalDecision,
    type ProposalList,
    type ProposalMerge,
  } from '../../../shared/api/client';

  // A dream proposes; the operator decides. The dream's reconcile phase leaves
  // correction candidates (two records disagree — the proposed correction cites
  // both) and near-duplicates (a record tagged as a restatement of an older
  // one) here. Applying a correction ends the OLDER statement; applying a
  // merge folds the older into the newer. Dismissing a correction forgets it;
  // dismissing a merge only removes the tag. Nothing is decided without a click.
  let open = $state(false);
  let connected = $state<boolean | null>(null);
  let loading = $state(false);
  let list = $state<ProposalList>({ corrections: [], merges: [] });
  let busy = $state('');
  let error = $state('');
  let said = $state('');

  const waiting = $derived(list.corrections.length + list.merges.length);

  async function load() {
    loading = true;
    connected = null;
    try {
      list = await listMemoryProposals();
      connected = true;
    } catch {
      connected = false;
    } finally {
      loading = false;
    }
  }

  async function decide(kind: 'correction' | 'merge', id: string, decision: ProposalDecision, what: string) {
    busy = id;
    error = '';
    said = '';
    try {
      await decideMemoryProposal(id, decision);
      said = what;
      await load();
    } catch (e) {
      error = e instanceof Error ? e.message : 'The decision failed';
    } finally {
      busy = '';
    }
  }

  const day = (iso: string) => new Date(iso).toLocaleDateString(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

  $effect(() => { void load(); });
</script>

<CapabilityCard
  icon={ListChecks}
  title="Proposals"
  description="What the dream left for you to decide"
  badge={connected === false ? 'Daemon unreachable' : loading ? 'Loading…' : waiting === 0 ? 'Nothing to decide' : `${waiting} waiting`}
  badgeTone={connected === false ? 'warn' : waiting > 0 ? 'ok' : ''}
  summary={connected === true && waiting > 0 ? `${list.corrections.length} correction${list.corrections.length === 1 ? '' : 's'} · ${list.merges.length} merge${list.merges.length === 1 ? '' : 's'}` : ''}
  bind:open
>
  {#if connected === false}
    <p class="muted" role="status">Daemon unreachable — start the daemon and reopen Settings.</p>
    <div class="actions"><button class="secondary" onclick={() => void load()}>Retry</button></div>
  {:else if loading && waiting === 0}
    <p class="muted" role="status">Loading…</p>
  {:else if waiting === 0}
    <p class="muted" role="status">Nothing to decide. When a dream finds two records that disagree, or two that say the same thing, it leaves them here.</p>
  {:else}
    {#if list.corrections.length > 0}
      <p class="muted list-label" style="font-size:var(--ds-font-nav)">Contradictions — the dream’s correction, and the two records it cites. Applying ends the older statement.</p>
      <ul class="proposals" aria-label="Contradictions">
        {#each list.corrections as c (c.record.id)}
          <li class="proposal" data-kind="correction">
            <p class="claim">“{c.record.content}”</p>
            <ol class="evidence">
              <li><span class="muted when">{day(c.evidence[0].created_at)}</span> {c.evidence[0].content} <span class="muted">— ends if applied</span></li>
              <li><span class="muted when">{day(c.evidence[1].created_at)}</span> {c.evidence[1].content}</li>
            </ol>
            <div class="actions">
              <button class="primary" onclick={() => void decide('correction', c.record.id, 'apply', 'Applied — the older statement is superseded; the correction stands.')} disabled={busy !== ''}>Apply correction</button>
              <button class="secondary" onclick={() => void decide('correction', c.record.id, 'dismiss', 'Dismissed — the proposed correction is forgotten.')} disabled={busy !== ''}>Dismiss</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    {#if list.merges.length > 0}
      <p class="muted list-label" style="font-size:var(--ds-font-nav)">Near-duplicates — the same statement twice. Applying folds the older into the newer.</p>
      <ul class="proposals" aria-label="Near-duplicates">
        {#each list.merges as m (m.record.id)}
          <li class="proposal" data-kind="merge">
            <p class="claim">{m.record.content}</p>
            <p class="muted dup"><span class="when">{day(m.duplicate_of.created_at)}</span> {m.duplicate_of.content}</p>
            <div class="actions">
              <button class="primary" onclick={() => void decide('merge', m.record.id, 'apply', 'Merged — the older statement folded into the newer.')} disabled={busy !== ''}>Merge into this</button>
              <button class="secondary" onclick={() => void decide('merge', m.record.id, 'dismiss', 'Dismissed — both statements stand.')} disabled={busy !== ''}>Dismiss</button>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    {#if error}<p class="muted" role="alert" style="color:var(--ds-color-danger-text)">{error}</p>{/if}
    {#if said}<p class="muted" role="status" style="color:var(--ds-color-success-text)">{said}</p>{/if}
  {/if}
</CapabilityCard>

<style>
  .actions { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; margin-top: var(--ds-space-2); }
  .list-label { margin: var(--ds-space-3) 0 var(--ds-space-1); }
  .proposals { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--ds-space-3); max-height: 28rem; overflow-y: auto; font-size: var(--ds-font-nav); }
  .proposal { padding: var(--ds-space-2) 0; border-top: 1px solid var(--ds-color-navigation-divider); }
  .proposal:first-child { border-top: 0; padding-top: 0; }
  .claim { margin: 0; font-weight: 500; }
  .evidence { margin: var(--ds-space-1) 0 0; padding-left: var(--ds-space-4); color: var(--ds-color-muted); }
  .evidence li + li { margin-top: 2px; }
  .dup { margin: var(--ds-space-1) 0 0 var(--ds-space-4); }
  .when { white-space: nowrap; font-variant-numeric: tabular-nums; }
</style>
