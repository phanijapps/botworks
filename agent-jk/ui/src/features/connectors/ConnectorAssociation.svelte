<script lang="ts">
  import { onDestroy } from 'svelte';
  import { connectorOperator, listAgentsWithErrors, type ConnectorAssociationView, type ConnectorAssociationEdit, type ConnectorRouteDraft, type AgentEntry } from '../../shared/api/client';
  import { connectorError } from './connector-labels';
  let { id,token,onrefresh }: {id:string;token:string;onrefresh:()=>void}=$props();
  const lifetime=new AbortController();onDestroy(()=>lifetime.abort());
  let open=$state(false);let busy=$state(false);let view=$state<ConnectorAssociationView>();let draft=$state<ConnectorAssociationEdit>();let preview=$state<ConnectorAssociationEdit>();let agents=$state<AgentEntry[]>([]);let error=$state('');let message=$state('');
  const blockers:Record<string,string>={disable_connection_first:'Disable this connection before changing its assignment.',worker_stopping:'Wait for the worker to stop.',unsettled_work:'Settle pending or unknown work before changing this assignment.',managed_activation_selects_agent:'Choose the agent and scope when enabling this managed connector.',connection_retired:'This connection has been disconnected.',package_integrity_failed:'Review and restore the approved package before editing assignments.'};
  async function load(){busy=true;error='';try{view=await connectorOperator.association(token,id,lifetime.signal);draft={revision:view.revision,routes:$state.snapshot(view.routes),action_grants:$state.snapshot(view.action_grants)};preview=undefined;if(view.editable){const result=await listAgentsWithErrors();agents=result.agents.filter(a=>a.type==='ward');}}catch(cause){if(!lifetime.signal.aborted)error=connectorError(cause);}finally{busy=false;}}
  function addRoute(){if(!draft||!view?.catalog.event_types.length)return;draft.routes.push({id:crypto.randomUUID(),agent:agents.length===1?agents[0].name:'',enabled:false,event_type:view.catalog.event_types[0],match:{},session_policy:'per_origin',reply_mode:'none'});preview=undefined;}
  function addGrant(){if(!draft)return;const action=view?.catalog.actions.find(a=>a.effect==='read');if(action)draft.action_grants.push({operation:action.operation,agent:agents.length===1?agents[0].name:'',scope:'local'});preview=undefined;}
  function setMatch(route:ConnectorRouteDraft,key:string,value:string){if(value)route.match[key]=value;else delete route.match[key];preview=undefined;}
  async function review(event:SubmitEvent){event.preventDefault();if(!draft||busy)return;busy=true;error='';try{preview=await connectorOperator.previewAssociation(token,id,$state.snapshot(draft),lifetime.signal);}catch(cause){error=connectorError(cause);}finally{busy=false;}}
  async function apply(){if(!preview||busy)return;busy=true;error='';try{view=await connectorOperator.applyAssociation(token,id,$state.snapshot(preview),lifetime.signal);draft={revision:view.revision,routes:$state.snapshot(view.routes),action_grants:$state.snapshot(view.action_grants)};preview=undefined;message='Assignment saved. The connection remains stopped.';onrefresh();}catch(cause){error=connectorError(cause);preview=undefined;}finally{busy=false;}}
