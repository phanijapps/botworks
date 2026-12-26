<script lang="ts">
 import {startInteractive,interactiveFrame,closeInteractive,type ArtifactInteractiveSession,type ArtifactInteractiveInput} from '../../../shared/api/artifacts';
 import {RefreshCw} from '@lucide/svelte';
 let {id,revision,title}:{id:string;revision:string;title:string}=$props();
 let frame=$state(''),error=$state(''),busy=$state(false);
 let active=$state<ArtifactInteractiveSession | undefined>();
 let controller:AbortController|undefined;

 async function refresh(input?:ArtifactInteractiveInput){
  const session=active,owner=controller;if(!session||!owner||busy)return;
  busy=true;
  try{
   const blob=await interactiveFrame(session,input,owner.signal);
   if(owner.signal.aborted||active!==session)return;
   if(frame)URL.revokeObjectURL(frame);
   frame=URL.createObjectURL(blob);
  }catch(cause){if(!owner.signal.aborted)error=cause instanceof Error?cause.message:'Interactive preview unavailable.';}
  finally{if(active===session)busy=false;}
 }

 $effect(()=>{
  const owner=new AbortController();controller=owner;let session:ArtifactInteractiveSession|undefined;
  error='';frame='';busy=false;
  const width=window.innerWidth<=800?Math.max(320,Math.min(760,window.innerWidth-24)):960;
  void startInteractive(id,revision,width,600,owner.signal).then(result=>{
   session=result;
   if(owner.signal.aborted){void closeInteractive(result);return}
   active=result;void refresh();
  }).catch(cause=>{if(!owner.signal.aborted)error=cause instanceof Error?cause.message:'Interactive preview unavailable.'});
  const timer=setInterval(()=>{if(!document.hidden&&!error)void refresh()},1700);
  return()=>{clearInterval(timer);owner.abort();active=undefined;if(session)void closeInteractive(session);if(frame)URL.revokeObjectURL(frame)};
 });
 function coordinates(event:MouseEvent|WheelEvent){
  const image=(event.currentTarget as HTMLElement).querySelector('img')?.getBoundingClientRect();
  if(!image||!active)return {x:0,y:0};
  return {x:Math.max(0,Math.min(active.width,Math.round((event.clientX-image.left)*active.width/image.width))),y:Math.max(0,Math.min(active.height,Math.round((event.clientY-image.top)*active.height/image.height)))};
 }
 function pointer(event:MouseEvent){if(event.detail!==0)void refresh({kind:'click',...coordinates(event)})}
 function scroll(event:WheelEvent){event.preventDefault();void refresh({kind:'scroll',...coordinates(event),delta:Math.round(Math.max(-2000,Math.min(2000,event.deltaY)))})}
 function key(event:KeyboardEvent){
  if(event.ctrlKey||event.altKey||event.metaKey||event.key==='Tab'||event.key==='Escape')return;
  if(event.key.length===1){event.preventDefault();void refresh({kind:'text',text:event.key});}
  else if(['Enter','Backspace','Delete','ArrowUp','ArrowDown','ArrowLeft','ArrowRight','Home','End'].includes(event.key)){event.preventDefault();void refresh({kind:'key',key:event.key});}
 }
</script>
<div class="interactive">
 <div class="controls"><small>Isolated interactive preview · network disabled</small><button class="studio-btn" onclick={()=>refresh()} disabled={busy||!active}><RefreshCw size={14}/>Refresh</button></div>
 {#if error}<p role="alert">{error}</p>{:else if frame}<button class="canvas" aria-label={'Interact with '+title} onclick={pointer} onwheel={scroll} onkeydown={key}><img alt={title+' interactive view'} src={frame}/></button>{:else}<p role="status">Starting isolated preview…</p>{/if}
</div>
<style>
 .interactive{width:100%;display:grid;gap:10px;}
 .controls{display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;}
 .controls small,p{color:var(--ds-color-muted);}
 .canvas{border:1px solid var(--ds-color-border);padding:0;background:var(--ds-color-surface);cursor:pointer;display:block;width:100%;overflow:hidden;border-radius:var(--ds-radius-control);}
 img{display:block;width:100%;height:auto;}
</style>
