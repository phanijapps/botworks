<script lang="ts">
  import { onDestroy } from 'svelte';
  import { connectorOperator, type ConnectorVersions, type ConnectorPackageReview } from '../../shared/api/client';
  import { connectorError } from './connector-labels';
  let {id,token,onrefresh}:{id:string;token:string;onrefresh:()=>void}=$props();
  let open=$state(false);let busy=$state(false);let data=$state<ConnectorVersions>();let rollback=$state<ConnectorPackageReview>();let removal=$state<string>();let error=$state('');let status=$state('');const lifetime=new AbortController();onDestroy(()=>lifetime.abort());
  async function load(){busy=true;error='';try{data=await connectorOperator.versions(token,id,lifetime.signal);}catch(cause){if(!lifetime.signal.aborted)error=connectorError(cause);}finally{busy=false;}}
  async function review(revision:string){if(!data?.can_replace||busy)return;busy=true;error='';try{rollback=await connectorOperator.reviewVersion(token,id,revision,data.revision,lifetime.signal);}catch(cause){error=connectorError(cause);}finally{busy=false;}}
  async function restore(){if(!rollback||!data?.current_revision||busy)return;busy=true;error='';try{await connectorOperator.installPackage(token,rollback,lifetime.signal,undefined,data.current_revision);rollback=undefined;status='Previous version restored. Enable the connector when ready.';onrefresh();await load();}catch(cause){error=connectorError(cause);}finally{busy=false;}}
  async function remove(){if(!removal||!data||busy)return;busy=true;error='';try{data=await connectorOperator.removeVersion(token,id,removal,data.revision,lifetime.signal);removal=undefined;status='Inactive package copy removed.';}catch(cause){error=connectorError(cause);}finally{busy=false;}}
</script>
<section class="versions" aria-label="Package versions">
  <h4>Package versions</h4>
  <button class="studio-btn" aria-expanded={open} onclick={()=>{open=!open;if(open)void load();}}>{open?'Hide versions':'Manage versions'}</button>
  {#if open}
    {#if data}
      {#if data.current_revision}<p>Current revision <code>{data.current_revision}</code></p><p class="muted">To update, review a new Git or ZIP package with the same connector ID. Compatible managed packages must be stopped and drained.</p>{:else}<p class="muted">No managed package revision is available.</p>{/if}
      {#if !data.can_replace}<p class="muted">Replacement unavailable: {data.blockers.map(b=>b.replaceAll('_',' ')).join(', ')}.</p>{/if}
      {#each data.retained as version(version.source.revision)}<div class="version-row"><div><strong>Retained version</strong><p><code>{version.source.revision}</code></p></div><div class="actions"><button class="studio-btn" disabled={busy||!data.can_replace||!version.available||!!rollback||!!removal} onclick={()=>void review(version.source.revision)}>Review rollback</button><button class="studio-btn" disabled={busy||!!rollback||!!removal} onclick={()=>removal=version.source.revision}>Remove copy…</button></div></div>{:else}<p class="muted">No previous approved versions retained.</p>{/each}
      {#if rollback}<section class="review" aria-label="Confirm rollback"><h4>Review rollback to {rollback.version}</h4><p>{rollback.label} · <code>{rollback.commit}</code></p><p>Restore this integrity-checked package and keep the connector stopped. The current compatible version will be retained.</p><div class="actions"><button class="studio-btn" disabled={busy} onclick={()=>rollback=undefined}>Cancel</button><button class="studio-btn primary" disabled={busy} onclick={()=>void restore()}>Restore version</button></div></section>{/if}
      {#if removal}<section class="review" aria-label="Confirm inactive version removal"><h4>Remove inactive package copy?</h4><code>{removal}</code><p>This deletes the retained daemon-owned package files. It does not delete the original source or conversation records.</p><div class="actions"><button class="studio-btn" disabled={busy} onclick={()=>removal=undefined}>Cancel</button><button class="studio-btn danger" disabled={busy} onclick={()=>void remove()}>Confirm removal</button></div></section>{/if}
    {:else if busy}<p role="status" class="muted">Loading package versions…</p>{/if}
    {#if error}<p class="form-error" role="alert">{error}</p><button class="studio-btn" disabled={busy} onclick={()=>void load()}>Refresh versions</button>{/if}
    {#if status}<p role="status">{status}</p>{/if}
  {/if}
</section>
<style>
.versions,.review,.version-row{display:grid;gap:var(--ds-space-3);min-width:0;overflow-wrap:anywhere}.versions{padding-block:var(--ds-space-4);border-top:1px solid var(--ds-color-border)}.versions>button{justify-self:start}h4,strong{font-weight:var(--ds-weight-semibold)}.version-row{padding-block:var(--ds-space-3);border-bottom:1px solid var(--ds-color-border)}.actions{display:flex;flex-wrap:wrap;gap:var(--ds-space-2)}.review{padding:var(--ds-space-3);border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control)}
</style>
