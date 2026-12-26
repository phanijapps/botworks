<script lang="ts">
  // The relationship inspector (distill-relations D-R8): one edge's
  // evidence — the verb with its definition and registry status (a retired
  // verb in use: "cannot assign" + a link to the registry card through an
  // APP callback; a pending one: the requested and the recorded type;
  // unregistered), the basis mix, the distinct support count, first/last
  // support, and the contributions with their provenance ("Open session"
  // through the app's callback when resolvable), their records as compact
  // cards with their status, and the requested type. A legacy edge reads
  // "evidence not recorded". Loading and errors go through the SHORT
  // status element; the body is not a live region.
  import { formatWhen, type RelationshipDetail } from './memory-rules';

  let { detail, status, error, names, onopenSession, sessionKnown, onregistry, onclose, onretry }: {
    detail: RelationshipDetail | null;
    status: string;
    error: string;
    names: Map<string, string>;
    onopenSession?: (sessionId: string) => void;
    sessionKnown: (id: string) => boolean;
    onregistry?: () => void;
    onclose: () => void;
    onretry: () => void;
  } = $props();

  const basisText = $derived(
    detail ? Object.entries(detail.relationship.basis).map(([k, v]) => `${k} ×${v}`).join(', ') : '',
  );
  const isLegacy = $derived(!!detail && detail.contributions.length === 0);
  const badge = $derived.by(() => {
    if (!detail) return { text: '', tone: 'neutral' };
    const r = detail.relationship;
    switch (r.type_status) {
      case 'retired':
        return { text: 'retired — in use, cannot assign', tone: 'warn' };
      case 'proposed':
        return { text: `proposed — recorded under its accepted parent`, tone: 'warn' };
      case 'unregistered':
        return { text: 'unregistered — never in the registry', tone: 'bad' };
      default:
        return { text: 'accepted', tone: 'ok' };
    }
  });

  // Escape closes the inspector — unless a modal (Settings) is open above it:
  // the topmost surface owns Escape.
  function keydown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return;
    if (document.querySelector('dialog[open]')) return;
    event.preventDefault();
    onclose();
  }
</script>

<svelte:window onkeydown={keydown} />

