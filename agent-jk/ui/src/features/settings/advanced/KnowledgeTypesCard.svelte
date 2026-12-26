<script lang="ts">
  import { Network } from '@lucide/svelte';
  import CapabilityCard from './CapabilityCard.svelte';
  import {
    listKnowledgeTypes,
    getKnowledgeType,
    decideKnowledgeType,
    KnowledgeTypeRefused,
    KnowledgeTypeTokenRequired,
    type KnowledgeType,
    type KnowledgeTypeKind,
    type KnowledgeTypeStatus,
    type TypeProposal,
  } from '../../../shared/api/client';

  // The knowledge ontology (knowledge-ontology D-O10): the registry by
  // kind and status — every type with the sentence that explains it, its
  // parent, who supports it and what uses it. Accept retires are the
  // operator's decisions, confirmed here; a refusal shows its reason.
  let open = $state(false);
  let kind = $state<KnowledgeTypeKind>('entity');
  let status = $state<KnowledgeTypeStatus | ''>('');
  let types = $state<KnowledgeType[]>([]);
  let loading = $state(false);
  let connected = $state<boolean | null>(null);
  let error = $state('');
  let notice = $state('');
  // the decision the operator is confirming: the type and the action (a retired
  // name is offered Accept — the action is never inferred from the status)
  let confirm = $state<{ type: KnowledgeType; action: 'accept' | 'retire' } | null>(null);
  let busy = $state(false);
  let expanded = $state<string | null>(null);
  let detail = $state<TypeProposal[] | null>(null);
  // the registry's caps (knowledge-ontology D-O12) — the accepted cap blocks promotion
  // and manual accepts, the pending cap new proposals; both are shown, never silent
  const ACCEPTED_CAP = 128;
  const PENDING_CAP = 64;

  const roots = $derived(types.filter((t) => t.parent_key === '' || t.origin === 'seed'));
  // quota usage from one unfiltered read of the registry (kinds and statuses client-side)
  let all = $state<KnowledgeType[]>([]);
  const quota = $derived({
    accepted: all.filter((t) => t.status === 'accepted').length,
    pending: all.filter((t) => t.status === 'proposed').length,
  });

  async function load() {
    loading = true;
    connected = null;
    error = '';
    try {
      const page = await listKnowledgeTypes({ kind, status: status || undefined, limit: 500 });
      types = page.items;
      all = (await listKnowledgeTypes({ limit: 500 })).items;
      connected = true;
    } catch (e) {
      connected = false;
      error = e instanceof Error ? e.message : 'Could not read the ontology';
    } finally {
      loading = false;
    }
  }

  // expand: the type's proposals (the evidence — sessions, valid or refused and why)
  async function toggle(t: KnowledgeType) {
    if (expanded === t.id) {
      expanded = null;
      detail = null;
      return;
    }
    expanded = t.id;
    detail = null;
    try {
      const d = await getKnowledgeType(t.id);
      detail = d.proposals;
      types = types.map((x) => (x.id === t.id ? d.type : x)); // the detail carries fresh counts
    } catch (e) {
      error = e instanceof Error ? e.message : 'Could not read the type';
    }
  }

  async function apply(action: 'accept' | 'retire') {
    if (!confirm) return;
    const t = confirm.type;
    confirm = null;
    busy = true;
    error = '';
    notice = '';
    try {
      const res = await decideKnowledgeType(t.id, { expected_revision: t.revision, action });
      if (!res.ok) throw res.error;
      notice = action === 'accept' ? `Accepted ${t.name}.` : `Retired ${t.name} — no new assignments; existing ones still read.`;
      await load();
    } catch (e) {
      if (e instanceof KnowledgeTypeRefused) {
        // the daemon's reason verbatim, with the card's hint of what to do next
        const next: Record<string, string> = {
          stale_revision: ' — review and try again',
          protected_root: '',
          live_children: ' — retire its children first',
          accepted_limit: ` — the registry holds its cap of ${ACCEPTED_CAP} accepted types; retire one first`,
        };
        const refused = `Refused (${e.code}): ${e.message}${next[e.code] ?? ''}`;
        await load(); // the list reflects the daemon's truth (a stale revision reloads)…
        error = refused; // …and THEN the reason is shown — load() clears the line
      } else if (e instanceof KnowledgeTypeTokenRequired) {
        // the web client sends no bearer (the shared transport has no token path):
        // a daemon that requires one says so — the hint names the way out
        error = e.status === 403
          ? 'This daemon is reachable beyond this computer without an API token, so it refuses registry changes — set server.api_token and decide from the CLI, or use a loopback daemon.'
          : 'This daemon requires its API token for registry changes, and the web client does not send one — decide from a daemon without a token.';
      } else {
        error = e instanceof Error ? e.message : 'The decision failed';
      }
    } finally {
      busy = false;
    }
  }

  $effect(() => { if (open) void load(); });
</script>

<CapabilityCard
  icon={Network}
  title="Knowledge types"
  description="The ontology the distiller grows — what each type means, where it sits, who proposed it"
  badge={connected === false ? 'Daemon unreachable' : loading ? 'Loading…' : `${types.length} ${kind} types`}
  badgeTone={connected === false ? 'warn' : ''}
  summary={`${quota.accepted}/${ACCEPTED_CAP} accepted · ${quota.pending}/${PENDING_CAP} pending`}
  bind:open
