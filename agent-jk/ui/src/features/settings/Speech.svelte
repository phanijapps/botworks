<script lang="ts">
  import { onMount, onDestroy } from 'svelte';
  import { Volume2, Square, Plus } from '@lucide/svelte';
  import { getSpeechStatus, setSpeechDefault, registerSpeechProfile, type SpeechStatus, type SpeechProfileRegistration } from '../../shared/api/client';
  import { speechPlayer } from '../../shared/speech-player.svelte';
  let status = $state<SpeechStatus>();
  let loading = $state(true);
  let error = $state('');
  let notice = $state('');
  let busy = $state(false);
  let profileId = $state('');
  let voiceId = $state('');
  let speed = $state(1);
  let adding = $state(false);
  let previewSelection = $state('');
  let engine = $state<SpeechProfileRegistration['engine']>('sherpa-onnx');
  let name = $state('');
  let id = $state('');
  let model = $state('');
  let version = $state('');
  let directory = $state('');
  let endpoint = $state('');
  let voices = $state('0:Default voice');
  const profile = $derived(status?.profiles.find(p => p.id === profileId));
  const selection = $derived({profile_id:profileId,voice_id:voiceId,speed});
  const selectionKey = $derived(JSON.stringify(selection));
  const canActivate = $derived(JSON.stringify(status?.selected) === selectionKey || (previewSelection===selectionKey && speechPlayer.key==='speech-preview' && speechPlayer.state==='finished'));
  function preview(){previewSelection=selectionKey;void speechPlayer.preview(selection);}
  const previewing = $derived(speechPlayer.key === 'speech-preview' && ['preparing','playing','paused'].includes(speechPlayer.state));
  function applyStatus(value:SpeechStatus) {
    status=value;
    profileId=value.selected?.profile_id ?? value.profiles[0]?.id ?? '';
    voiceId=value.selected?.voice_id ?? value.profiles.find(p=>p.id===profileId)?.voices[0]?.id ?? '';
    speed=value.selected?.speed ?? 1;
  }
  async function refresh() {
    loading=true;error='';
    try{applyStatus(await getSpeechStatus());}
    catch(cause){error=cause instanceof Error?cause.message:'Speech service unavailable.';}
    finally{loading=false;}
  }
  onMount(()=>{void refresh();});
  onDestroy(()=>{if(speechPlayer.key==='speech-preview')speechPlayer.stop();});
  function chooseProfile(value:string) {
    profileId=value;
    voiceId=status?.profiles.find(p=>p.id===value)?.voices[0]?.id ?? '';
  }
  async function save() {
    busy=true;error='';notice='';
    try{applyStatus(await setSpeechDefault(selection));notice='Default voice updated.';}
    catch(cause){error=cause instanceof Error?cause.message:'Could not select voice.';}
    finally{busy=false;}
  }
  async function register() {
    busy=true;error='';notice='';
    const list=voices.split('\n').map(line=>{const colon=line.indexOf(':');return {id:(colon<0?line:line.slice(0,colon)).trim(),name:(colon<0?line:line.slice(colon+1)).trim()};}).filter(v=>v.id&&v.name);
    try{
      const result=await registerSpeechProfile({id,name,engine,model,version,voices:list,...(engine==='local-http'?{endpoint}:{directory})});
      applyStatus(result);chooseProfile(id);adding=false;notice='Profile registered. Preview and use as default.';
    }catch(cause){error=cause instanceof Error?cause.message:'Could not register profile.';}
    finally{busy=false;}
  }
</script>

