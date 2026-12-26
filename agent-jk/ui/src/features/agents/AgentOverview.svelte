<script lang="ts">
  import type { AgentConfigurationTarget } from './agent-form-rules';
  import { untrack } from 'svelte';
  import { ChevronRight, FileText, AlertTriangle, CalendarClock } from '@lucide/svelte';
  import { getAgent, getSessionState, listSchedules, syncChatMessages, connectorOperator, waitForConnectorDesktopSession, type AgentDetail, type AgentEntry, type Schedule, type SessionView, type AgentSurface } from '../../shared/api/client';
  import type { Sessions } from '../../entities/session/session.svelte';
  import { resultTitle } from '../../shared/ui/surface/result-output';
  import ResultActions from '../../shared/ui/surface/ResultActions.svelte';

  let { agent, sessions, onopenSession, onconfigure, onconnectors, onskills, onmemory }: {
    agent: AgentEntry; sessions: Sessions; onopenSession: (id: string) => void; onconfigure: (section: AgentConfigurationTarget) => void; onconnectors: (id?: string) => void; onskills: () => void; onmemory: () => void;
  } = $props();
  const chats = $derived(sessions.sessions.filter(s => s.agent === agent.name && s.type === 'research'));
  const active = $derived(chats.filter(s => s.run === 'running'));
  const attention = $derived(chats.filter(s => s.run !== 'running' && ['waiting', 'failed', 'partial'].includes(s.status)));
  let detail = $state<AgentDetail>();
  let schedules = $state<Schedule[]>([]);
  type Output = { session: string; surface: AgentSurface; id: string; at: string };
  let outputs = $state<Output[]>([]);
  const overviewKey = $derived(chats.slice(0, 3).map(chat => `${chat.id}:${chat.run || chat.status}:${chat.updated_at}`).join('|'));
  let plans = $state<Record<string, { complete: number; total: number; current?: string }>>({});
  let assigned = $state<{ id: string; label: string; attention: boolean }[] | undefined>();
  $effect(() => {
    const name = agent.name;
    const controller = new AbortController();
    assigned = undefined;
    void waitForConnectorDesktopSession().then(async approved => {
      if (!approved || controller.signal.aborted) return;
      const inventory = await connectorOperator.inventory('', controller.signal);
      if (controller.signal.aborted) return;
      assigned = inventory.apps.flatMap(app => {
        const connections = app.connections.filter(connection => connection.routes.some(route => route.agent === name) || connection.action_grants.some(grant => grant.agent === name));
        return connections.length ? [{ id: app.id, label: app.label, attention: connections.some(connection => connection.resume?.state === 'attention_required' || connection.authorization === 'reconnect_required' || connection.authorization === 'expired') }] : [];
      });
    }).catch(() => {});
    return () => controller.abort();
  });
  const connectorAttention = $derived(assigned?.filter(item => item.attention) ?? []);
  let loading = $state(true);
  let failure = $state(false);
  $effect(() => {
    const name = agent.name;
    overviewKey;
    const recent = untrack(() => chats.slice(0, 3));
    const running = untrack(() => [...active]);
    let alive = true;
    detail = undefined; schedules = []; outputs = []; plans = {}; loading = true; failure = false;
    void Promise.allSettled([
      getAgent(name).then(r => { if (alive && r.ok) detail = r.data; else if (alive) failure = true; }),
      listSchedules().then(r => { if (alive && r.ok) schedules = r.data.filter(s => s.agent === name && s.next_fire).sort((a, b) => (a.next_fire ?? '').localeCompare(b.next_fire ?? '')); else if (alive) failure = true; }),
      Promise.all(recent.map(async chat => {
        let cursor = 0;
        let results: Output[] = [];
        while (alive) {
          const page = await syncChatMessages(cursor, 200, chat.id);
          results = [...results, ...page.messages.flatMap(m => m.surface ? [{ session: chat.id, surface: m.surface, id: m.id, at: m.created_at }] : [])].slice(-5);
          if (!page.truncated || page.nextCursor <= cursor) break;
          cursor = page.nextCursor;
        }
        return results;
      })).then(rows => { if (alive) outputs = rows.flat().sort((a, b) => b.at.localeCompare(a.at)).slice(0, 5); }),
      Promise.all(running.map(async chat => {
        const state = await getSessionState(chat.id);
        const plan = state?.goal_plan;
        return plan ? [chat.id, { complete: plan.steps.filter(s => s.status === 'completed').length, total: plan.steps.length, current: plan.steps.find(s => s.status === 'running')?.task }] as const : undefined;
      })).then(rows => { if (alive) plans = Object.fromEntries(rows.filter(row => !!row)); }),
    ]).then(results => { if (alive) { loading = false; failure ||= results.some(result => result.status === 'rejected'); } });
    return () => { alive = false; };
  });
  function title(chat: SessionView) { return chat.title || 'New chat'; }
