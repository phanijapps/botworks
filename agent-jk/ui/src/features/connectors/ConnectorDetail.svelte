<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { onMount } from 'svelte';
  import {
    ConnectorOperatorError, connectorOperator,
    type ConnectorAccount, type ConnectorSetupScope, type ConnectorSetupView,
  } from '../../shared/api/client';
  import { authorizationLabel, connectorError, loopbackAuthorizationURL, workerLabel, resumeStateLabel, resumeReason } from './connector-labels';
  import ConnectorSetupFields from './ConnectorSetupFields.svelte';
  import ConnectorLifecycle from './ConnectorLifecycle.svelte';
  import ConnectorActivation from './ConnectorActivation.svelte';
  import ConnectorAppAccounts from './ConnectorAppAccounts.svelte';
  import ConnectorAssociation from './ConnectorAssociation.svelte';
  import ConnectorPackageVersions from './ConnectorPackageVersions.svelte';

  let { scope, id, account, token, onrefresh, onunauthorized }: {
    scope: ConnectorSetupScope; id: string; label: string; account?: ConnectorAccount; token: string;
    onrefresh: () => void; onunauthorized: () => void;
  } = $props();

  let view = $state<ConnectorSetupView>();
  let busy = $state(false);
  let lifecycleBusy = $state(false);
  let activationBusy = $state(false);
  const working = $derived(busy || lifecycleBusy || activationBusy);
  let error = $state('');
  let fieldError = $state('');
  let status = $state('');
  let formKey = $state(0);
  let authorizationURL = $state('');
  let expiresAt = $state('');
  let callback = $state('');
  const lifetime = new AbortController();
  const pending = $derived(view?.oauth_pending_until ?? expiresAt);

  onMount(() => {
    void reload();
    return () => lifetime.abort();
  });

  function failed(cause: unknown) {
    if (lifetime.signal.aborted) return;
    error = connectorError(cause);
    fieldError = cause instanceof ConnectorOperatorError ? cause.path ?? '' : '';
    if (cause instanceof ConnectorOperatorError && cause.status === 401) onunauthorized();
  }

  async function reload(afterLifecycle = false, preserveDraft = false) {
    if (busy || lifecycleBusy && !afterLifecycle) return;
    busy = true;
    error = '';
    status = '';
    try {
      const next = await connectorOperator.setup(token, scope, id, lifetime.signal);
      if (lifetime.signal.aborted) return;
      view = next;
      if (!preserveDraft) formKey++;
    } catch (cause) {
      failed(cause);
    } finally {
      busy = false;
    }
  }

  async function update(task: () => Promise<ConnectorSetupView>, message: string) {
    if (working) return false;
    busy = true;
    error = '';
    fieldError = '';
    status = '';
    try {
      const result = await task();
      if (lifetime.signal.aborted) return false;
      view = result;
      status = message;
      onrefresh();
      return true;
    } catch (cause) {
      failed(cause);
      return false;
    } finally {
      busy = false;
    }
  }

  async function startOAuth() {
    if (working) return;
    busy = true;
    error = '';
    status = '';
    try {
      const result = await connectorOperator.startOAuth(token, id, lifetime.signal);
      if (lifetime.signal.aborted) return;
      const url = loopbackAuthorizationURL(result.authorization_url);
      if (!url) {
        error = 'The provider did not return a local authorization URL.';
        return;
      }
      authorizationURL = url;
      expiresAt = result.expires_at;
      if (view) view = { ...view, oauth_pending_until: result.expires_at };
    } catch (cause) {
      failed(cause);
    } finally {
      busy = false;
    }
  }

  async function completeOAuth(event: SubmitEvent) {
    event.preventDefault();
    if (working || !callback.trim()) return;
    const redirect = callback.trim();
    callback = '';
    if (await update(() => connectorOperator.completeOAuth(token, id, { redirect_url: redirect }, lifetime.signal), 'Account linked.')) {
      authorizationURL = '';
      expiresAt = '';
    }
  }

  async function oauth(action: 'refresh' | 'revoke') {
    if (await update(() => connectorOperator.oauth(token, id, action, lifetime.signal),
      action === 'refresh' ? 'Authorization refreshed.' : 'Authorization revoked.')) {
      authorizationURL = '';
      expiresAt = '';
      callback = '';
    }
  }

  async function changeStartupPolicy(automatic: boolean) {
    if (working || !account?.resume) return;
    activationBusy = true;
    error = '';
    try {
      await connectorOperator.setStartupPolicy(token, id, { revision: account.resume.revision, automatic_start: automatic }, lifetime.signal);
      onrefresh();
    } catch (cause) { failed(cause); }
    finally { activationBusy = false; }
  }

  async function retryStartup() {
    if (working || !account?.resume) return;
    activationBusy = true;
    error = '';
    try {
      await connectorOperator.retryStartup(token, id, account.resume.revision, lifetime.signal);
      onrefresh();
    } catch (cause) { failed(cause); }
    finally { activationBusy = false; }
  }

  function refreshAfterLifecycle() {
    authorizationURL = '';
    expiresAt = '';
    callback = '';
    onrefresh();
    void reload(true);
  }