>
  {#if connected === false}
    <p class="muted" role="status">Daemon unreachable — start zbotd and reopen Settings.</p>
    <div class="actions"><button class="secondary" onclick={() => void load()}>Retry</button></div>
  {:else if loading}
    <p class="muted" role="status">Loading…</p>
  {:else}
    <div class="fields">
      <label>Kind
        <select bind:value={kind} onchange={() => void load()}>
          <option value="entity">Entity types</option>
          <option value="relation">Relation types</option>
        </select>
      </label>
      <label>Status
        <select bind:value={status} onchange={() => void load()}>
          <option value="">All</option>
          <option value="accepted">Accepted</option>
          <option value="proposed">Proposed</option>
          <option value="retired">Retired</option>
        </select>
      </label>
    </div>
    <p class="muted" data-testid="quota">{quota.accepted} of {ACCEPTED_CAP} accepted types · {quota.pending} of {PENDING_CAP} pending proposals</p>
    {#if notice}<p class="muted" role="status" style="color:var(--ds-color-success-text)">{notice}</p>{/if}
    {#if error}<p class="muted" role="alert" style="color:var(--ds-color-danger-text)">{error}</p>{/if}
    {#if types.length === 0}
      <p class="muted">Nothing here yet. The distiller proposes types as it works; proposals with three matching sessions are accepted automatically.</p>
    {:else}
      <ul class="types" aria-label="{kind} types">
        {#each types as t (t.id)}
          <li class="type" class:retired={t.status === 'retired'}>
            <button class="type-head" aria-expanded={expanded === t.id} onclick={() => void toggle(t)}>
              <span class="type-name"><code>{t.key}</code></span>
              <span class="badge" class:ok={t.status === 'accepted'} class:warn={t.status === 'proposed'}>{t.status}</span>
              {#if t.parent_key}<span class="muted type-parent">a kind of <code>{t.parent_key}</code></span>{/if}
            </button>
            <p class="type-def">{t.definition}</p>
            {#if expanded === t.id}
              <dl class="kv">
                <dt>Support</dt><dd>{t.support} session{t.support === 1 ? '' : 's'}</dd>
                <dt>Usage</dt><dd>{t.usage}</dd>
                {#if t.aliases.length}<dt>Aliases</dt><dd>{t.aliases.join(', ')}</dd>{/if}
                {#if t.decided_by}<dt>Decided</dt><dd>by {t.decided_by}{t.decided_at ? ` · ${new Date(t.decided_at).toLocaleString()}` : ''}</dd>{/if}
                <dt>Revision</dt><dd>{t.revision}</dd>
                {#if detail === null}
                  <dt>Evidence</dt><dd>loading…</dd>
                {:else if detail.length === 0}
                  <dt>Evidence</dt><dd>no proposals recorded</dd>
                {:else}
                  <dt>Evidence</dt>
                  <dd>
                    <ul class="evidence">
                      {#each detail as p}
                        <li>
                          <code>{p.session_id === 'accepted_limit' ? 'the registry' : p.session_id}</code>
                          {p.valid ? 'voted' : 'did not count'}{p.reason ? ` — ${p.reason}` : ''}
                        </li>
                      {/each}
                    </ul>
                  </dd>
                {/if}
              </dl>
            {/if}
            <div class="actions">
              {#if t.status === 'proposed' || t.status === 'retired'}
                <button class="primary" disabled={busy} onclick={() => (confirm = { type: t, action: 'accept' })}>Accept</button>
              {/if}
              {#if t.status === 'accepted' && t.origin !== 'seed'}
                <button class="secondary" disabled={busy} onclick={() => (confirm = { type: t, action: 'retire' })}>Retire</button>
              {/if}
            </div>
          </li>
        {/each}
      </ul>
    {/if}
    {#if confirm}
      <div class="confirm" role="dialog" aria-modal="true" aria-label="Confirm the decision">
        {#if confirm.action === 'accept'}
          <p>Accept <code>{confirm.type.key}</code> as an accepted type?</p>
        {:else}
          <p>Retire <code>{confirm.type.key}</code>?</p>
          <p class="muted">Retiring blocks new assignments; existing entities keep reading with it.</p>
        {/if}
        <div class="actions">
          <button class="primary" disabled={busy} onclick={() => void apply(confirm?.action ?? 'retire')}>Confirm</button>
          <button class="secondary" disabled={busy} onclick={() => (confirm = null)}>Cancel</button>
        </div>
      </div>
    {/if}
  {/if}
</CapabilityCard>

<style>
  .types { list-style: none; margin: 0; padding: 0; display: grid; gap: var(--ds-space-2); }
  .type { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-2) var(--ds-space-3); }
  .type.retired { opacity: 0.7; }
  .type-head { all: unset; display: flex; flex-wrap: wrap; gap: var(--ds-space-2); align-items: baseline; cursor: pointer; width: 100%; }
  .type-name code { font-size: inherit; }
  .type-parent { margin-left: auto; }
  .type-def { margin: var(--ds-space-1) 0 var(--ds-space-2); }
  .confirm { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); margin-top: var(--ds-space-3); }
  .evidence { margin: 0; padding-left: var(--ds-space-3); display: grid; gap: 2px; }
</style>
