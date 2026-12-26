<script lang="ts">
 import {staticDocument} from '../../../shared/artifacts/static-document';
 import {readArtifactText} from '../../../shared/api/artifacts';
 let {id,revision,title}:{id:string;revision:string;title:string}=$props();
 let document=$state(''),error=$state('');
 $effect(()=>{
  const controller=new AbortController();
  document='';error='';
  void readArtifactText(id,revision,controller.signal).then(raw=>{
   if(controller.signal.aborted)return;
   document=staticDocument(raw);
  }).catch(cause=>{if(!controller.signal.aborted)error=cause instanceof Error?cause.message:'Preview unavailable.'});
  return()=>controller.abort();
 });
</script>
{#if error}<p role="alert">{error} Download the original to view it.</p>{:else if document}<iframe {title} sandbox="" srcdoc={document}></iframe>{:else}<p role="status">Preparing preview…</p>{/if}
<style>
 iframe{width:100%;height:100%;min-height:320px;border:0;background:var(--ds-color-surface);}
 p{color:var(--ds-color-muted);}
</style>
