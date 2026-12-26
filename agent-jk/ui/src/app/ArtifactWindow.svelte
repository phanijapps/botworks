<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import ArtifactViewer from '../features/artifacts/ArtifactViewer.svelte';
  import { createAppearance } from './appearance.svelte';
  import { fromDocument } from './preferences.svelte';
  import { getUiPreferences } from '../shared/api/client';
  import { artifactReference, artifactViewer } from '../shared/api/artifacts';
  import { closeNativeArtifact, type ArtifactReference } from '../shared/platform/desktop';
  let { token='' }: {token?:string}=$props();
  let reference=$state<ArtifactReference|undefined>(artifactReference(location.pathname));
  let returningSession='';
  const nativeToken=untrack(()=>token);
  const channel=nativeToken?new BroadcastChannel('botworks-artifact:'+nativeToken):undefined;
  if(channel){
    channel.onmessage=event=>{
      const returned=event.data?.returnedArtifact;
      if(returned && reference && returned.id===reference.id && returned.revision===reference.revision && returned.sessionId===returningSession){closeNativeArtifact(nativeToken,true);return;}
      const next=event.data;
      if(typeof next?.id!=='string'||typeof next?.revision!=='string'||!next.id)return;
      if(reference?.id===next.id && reference?.revision===next.revision)return;
      returningSession='';
      reference={id:next.id,revision:next.revision};
      history.replaceState(null,'',artifactViewer(next.id,next.revision||undefined)+location.hash);
    };
    channel.postMessage('ready');
  }
  onDestroy(()=>channel?.close());
  const appearance=createAppearance();
  $effect(()=>{let alive=true;void getUiPreferences().then(doc=>{if(alive&&doc)appearance.restore(fromDocument(doc).appearance);}).catch(()=>{});return()=>{alive=false;};});
  function close(){if(token)closeNativeArtifact(token);else location.assign('/artifacts');}
  function source(session:string){
    if(token&&reference){returningSession=session;channel?.postMessage({returnArtifact:{...reference,sessionId:session}});}
    else location.assign(session==='default'?'/':'/research/'+encodeURIComponent(session));
  }
</script>
{#if reference}
  <ArtifactViewer id={reference.id} initialRevision={reference.revision} native={!!token} onclose={close} onsession={source}/>
{:else}
  <p role="status">Opening artifact…</p>
{/if}
