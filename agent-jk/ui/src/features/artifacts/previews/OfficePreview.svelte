<script lang="ts">
 import {officePreview} from '../../../shared/api/artifacts';
 let {id,revision,title}:{id:string;revision:string;title:string}=$props();
 let url=$state(''),error=$state('');
 $effect(()=>{
  const controller=new AbortController();
  let owned='';
  url='';error='';
  void officePreview(id,revision,controller.signal).then(blob=>{
   if(controller.signal.aborted)return;
   owned=URL.createObjectURL(blob);url=owned;
  }).catch(cause=>{if(!controller.signal.aborted)error=cause instanceof Error?cause.message:'Preview unavailable.'});
  return()=>{controller.abort();if(owned)URL.revokeObjectURL(owned)};
 });
</script>
{#if error}<p role="alert">{error}</p>{:else if url}<iframe title={title+' PDF preview'} sandbox="" src={url}></iframe>{:else}<p role="status">Preparing Office preview…</p>{/if}
<style>
 iframe{width:100%;height:100%;min-height:430px;border:0;background:var(--ds-color-surface);}
 p{color:var(--ds-color-muted);}
</style>