</script>
<section class="association" aria-label="Agent assignment editor">
  <button class="studio-btn" aria-expanded={open} onclick={()=>{open=!open;if(open&&!view)void load();}}>{open?'Hide assignment editor':'Edit agent assignment'}</button>
  {#if open}
    {#if view&&!view.editable}<p class="muted">{view.blockers.map(reason=>blockers[reason]??reason).join(' ')}</p><button class="studio-btn" disabled={busy} onclick={()=>void load()}>Check again</button>
    {:else if draft&&view}
      <form class="fields" onsubmit={review} oninput={()=>preview=undefined}>
        <h4>Incoming events</h4>
        {#each draft.routes as route,index (route.id)}<fieldset disabled={busy||!!preview}>
          <legend>Route {index+1}</legend>
          <label>Event<select bind:value={route.event_type} onchange={()=>{route.match={};route.session_policy='per_origin';route.reply_mode='none';}}>{#each view.catalog.event_types as event}<option value={event}>{event}</option>{/each}</select></label>
          <label>Entry agent<select bind:value={route.agent} required><option value="">Select agent</option>{#each agents as agent(agent.name)}<option value={agent.name}>{agent.display_name||agent.name}</option>{/each}</select></label>
          {#each route.event_type==='message.received'?['scope_id','conversation_id','thread_id','sender_id']:['scope_id','resource_kind'] as key}
            <label>{key.replaceAll('_',' ')}<input value={route.match[key]??''} oninput={e=>setMatch(route,key,e.currentTarget.value)} maxlength="256" /></label>
          {/each}
          <p class="muted">Empty source fields match any value for that field.</p>
          <label>Session policy<select bind:value={route.session_policy}><option value="per_origin">Per origin</option>{#if route.event_type==='message.received'}<option value="per_sender">Per sender</option>{/if}</select></label>
          <label>Reply permission<select bind:value={route.reply_mode}><option value="none">None</option>{#if route.event_type==='message.received'&&view.catalog.job_kinds.includes('reply')}<option value="same_origin">Reply to original thread</option>{/if}</select></label>
          <label class="check"><input type="checkbox" bind:checked={route.enabled}/> Enable this route</label>
          <button type="button" class="studio-btn" onclick={()=>draft?.routes.splice(index,1)}>Remove route</button>
        </fieldset>{/each}
        <button type="button" class="studio-btn" disabled={busy||!!preview||!view.catalog.event_types.length} onclick={addRoute}>Add route</button>
        <h4>Agent action grants</h4>
        {#each draft.action_grants as grant,index}<fieldset disabled={busy||!!preview}><legend>Grant {index+1}</legend>
          <label>Read action<select value={grant.operation.name+'@'+grant.operation.version} onchange={e=>{const choice=view?.catalog.actions.find(a=>a.operation.name+'@'+a.operation.version===e.currentTarget.value);if(choice)grant.operation=choice.operation;}}>{#each view.catalog.actions.filter(a=>a.effect==='read') as action(action.operation.name+':'+action.operation.version)}<option value={action.operation.name+'@'+action.operation.version}>{action.operation.name} v{action.operation.version}</option>{/each}</select></label>
          <label>Calling agent<select bind:value={grant.agent} required><option value="">Choose agent</option>{#each agents as agent(agent.name)}<option value={agent.name}>{agent.display_name||agent.name}</option>{/each}</select></label>
          <label>Resource scope<input bind:value={grant.scope} required maxlength="128"/></label>
          <button type="button" class="studio-btn" onclick={()=>draft?.action_grants.splice(index,1)}>Remove grant</button>
        </fieldset>{/each}
        <button type="button" class="studio-btn" disabled={busy||!!preview||!view.catalog.job_kinds.includes('action')} onclick={addGrant}>Add read-action grant</button>
        {#if preview}<section class="confirm" aria-label="Review assignment"><h4>Confirm assignment</h4><p>{preview.routes.length} routes · {preview.action_grants.length} action grants. New authority applies on the next approved worker launch.</p><div class="actions"><button class="studio-btn" type="button" onclick={()=>preview=undefined}>Edit</button><button class="studio-btn primary" type="button" disabled={busy} onclick={()=>void apply()}>Confirm assignment</button></div></section>{:else}<button class="studio-btn primary" type="submit" disabled={busy}>Review assignment</button>{/if}
      </form>
    {:else if busy}<p role="status" class="muted">Loading assignment…</p>{/if}
    {#if error}<p role="alert" class="form-error">{error}</p><button class="studio-btn" type="button" disabled={busy} onclick={()=>void load()}>Reload assignment</button>{/if}
    {#if message}<p role="status">{message}</p>{/if}
  {/if}
</section>
<style>
.association,.fields,fieldset,.confirm{display:grid;gap:var(--ds-space-3);min-width:0}.association{padding-block:var(--ds-space-3)}.association>button,.fields>button,fieldset>button{justify-self:start}fieldset{border:1px solid var(--ds-color-border);padding:var(--ds-space-3);border-radius:var(--ds-radius-control)}legend,h4{font-weight:var(--ds-weight-semibold)}.check,.actions{display:flex;align-items:center;gap:var(--ds-space-2);flex-wrap:wrap}.check input{width:auto;min-height:0}
</style>