<div class="speech-settings">
  {#if loading}<p role="status">Loading local voices…</p>{:else if status}
    <section class="speech-section" aria-label="Default speech profile">
      <h3>Default speech profile</h3>
      {#if status.profiles.length}
        <label>Engine and model
          <select value={profileId} onchange={event=>chooseProfile(event.currentTarget.value)}>
            {#each status.profiles as p (p.id)}<option value={p.id}>{p.name} · {p.version} · {p.engine}{p.ready?'':' (unavailable)'}</option>{/each}
          </select>
        </label>
        <label>Voice
          <select bind:value={voiceId}>{#each profile?.voices ?? [] as voice (voice.id)}<option value={voice.id}>{voice.name}</option>{/each}</select>
        </label>
        <label>Speed
          <select bind:value={speed}>{#each [0.75,1,1.25,1.5,2] as rate}<option value={rate}>{rate}×</option>{/each}</select>
        </label>
        {#if !canActivate}<p class="muted">Preview the selected voice before applying it.</p>{/if}
        <div class="speech-buttons">
          {#if previewing}<button class="studio-btn" onclick={speechPlayer.stop}><Square size={16}/> Stop preview</button>{:else}<button class="studio-btn" disabled={!profile?.ready || !voiceId} onclick={preview}><Volume2 size={16}/> Preview voice</button>{/if}
          <button class="studio-btn primary" disabled={!profile?.ready || !voiceId || busy || !canActivate} onclick={()=>void save()}>Use as default</button>
        </div>
        {#if speechPlayer.key==='speech-preview'}<p role="status">{speechPlayer.error || (speechPlayer.state==='preparing'?'Preparing preview…':speechPlayer.state==='playing'?'Playing preview':speechPlayer.state==='finished'?'Preview complete':'')}</p>{/if}
      {:else}<p class="muted">No local speech model is registered. Add an installed model to start reading messages aloud.</p>{/if}
    </section>
    <section class="speech-section" aria-label="Installed speech profiles">
      <div class="heading"><h3>Installed profiles</h3><button class="studio-btn" onclick={()=>adding=!adding}><Plus size={15}/> {adding?'Cancel':'Add profile'}</button></div>
      {#each status.profiles as p (p.id)}<div class="profile-row"><div><strong>{p.name}</strong><p class="muted">{p.engine} · {p.model} · {p.version}</p></div><span>{status.selected?.profile_id===p.id?'Default':p.ready?'Ready':'Unavailable'}</span></div>{/each}
      {#if adding}
        <form onsubmit={event=>{event.preventDefault();void register();}}>
          <label>Engine<select bind:value={engine}><option value="sherpa-onnx">Sherpa-ONNX · Kokoro</option><option value="piper">Piper · VITS ONNX</option><option value="local-http">Local HTTP speech server</option></select></label>
          <label>Profile ID<input required pattern="[a-zA-Z0-9_-]+" bind:value={id} placeholder="kokoro-v2" /></label>
          <label>Display name<input required bind:value={name} placeholder="Kokoro" /></label>
          <label>Model<input required bind:value={model} placeholder="Kokoro-82M" /></label>
          <label>Version<input required bind:value={version} placeholder="v1.1-int8" /></label>
          {#if engine==='local-http'}<label>Loopback speech endpoint<input type="url" required bind:value={endpoint} placeholder="http://127.0.0.1:8880/v1/audio/speech" /></label>
          {:else}<label>Local model directory<input required bind:value={directory} placeholder="kokoro-int8-multi-lang-v1_1" /></label><p class="muted">Place the model files under <code>~/.zbot/models/speech/models/</code> before registering.</p>{/if}
          <label>Voices (one ID:name per line)<textarea rows="3" required bind:value={voices}></textarea></label>
          <button class="studio-btn primary" type="submit" disabled={busy}>Register profile</button>
        </form>
      {/if}
    </section>
  {/if}
  {#if error}<p class="error" role="alert">{error}</p>{/if}
  {#if notice}<p role="status">{notice}</p>{/if}
  {#if !loading && !status}<button class="studio-btn" onclick={()=>void refresh()}>Retry</button>{/if}
</div>
<style>
  .speech-settings,.speech-section,form { display:grid;gap:16px;min-width:0; }
  .speech-section { padding-block:12px;border-bottom:1px solid var(--ds-color-border); }
  h3 { font-size:var(--ds-font-control);font-weight:650; }
  label { display:grid;gap:5px;font-size:var(--ds-font-nav);min-width:0; }
  input,select,textarea { width:100%;min-width:0;min-height:36px;padding:8px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-field);color:var(--ds-color-text);font:inherit; }
  .speech-buttons,.heading,.profile-row { display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap; }
  .profile-row { padding:8px 0; }
  .profile-row p { font-size:var(--ds-font-caption);overflow-wrap:anywhere; }
  .error { color:var(--ds-color-danger-text);overflow-wrap:anywhere; }
</style>