</script>
<div class="overview">
  <div>
    <section>
      <h3>Current activity <span>{active.length} active</span></h3>
      {#each active as chat (chat.id)}
        <div class="activity">
          <div class="row-head"><span class="working-dot"></span><strong>{title(chat)}</strong><button class="studio-btn" onclick={() => onopenSession(chat.id)}>Open chat <ChevronRight size={14} /></button></div>
          {#if plans[chat.id]}
            {#if plans[chat.id].current}<p>{plans[chat.id].current}</p>{/if}
            <progress value={plans[chat.id].complete} max={plans[chat.id].total} aria-label="Plan completion"></progress>
            <small>{plans[chat.id].complete} of {plans[chat.id].total} steps complete</small>
          {:else}<small>Working</small>{/if}
        </div>
      {:else}<p class="muted">No active conversations.</p>{/each}
    </section>
    <section>
      <h3>Recent outputs <span>{outputs.length}</span></h3>
      {#each outputs as output (output.id)}
        <div class="output-row"><FileText size={17} /><div><strong>{resultTitle(output.surface)}</strong><small>{chats.find(s => s.id === output.session)?.title || 'Conversation'}</small><ResultActions surface={output.surface} compact /></div><button class="icon-button" aria-label={`Open conversation for ${resultTitle(output.surface)}`} onclick={() => onopenSession(output.session)}><ChevronRight size={16} /></button></div>
      {:else}<p class="muted">{loading ? 'Loading results…' : 'No saved results in the recent conversations.'}</p>{/each}
    </section>
    {#if attention.length || connectorAttention.length}
      <section><h3>Needs attention <span>{attention.length + connectorAttention.length}</span></h3>
        {#each connectorAttention as connector (connector.id)}<div class="output-row"><AlertTriangle size={17} /><div><strong>{connector.label}</strong><small>Connector requires attention</small></div><button class="studio-btn" onclick={() => onconnectors(connector.id)}>Review</button></div>{/each}
        {#each attention as chat (chat.id)}<div class="output-row"><AlertTriangle size={17} /><div><strong>{title(chat)}</strong><small>{chat.status}</small></div><button class="studio-btn" onclick={() => onopenSession(chat.id)}>Review</button></div>{/each}
      </section>
    {/if}
  </div>
  <div>
    <section><h3>Capabilities</h3><div class="capabilities">
      {#each [
        { label: 'Workspace', value: agent.ward || 'Unassigned', action: () => onconfigure('workspace') },
        { label: 'Model', value: agent.model || 'Workspace default', action: () => onconfigure('model') },
        { label: 'Skills', value: detail ? detail.skills ? 'Enabled' : 'Disabled' : 'Loading…', action: onskills },
        { label: 'Memory', value: detail ? detail.alaya_enabled !== false ? 'Enabled' : 'Disabled' : 'Loading…', action: () => onconfigure('memory') },
        { label: 'Generative UI', value: detail ? detail.generative_ui ? 'Enabled' : 'Disabled' : 'Loading…', action: () => onconfigure('responses') },
        { label: 'Instructions', value: 'View authored prompt', action: () => onconfigure('instructions') },
      ] as capability (capability.label)}
        <button class="capability" onclick={capability.action}><span><strong>{capability.label}</strong><small>{capability.value}</small></span><ChevronRight size={16} /></button>
      {/each}
      <button class="capability" onclick={() => onconnectors()}><span><strong>Connectors</strong><small>{assigned ? `${assigned.length} assigned${connectorAttention.length ? ` · ${connectorAttention.length} need attention` : ''}` : 'Manage connections'}</small></span><ChevronRight size={16} /></button>
    </div><button class="studio-btn browse-memory" onclick={onmemory}>Browse memory</button></section>
    <section><h3>Upcoming schedules</h3>
      {#each schedules as schedule (schedule.name)}
        <div class="output-row"><CalendarClock size={17} /><div><strong>{schedule.name}</strong><small>{schedule.next_fire ? new Date(schedule.next_fire).toLocaleString() : 'Unavailable'}</small></div></div>
      {:else}<p class="muted">{loading ? 'Loading schedules…' : 'No upcoming schedules.'}</p>{/each}
    </section>
  </div>
  {#if failure}<p class="muted" role="status">Some overview information could not be loaded.</p>{/if}
</div>
<style>
  .browse-memory { margin-top: var(--ds-space-2); }
  .overview { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(0, 1fr); gap: var(--ds-space-8); font-size: var(--ds-font-nav); }
  h3 { display: flex; align-items: baseline; justify-content: space-between; gap: var(--ds-space-2); font-size: var(--ds-font-control); font-weight: var(--ds-weight-semibold); margin-block: 0 var(--ds-space-3); }
  h3 span, small { font-size: var(--ds-font-caption); color: var(--ds-color-muted); font-weight: 400; }
  section { margin-block: var(--ds-space-3) var(--ds-space-6); min-width: 0; }
  .activity, .capabilities { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); overflow: hidden; }
  .activity { padding: var(--ds-space-3); }
  .row-head { display: flex; align-items: center; gap: var(--ds-space-2); margin-bottom: var(--ds-space-2); }
  .row-head button { margin-inline-start: auto; }
  .working-dot { width: 8px; height: 8px; border-radius: 50%; flex: none; background: var(--ds-color-success); }
  progress { display: block; width: 100%; height: 4px; margin-block: var(--ds-space-2); accent-color: var(--ds-color-success); }
  .output-row { display: flex; align-items: center; gap: var(--ds-space-3); padding-block: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .output-row > div { flex: 1; min-width: 0; display: grid; }
  .output-row :global(svg) { color: var(--ds-color-accent-text); flex: none; }
  .capability { width: 100%; display: flex; justify-content: space-between; text-align: start; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .capability:hover { background: var(--ds-color-hover); }
  .capability:last-child { border-bottom: 0; }
  .capability span { display: grid; min-width: 0; overflow-wrap: anywhere; }
  @media (max-width: 700px) { .overview { grid-template-columns: minmax(0, 1fr); gap: 0; } }
</style>
