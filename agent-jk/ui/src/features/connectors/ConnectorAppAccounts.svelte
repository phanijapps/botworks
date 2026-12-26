<script lang="ts">
  import { onDestroy } from 'svelte';
  import { connectorOperator, type ConnectorAppAssociation } from '../../shared/api/client';
  import { connectorError } from './connector-labels';
  import ConnectorLifecycle from './ConnectorLifecycle.svelte';
  let { id, token, onrefresh, onunauthorized }: { id: string; token: string; onrefresh: () => void; onunauthorized: () => void } = $props();
  let expanded = $state(false);
  let data = $state<ConnectorAppAssociation>();
  let newId = $state(''); let launch = $state(''); let expected = $state(''); let busy = $state(false); let lifecycleBusy = $state(false); let error = $state(''); let status = $state('');
  const lifetime = new AbortController(); onDestroy(()=>lifetime.abort());
  async function load() { busy=true;error='';try{data=await connectorOperator.appAssociation(token,id,lifetime.signal);if(!data.launches.some(item=>item.id===launch&&!item.detached))launch=data.launches.find(item=>!item.detached)?.id??'';}catch(cause){if(!lifetime.signal.aborted)error=connectorError(cause);}finally{busy=false;} }
  async function add(event: SubmitEvent) { event.preventDefault();if(!data?.editable||busy||lifecycleBusy)return;busy=true;error='';status='';try{data=await connectorOperator.createConnection(token,id,{revision:data.revision,connection_id:newId.trim(),launch_id:launch,...(data.oauth_supported?{provider_account_id:expected.trim()}: {})},lifetime.signal);newId='';expected='';status='Account registered. Complete setup and approve its worker before enabling.';onrefresh();}catch(cause){error=connectorError(cause);}finally{busy=false;} }
  function changed(){onrefresh();void load();}
</script>
<section class="accounts" aria-label="App accounts and maintenance">
  <h4>Accounts and maintenance</h4>
  <button class="studio-btn" aria-expanded={expanded} onclick={()=>{expanded=!expanded;if(expanded&&!data)void load();}}> {expanded ? 'Hide account management' : 'Manage accounts and launches'}</button>
  {#if expanded}
    {#if data}
      {#if data.editable}<form class="field-group" onsubmit={add}>
        <h4>Add account</h4>
        <label>Connection ID<input bind:value={newId} required maxlength="128" pattern={'[A-Za-z0-9][A-Za-z0-9._\\-]{0,127}'} disabled={busy||lifecycleBusy}/></label>
        <label>Worker launch<select bind:value={launch} required disabled={busy||lifecycleBusy}>{#each data.launches.filter(item=>!item.detached) as item(item.id)}<option value={item.id}>{item.id}{item.approved?' · Approved':' · Approval required'}</option>{/each}</select></label>
        {#if data.oauth_supported}<label>Expected provider account ID<input bind:value={expected} required maxlength="256" disabled={busy||lifecycleBusy}/></label>{/if}
        <p class="muted">Registration creates a stopped account. Provider linking and worker approval follow their own setup steps.</p>
        <button class="studio-btn primary" type="submit" disabled={busy||lifecycleBusy||!launch}>Add account</button>
      </form>{:else}<p class="muted">{data.blockers.includes('single_managed_connection') ? 'This local package uses its single managed connection.' : 'Account creation is unavailable in the present app state.'}</p>{/if}
      {#if !data.retired}<ConnectorLifecycle target={{id,scope:'app',options:data.paused?['enable','remove_app']:['disable','remove_app'],latest_operation_id:data.latest_operation_id}} {token} setupBusy={busy||lifecycleBusy} onbusy={(v)=>lifecycleBusy=v} onapply={changed} {onunauthorized}/>{/if}
      {#each data.launches as item(item.id)}<div class="launch"><strong>{item.id}</strong><span class="muted">{item.detached?'Unregistered':item.approved?'Approved launch':'Approval required'}</span>
        {#if !item.detached || item.latest_operation_id}<ConnectorLifecycle target={{id:item.id,scope:'launch',options:item.detached?[]:['uninstall'],latest_operation_id:item.latest_operation_id}} {token} setupBusy={busy||lifecycleBusy} onbusy={(v)=>lifecycleBusy=v} onapply={changed} {onunauthorized}/>{/if}
      </div>{/each}
    {:else if busy}<p role="status" class="muted">Loading account management…</p>{/if}
    {#if error}<p role="alert" class="form-error">{error}</p><button class="studio-btn" disabled={busy} onclick={()=>void load()}>Refresh</button>{/if}
    {#if status}<p role="status">{status}</p>{/if}
  {/if}
</section>
<style>
.accounts,.field-group,.launch{display:grid;gap:var(--ds-space-3);min-width:0}.accounts{padding-top:var(--ds-space-4);border-top:1px solid var(--ds-color-border)}.accounts>button,.field-group>button{justify-self:start}.launch{padding-block:var(--ds-space-3);border-top:1px solid var(--ds-color-border)}h4{font-weight:var(--ds-weight-semibold)}
</style>
