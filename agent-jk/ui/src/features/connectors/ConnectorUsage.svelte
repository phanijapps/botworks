<script lang="ts">
  import { renderMarkdown } from '../../shared/markdown/render';
  import { codeCopy } from '../../shared/markdown/code-copy';
  import type { ConnectorInventory } from '../../shared/api/client';
  let { app }: { app: ConnectorInventory['apps'][number] } = $props();
  const fallbackActions = $derived([...new Set(app.connections.flatMap(account => [...(account.activation?.actions ?? []), ...account.action_grants.map(grant => grant.operation)].map(action => `${action.name} v${action.version}`)))]);
  const activeGrants = $derived(app.connections.flatMap(account => account.action_grants.map(grant => ({ account: account.id, ...grant }))).filter(grant => grant.effective));
  function actionHint(name: string, version: number) { return app.ux?.actions?.find(item => item.operation.name === name && item.operation.version === version); }
</script>

<section class="usage" aria-label="Usage guide">
  <h3>Usage guide</h3>
  {#if activeGrants.length}
    <h4>Available to your agents</h4>
    <ul class="grants">
      {#each activeGrants as grant (JSON.stringify(grant))}
        <li><strong>{grant.operation.name} v{grant.operation.version}</strong><span class="muted">{grant.agent} · {grant.account} · {grant.scope}</span></li>
      {/each}
    </ul>
    <p>Ask the assigned agent to use the connector in its chat. The agent can discover authorized actions with <code>karta help</code>.</p>
  {:else}
    <p class="muted">Enable the connector and assign an agent, or complete its account setup, to make its capabilities available.</p>

  {/if}
  {#if app.catalog?.actions.length}
    <h4>{app.catalog.source === 'reviewed_package' ? 'Declared actions' : 'Registered actions'}</h4>
    <ul class="grants">{#each app.catalog.actions as action (action.operation.name + ':' + action.operation.version)}
      {@const hint = actionHint(action.operation.name, action.operation.version)}
      <li><strong>{hint?.label ?? action.operation.name}</strong><span class="muted">{action.effect === 'write' ? 'External effect' : 'Read'} · {action.operation.name} v{action.operation.version}</span>
        {#if hint}<p>{hint.description}</p>{/if}
        {#if hint?.example}<p class="muted">Example prompt</p><code>{hint.example.prompt}</code>{/if}
      </li>{/each}</ul>
  {:else if fallbackActions.length}<h4>Declared actions</h4><ul class="grants">{#each fallbackActions as action (action)}<li>{action}</li>{/each}</ul>{/if}
  {#if app.catalog?.event_types.length}<h4>Incoming events</h4><ul class="grants">{#each app.catalog.event_types as event (event)}<li><strong>{app.ux?.events?.[event]?.label ?? event}</strong>{#if app.ux?.events?.[event]}<span>{app.ux.events[event].description}</span>{/if}</li>{/each}</ul>{/if}
  {#if app.documentation}
    {#if app.guide_status === 'legacy'}<p class="muted">Legacy package documentation</p>{/if}
    <div class="readme" use:codeCopy>{@html renderMarkdown(app.documentation)}</div>
  {:else}
    <p class="muted">{app.guide_status === 'changed' ? 'The installed README changed since review. Re-review the trusted package to restore its guide.' : app.guide_status === 'unavailable' ? 'The package guide is currently unavailable.' : 'This package has no README.md usage guide. Review the connector’s setup and declared capabilities, or consult the connector author.'}</p>
  {/if}
</section>

<style>
  .usage { display: grid; gap: var(--ds-space-3); min-inline-size: 0; overflow-wrap: anywhere; }
  h3 { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-semibold); }
  h4 { font-weight: var(--ds-weight-semibold); }
  .grants { list-style: none; padding: 0; display: grid; gap: var(--ds-space-2); }
  .grants li { display: grid; gap: 2px; padding-block: var(--ds-space-2); border-block-end: 1px solid var(--ds-color-border-subtle); }
  .readme { max-width: 72ch; padding-block-start: var(--ds-space-4); border-block-start: 1px solid var(--ds-color-border); line-height: 1.6; }
  .readme :global(p), .readme :global(ul), .readme :global(ol) { margin-block: .55rem; }
  .readme :global(ul), .readme :global(ol) { padding-inline-start: 1.5rem; }
  .readme :global(ul) { list-style: disc; }
  .readme :global(ol) { list-style: decimal; }
  .readme :global(h1), .readme :global(h2), .readme :global(h3), .readme :global(h4) { margin-block: 1.2rem .4rem; font-weight: var(--ds-weight-semibold); }
  .readme :global(h1) { font-size: 1.25rem; }
  .readme :global(h2) { font-size: 1.1rem; }
  .readme :global(pre) { overflow-x: auto; padding: var(--ds-space-3); background: var(--ds-color-surface); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); white-space: pre-wrap; }
  .readme :global(a) { text-decoration: underline; }
</style>
