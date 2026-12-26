<script lang="ts">
 import {createShare,listShares,revokeShare,type ArtifactShare,type ArtifactShareReceipt} from '../../shared/api/artifacts';
 import {copyText} from '../../shared/clipboard';
 import {X,Link,Copy} from '@lucide/svelte';
 let {id,revision,onclose}:{id:string;revision:string;onclose:()=>void}=$props();
 let links=$state<ArtifactShare[]>([]),receipt=$state<ArtifactShareReceipt>(),hours=$state(24),error=$state(''),busy=$state(false),copied=$state(false);
 async function refresh(){try{links=await listShares(id)}catch{error='Could not load guest links. Use the local desktop.'}}
 $effect(()=>{id;void refresh()});
 async function create(){busy=true;error='';try{receipt=await createShare(id,revision,hours);copied=false;await refresh()}catch(cause){error=cause instanceof Error?cause.message:'Could not create guest link.'}finally{busy=false;}}
 async function revoke(link:ArtifactShare){busy=true;try{await revokeShare(id,link.id);if(receipt?.id===link.id)receipt=undefined;await refresh()}catch{error='Could not revoke guest link.'}finally{busy=false}}
</script>
<section class="sharing" aria-label="Guest links">
 <header><strong>Guest links</strong><button class="icon-button" onclick={onclose} aria-label="Close guest links"><X size={16}/></button></header>
 <p>Share this exact version. Anyone with the guest link can open the file until it expires or is revoked.</p>
 <label>Expires after <select bind:value={hours}><option value={1}>1 hour</option><option value={24}>24 hours</option><option value={168}>7 days</option></select></label>
 <button class="studio-btn" onclick={create} disabled={busy}><Link size={16}/>Create guest link</button>
 {#if receipt}<div class="receipt"><input readonly value={receipt.url} aria-label="Guest link"><button class="studio-btn" onclick={async()=>copied=await copyText(receipt!.url)}><Copy size={15}/>{copied?'Copied':'Copy link'}</button></div><small>Copy the link now. Its secret is not stored in the catalog.</small>{/if}
 {#each links as link(link.id)}<div class="grant"><span>Expires {new Date(link.expires_at).toLocaleString()}</span><button class="studio-btn" onclick={()=>revoke(link)} disabled={busy}>Revoke</button></div>{/each}
 {#if error}<p role="alert">{error}</p>{/if}
</section>
<style>
 .sharing{display:grid;gap:12px;padding:16px;border-bottom:1px solid var(--ds-color-border);background:var(--ds-color-surface);}
 header,.receipt,.grant{display:flex;gap:8px;align-items:center;justify-content:space-between;}
 p,small{font-size:var(--ds-font-caption);color:var(--ds-color-muted);}
 label{display:flex;align-items:center;gap:10px;}
 select,input{min-width:0;padding:7px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-field);color:inherit;}
 input{flex:1;}
 .grant{font-size:var(--ds-font-caption);}
</style>