</script>

<section class="detail" aria-label={scope === 'app' ? 'App setup' : 'Connection setup'} aria-busy={busy}>
  <h3>{scope === 'app' ? 'App settings' : 'Connection settings'}</h3>
  {#if account?.activation && !['starting', 'retry_wait', 'stopping'].includes(account.resume?.state ?? '')}
    <ConnectorActivation {account} {token} disabled={busy || lifecycleBusy}
      onbusy={(value) => activationBusy = value} onenabled={refreshAfterLifecycle} {onunauthorized} />
  {/if}
  {#if account?.resume && !account.retired}
    <section class="group" aria-label="Startup policy">
      <h4>Startup policy</h4>
      <p role="status">{resumeStateLabel[account.resume.state]} · {account.resume.desired_enabled ? 'Enabled preference' : 'Disabled preference'}</p>
      {#if account.resume.reason}<p class="muted">{resumeReason(account.resume.reason)}</p>{/if}
      {#if account.resume.next_retry_at}<p class="muted">Next retry {new Date(account.resume.next_retry_at).toLocaleTimeString()}.</p>{/if}
      <label class="startup-check"><input type="checkbox" checked={account.resume.automatic_start} disabled={working || account.app_paused} onchange={event => void changeStartupPolicy(event.currentTarget.checked)} /> Start automatically when {brand.name} opens</label>
      {#if account.resume.desired_enabled && !account.app_paused && ['attention_required','stopped','retry_wait'].includes(account.resume.state)}
        <div><button class="studio-btn" disabled={working} onclick={() => void retryStartup()}>Retry startup</button></div>
      {/if}
    </section>
  {/if}
  {#if account}
    <dl class="readiness">
      <div><dt>Worker</dt><dd>{workerLabel[account.worker_status]}</dd></div>
      <div><dt>Account authorization</dt><dd>{view ? authorizationLabel[view.authorization] : 'Unavailable'}</dd></div>
      <div><dt>Event source</dt><dd>{view ? view.event_source === 'unconfigured' ? 'Unconfigured' : 'Managed outside Settings' : 'Unavailable'}</dd></div>
    </dl>
  {/if}

  {#if !view && busy}<p class="muted" role="status">Loading connector setup…</p>{/if}
  {#if view}
    {#if view.steps.length}
      <ul class="plain-list muted">{#each view.steps as step (step.key)}<li>{step.label}{#if view.setup_presentation?.steps[step.key]}<p>{view.setup_presentation.steps[step.key].description}</p>{/if}</li>{/each}</ul>
    {/if}
    {#key formKey}
      <ConnectorSetupFields {view} {fieldError} busy={working}
        onsave={(values) => update(() => connectorOperator.save(token, scope, id, { values, revision: view!.revision }, lifetime.signal), 'Settings saved.')}
        onsecret={async (field, value) => {
          await update(() => connectorOperator.secret(token, scope, id, field, { value, revision: view!.revision }, lifetime.signal),
            value ? 'Secret saved.' : 'Secret cleared.');
        }} />
    {/key}
  {/if}

  {#if account?.oauth_supported && view}
    <section class="group" aria-label="Account linking">
      <h4>Account linking</h4>
      {#if view.account_id}<p>Provider account <strong>{view.account_id}</strong></p>{/if}
      {#if view.expires_at}<p class="muted">Authorization expires {new Date(view.expires_at).toLocaleString()}.</p>{/if}
      {#if view.requested_scopes.length}
        <p class="muted">Requested scopes: {view.requested_scopes.join(', ')}.</p>
        <p class="muted">Granted scopes: {view.granted_scopes.length ? view.granted_scopes.join(', ') : 'None'}.</p>
        {#if view.setup_presentation?.scope_purposes}<ul class="plain-list">{#each view.requested_scopes as requested (requested)}{#if view.setup_presentation.scope_purposes[requested]}<li>{requested} · {view.setup_presentation.scope_purposes[requested]}</li>{/if}{/each}</ul>{/if}
      {/if}
      {#if Object.keys(view.event_scope_requirements).length || Object.keys(view.job_scope_requirements).length}
        <ul class="plain-list">
          {#each Object.entries(view.event_scope_requirements) as [event, scopes] (event)}
            <li>{event} · {view.event_types.some((kind) => kind === event) ? 'Granted' : 'Inactive'} · {scopes.join(', ')}</li>
          {/each}
          {#each Object.entries(view.job_scope_requirements) as [job, scopes] (job)}
            <li>{job} · {view.job_kinds.some((kind) => kind === job) ? 'Granted' : 'Inactive'} · {scopes.join(', ')}</li>
          {/each}
        </ul>
      {/if}
      <div class="actions">
        <button class="studio-btn" disabled={working || !(view.oauth_start_allowed ?? account.enabled)} onclick={() => void startOAuth()}>
          {pending ? 'Start new authorization' : view.authorization === 'unlinked' ? 'Link account' : 'Reconnect account'}
        </button>
        {#if view.authorization === 'linked' || view.authorization === 'expired'}
          <button class="studio-btn" disabled={working || !(view.oauth_start_allowed ?? account.enabled)} onclick={() => void oauth('refresh')}>Refresh authorization</button>
          <button class="studio-btn" disabled={working} onclick={() => void oauth('revoke')}>Revoke authorization</button>
        {/if}
      </div>
      {#if pending && (view.oauth_start_allowed ?? account.enabled)}
        {#if authorizationURL}<p><a href={authorizationURL} target="_blank" rel="noopener noreferrer" class="authorize-link">Open provider authorization</a></p>{/if}
        <form onsubmit={completeOAuth} class="group">
          <p class="muted">Use the callback URL from the provider tab before {new Date(pending).toLocaleString()}.</p>
          <label>Callback URL<input type="password" bind:value={callback} autocomplete="off" spellcheck="false" required disabled={working} /></label>
          <div><button class="studio-btn primary" type="submit" disabled={busy}>Complete authorization</button></div>
        </form>
      {/if}
    </section>
  {/if}

  {#if account}
    <section class="group" aria-label="Routing and action grants">
      <h4>Routing and action grants</h4>
      {#if account.routes.length}
        <ul class="plain-list">
          {#each account.routes as route (route.id)}
            <li><strong>{route.id}</strong> · {route.agent} · {route.enabled ? 'Enabled' : 'Disabled'}<br />
              <span class="muted">{route.event_type} · {route.session_policy === 'per_sender' ? 'Session per sender' : 'Session per origin'}
                · {route.reply_mode === 'same_origin' ? 'Same-origin replies' : 'Replies off'}</span>
              {#if Object.keys(route.match).length}<br /><span class="muted">{Object.entries(route.match).map(([key, value]) => `${key} = ${value}`).join(', ')}</span>{/if}
            </li>
          {/each}
        </ul>
      {:else}<p class="muted">No configured routes.</p>{/if}
      {#if account.action_grants.length}
        <ul class="plain-list">
          {#each account.action_grants as grant (JSON.stringify(grant))}
            <li><strong>{grant.operation.name} v{grant.operation.version}</strong> · {grant.agent} · {grant.scope}
              <span class="muted"> · {grant.effective ? 'Eligible' : 'Inactive'}</span></li>
          {/each}
        </ul>
      {:else}<p class="muted">No configured action grants.</p>{/if}
    </section>
    <ConnectorAssociation id={account.id} {token} {onrefresh} />
    <ConnectorLifecycle {account} {token} setupBusy={busy || activationBusy} onbusy={(value) => lifecycleBusy = value} onapply={refreshAfterLifecycle} {onunauthorized} />
  {/if}

  {#if scope === 'app'}<ConnectorAppAccounts {id} {token} {onrefresh} {onunauthorized} /><ConnectorPackageVersions {id} {token} {onrefresh}/>{/if}

  {#if error}
    <p class="form-error" role="alert">{error}</p>
    <div><button class="studio-btn" disabled={working} onclick={() => void reload(false,true)}>Reload setup</button></div>
  {/if}
  {#if status}<p role="status">{status}</p>{/if}
</section>

<style>
  .startup-check { display: flex; align-items: center; gap: var(--ds-space-2); }
  .startup-check input { inline-size: 1rem; min-height: auto; }
  .detail, .group { display: grid; gap: var(--ds-space-3); min-inline-size: 0; overflow-wrap: anywhere; }
  .detail { padding-block-end: var(--ds-space-4); }
  .group { border-block-start: 1px solid var(--ds-color-border); padding-block-start: var(--ds-space-4); }
  h3 { font-size: var(--ds-font-control); font-weight: var(--ds-weight-semibold); }
  h4 { font-weight: var(--ds-weight-semibold); }
  .readiness { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: var(--ds-space-3); }
  .readiness dt { color: var(--ds-color-muted); }
  .readiness dd { margin: 0; }
  .actions { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); }
  .plain-list { display: grid; gap: var(--ds-space-2); padding-inline-start: var(--ds-space-4); }
  .authorize-link { text-decoration: underline; }
</style>