<section class="inspector" aria-label="Relationship evidence">
  <header class="head">
    <div>
      <h3>{detail ? detail.relationship.type.replaceAll('_', ' ') : 'Relationship'}</h3>
      {#if detail}
        <p class="muted">{names.get(detail.relationship.from) ?? 'Unknown entity'} → {names.get(detail.relationship.to) ?? 'Unknown entity'}{#if detail.type_definition} · {detail.type_definition}{/if}</p>
      {/if}
    </div>
    <button class="link" onclick={onclose} aria-label="Close the inspector">Close</button>
  </header>
  <p class="status" role="status">{status}</p>
  {#if error}
    <p class="error" role="alert">{error} <button class="link" onclick={onretry}>retry</button></p>
  {:else if detail}
    <p class="row">
      <span class="badge {badge.tone}">{badge.text}</span>
      {#if (badge.tone === 'warn' || badge.tone === 'bad') && onregistry}
        <button class="link" onclick={onregistry}>Review relation types</button>
      {/if}
    </p>
    {#if isLegacy}
      <p class="muted legacy">Evidence not recorded — this edge was written before contributions; its creating provenance: {detail.relationship.provenance.source}{detail.relationship.provenance.session_id ? ` from ${detail.relationship.provenance.session_id}` : ''}.</p>
    {:else}
      <ul class="units" aria-label="Contributions">
        {#each detail.contributions as c, i (c.id + ':' + i)}
          {@const sid = c.provenance.session_id}
          <li>
            <div class="unit-head">
              <span class="chip">{c.basis}</span>
              {#if c.requested_type}<span class="muted">requested {c.requested_type}, recorded under {detail.relationship.type}</span>{/if}
              <span class="muted"> · {formatWhen(c.created_at)}</span>
              {#if c.provenance.source === 'distiller'}
                · distilled{#if sid} from {sid}{/if}
              {:else}
                · asserted by {c.provenance.agent_id || 'an agent'}{#if sid} in {sid}{/if}
              {/if}
              {#if sid && sessionKnown(sid) && onopenSession} <button class="link" onclick={() => onopenSession(sid)}>Open session</button>{/if}
            </div>
            {#if c.records?.length}
              <ul class="records" aria-label="Supporting records">
                {#each c.records as rec (rec.id)}
                  <li class="rec" class:historical={rec.status === 'superseded'}>
                    <span class="chip">{rec.kind}</span> {rec.content}
                    <span class="muted"> · confidence {rec.confidence.toFixed(2)}{#if rec.status === 'superseded'} · historical (superseded){/if}</span>
                  </li>
                {/each}
              </ul>
            {:else if c.record_ids.length}
              <p class="muted">{c.record_ids.length} supporting record{c.record_ids.length === 1 ? '' : 's'} (not hydrated)</p>
            {:else}
              <p class="muted">No supporting records — an agent's assertion.</p>
            {/if}
          </li>
        {/each}
      </ul>
      {#if detail.truncated}<p class="muted">More contributions exist — the first 20 shown.</p>{/if}
    {/if}
    <dl class="kv">
      <dt>Support</dt><dd>{detail.relationship.support} {detail.relationship.support === 1 ? 'session' : 'sessions'}</dd>
      <dt>Basis</dt><dd>{basisText}</dd>
      <dt>First</dt><dd>{formatWhen(detail.relationship.first_supported_at) || '—'}</dd>
      <dt>Last</dt><dd>{formatWhen(detail.relationship.last_supported_at) || '—'}</dd>
      <dt>Confidence</dt><dd title="A corroboration heuristic — never a probability">{detail.relationship.confidence.toFixed(2)}</dd>
    </dl>
  {/if}
</section>

<style>
  .inspector { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: .7rem .9rem; display: grid; gap: .5rem; background: var(--ds-color-surface); }
  .head { display: flex; justify-content: space-between; align-items: start; gap: .6rem; }
  h3 { margin: 0; font-size: 1rem; font-family: var(--ds-font-control); }
  .status { margin: 0; font-size: .8rem; color: var(--ds-color-muted); }
  .error { margin: 0; color: var(--ds-color-danger-text); font-size: .85rem; }
  .row { margin: 0; display: flex; gap: .6rem; align-items: center; flex-wrap: wrap; }
  .badge { font-size: .72rem; padding: .1rem .5rem; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); }
  .badge.ok { color: var(--ds-color-success-text); }
  .badge.warn { color: var(--ds-color-text); border-color: var(--ds-color-border-strong); }
  .badge.bad { color: var(--ds-color-danger-text); }
  .kv { margin: 0; display: grid; grid-template-columns: max-content 1fr; gap: .15rem .8rem; font-size: .84rem; }
  .kv dt { color: var(--ds-color-muted); }
  .kv dd { margin: 0; }
  .legacy { margin: 0; font-size: .84rem; }
  .units { list-style: none; margin: 0; padding: 0; display: grid; gap: .5rem; }
  .unit-head { font-size: .8rem; display: flex; flex-wrap: wrap; gap: .35rem; align-items: baseline; }
  .chip { font-size: .7rem; padding: .05rem .45rem; border-radius: var(--ds-radius-pill); border: 1px solid var(--ds-color-border); background: var(--ds-color-field); }
  .records { margin: .25rem 0 0; padding-left: 1rem; display: grid; gap: .2rem; font-size: .8rem; }
  .rec.historical { opacity: .8; }
  .link { background: none; border: none; color: var(--ds-color-accent-text); padding: 0; font: inherit; cursor: pointer; text-decoration: underline; font-size: .8rem; }
  .link:focus-visible { outline: 2px solid var(--ds-color-focus); outline-offset: 2px; border-radius: 3px; }
</style>
