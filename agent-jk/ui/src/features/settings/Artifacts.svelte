<script lang="ts">
 import { artifactCatalog as catalog } from '../../entities/artifact/catalog.svelte';
 import type { ArtifactSettings } from '../../shared/api/artifacts';
 let busy=$state(false),error=$state(''),address=$state('127.0.0.1:8799'),baseURL=$state('http://127.0.0.1:8799');
 let savedAddress:string|undefined, savedBase:string|undefined;
 $effect(()=>{if(catalog.policy){const nextAddress=catalog.policy.share_address||'127.0.0.1:8799',nextBase=catalog.policy.share_base_url||'http://127.0.0.1:8799';if(savedAddress!==nextAddress||savedBase!==nextBase){address=nextAddress;baseURL=nextBase;savedAddress=nextAddress;savedBase=nextBase}}});
 $effect(()=>{void catalog.refresh()});
 async function change(key:keyof ArtifactSettings,value:boolean){
   if(!catalog.policy)return;
   busy=true;error='';
   try{await catalog.configure({...catalog.policy,[key]:value,...(key==='external_sharing'&&value?{share_address:address,share_base_url:baseURL}:{})});}catch(cause){error=cause instanceof Error?cause.message:'Could not update settings.';}finally{busy=false;}
 }
</script>
{#if catalog.policy}
 <div class="settings-list">
  <label><span><strong>Enable Artifacts</strong><small>Allow agents to publish files and open published artifacts. Turning this off preserves all saved files.</small></span><input type="checkbox" checked={catalog.policy.enabled} disabled={busy} onchange={e=>change('enabled',e.currentTarget.checked)}/></label>
  <label><span><strong>Rich previews</strong><small>{catalog.policy.office_available?'Show visual artifact cards and generate isolated PDF previews for Word, Excel and PowerPoint.':'Show visual artifact cards and static HTML/SVG previews. Install the local Office runtime for document conversion.'}</small></span><input type="checkbox" checked={catalog.policy.rich_previews} disabled={busy||!catalog.enabled} onchange={e=>change('rich_previews',e.currentTarget.checked)}/></label>
  <label><span><strong>Interactive HTML</strong><small>{catalog.policy.interactive_available?'Run HTML interactions in a separate network-disabled browser.':'Isolated browser runtime unavailable.'}</small></span><input type="checkbox" disabled={busy||!catalog.enabled||!catalog.policy.interactive_available} checked={catalog.policy.interactive_html} onchange={e=>change('interactive_html',e.currentTarget.checked)}/></label>
  <label><span><strong>External sharing</strong><small>Issue revision-scoped, expiring guest links through a dedicated listener.</small></span><input type="checkbox" disabled={busy||!catalog.enabled} checked={catalog.policy.external_sharing} onchange={e=>change('external_sharing',e.currentTarget.checked)}/></label>
  <div class="ingress"><label>Guest listener <input aria-label="Guest listener" type="text" bind:value={address} disabled={busy||!catalog.enabled||catalog.policy.external_sharing}/></label><label>Guest base URL <input aria-label="Guest base URL" type="url" bind:value={baseURL} disabled={busy||!catalog.enabled||catalog.policy.external_sharing}/></label><small>For internet access, configure an HTTPS reverse proxy that forwards only the guest listener. The default is a local-only link. Disable sharing before changing its address.</small></div>
 </div>
{:else}<p>{catalog.error||'Loading artifact settings…'}</p>{/if}
{#if error}<p role="alert">{error}</p>{/if}
<style>
 .settings-list{display:grid;gap:12px;}label{display:flex;align-items:center;justify-content:space-between;gap:20px;padding:12px 0;border-bottom:1px solid var(--ds-color-border);}span{display:grid;gap:4px;}small{color:var(--ds-color-muted);}input[type=checkbox]{width:20px;height:20px;flex:none;accent-color:var(--ds-color-accent);}
.ingress{display:grid;gap:8px;padding:12px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);}.ingress label{padding:4px 0;border:0;flex-wrap:wrap}.ingress input{width:min(100%,320px);min-height:34px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);padding:6px;background:var(--ds-color-field);color:inherit;}
</style>
