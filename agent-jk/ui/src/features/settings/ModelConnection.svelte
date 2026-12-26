<script lang="ts">
  import { isConnectorOperatorOrigin } from '../../shared/api/connector-origin';
 const hostOperator = isConnectorOperatorOrigin(window.location.origin);
 import ChatGPTAuthorization from './ChatGPTAuthorization.svelte';
 import { chatGPTAccounts, type ChatGPTAccount } from '../../shared/api/client';
 import { CheckCircle2, Globe, HardDrive } from '@lucide/svelte';
  import { createProvider, listProviders, getModelCatalog, refreshProviderModels, updateProvider, type CredentialInput, type Model, type Provider } from '../../shared/api/client';
  let { onback, onchoose, onsettings, onboarding=false, onbusy }: { onback: () => void; onchoose: (model: string) => void; onsettings: () => void; onboarding?: boolean; onbusy?: (value:boolean)=>void } = $props();
  let locality = $state<'local' | 'cloud' | 'unknown'>('local');
  let name = $state('local-models');
  let url = $state('http://localhost:11434/v1');
  let key = $state('');
  let existing = $state<Provider[]>([]);
  let saved = $state<Provider>();
  let models = $state<Model[]>([]);
 let planSelected=$state(false);
 let unverified=$state<string[]>([]);
 let advanced=$state(false);
 let onlinePreset=$state('openai');
 function choosePreset(value:string){
   onlinePreset=value; saved=undefined;key='';
   name=value==='custom'?'online-models':value;
   url=value==='openai'?'https://api.openai.com/v1':value==='openrouter'?'https://openrouter.ai/api/v1':'';
   const configured=existing.find(provider=>provider.name===name && provider.base_url===url);
   if(configured) selectExisting(configured); else invalidate();
 }
 $effect(()=>onbusy?.(busy || chatGPTDialog));
 async function setModels(provider:string, list:Model[]) {
   if(!onboarding){models=list;model=models[0]?.id??'';return;}
   try { const catalog=await getModelCatalog(); const entries=catalog.models.filter(item=>item.provider===provider);
     const verified=new Set(entries.filter(item=>item.chat_capability==='chat').map(item=>item.id));
     const nonchat=new Set(entries.filter(item=>item.chat_capability==='non_chat').map(item=>item.id));
     models=list.filter(item=>!nonchat.has(item.id)).sort((a,b)=>Number(verified.has(b.id))-Number(verified.has(a.id)));
     unverified=models.filter(item=>!verified.has(item.id)).map(item=>item.id); model=models.find(item=>verified.has(item.id))?.id??'';
   } catch { models=[];model='';error='Could not verify available chat models. Retry the connection.'; }
 }
  let model = $state('');
  let busy = $state(false);
  let error = $state('');
  let unavailable = $state(false);
  let loading = $state(true);
 let chatGPTAvailable = $state(false);
 let chatGPTDialog = $state(false);
 async function accountConnected(account: ChatGPTAccount) {
 chatGPTDialog = false; await load();
 if (!account.enabled) { error = 'ChatGPT plan permission is needed. Enable it in Settings.'; return; }
 saved = existing.find(p => p.name === account.provider); if (!saved) { error='Could not load the account provider.';return; }
 selectExisting(saved); busy=true; try { const result=await refreshProviderModels(account.provider); if(result.ok){await setModels(account.provider,result.models);window.dispatchEvent(new Event('karta:models-refreshed'));}else error=result.message; } finally{busy=false;}
 }
  async function load() {
    loading = true;
    try { existing = await listProviders(); unavailable = false; if(onboarding&&existing.length===1&&!saved)selectExisting(existing[0]); }
    catch { unavailable = true; }
    finally { loading = false; }
  }
  $effect(() => { void load(); void chatGPTAccounts.status().then(s => {chatGPTAvailable=s.available;if(onboarding&&s.available&&!saved&&locality==='local'&&!models.length)planSelected=true;}).catch(() => {}); });
  function invalidate() { models = []; model = ''; error = ''; }
  function chooseLocality(value: 'local' | 'cloud') {
    planSelected=false; locality = value; name = value === 'local' ? 'local-models' : 'online-models';
    url = value === 'local' ? 'http://localhost:11434/v1' : ''; key = ''; saved = undefined; invalidate();
    if(onboarding&&value==='cloud')choosePreset('openai');
  }
  function selectExisting(provider: Provider) {
    planSelected=false; saved = provider; name = provider.name; url = provider.base_url; key = '';
    locality = provider.locality ?? 'unknown'; invalidate();
  }
  async function testConnection(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    invalidate();
    if (!saved || url.trim() !== saved.base_url) {
      let address: URL;
      try { address = new URL(url.trim()); }
      catch { error = 'Enter a valid service address.'; return; }
      if (!['http:', 'https:'].includes(address.protocol)) { error = 'Use an HTTP or HTTPS service address.'; return; }
      const host = address.hostname;
      if (locality === 'local' && host !== 'localhost' && host !== '[::1]' && !/^127(?:\.\d{1,3}){3}$/.test(host)) {
        error = 'For a service on another device, choose Online AI service.'; return;
      }
    }
    busy = true;
    try {
      const credential: CredentialInput | undefined = key ? { kind: 'keyring', key } : undefined;
      if (!saved) {
        const already = existing.find(provider => provider.name === name.trim());
        if (already) { error = 'A provider with this name already exists. Choose the existing provider or use another name.'; return; }
        const result = await createProvider(name.trim(), url.trim(), credential, locality);
        if (!result.ok) { error = result.message; await load(); return; }
        saved = result.provider;
        if (!saved) { await load(); saved = existing.find(provider => provider.name === name.trim()); }
        if (!saved) { error = 'Could not confirm the saved provider. Open provider settings and retry.'; return; }
        key = ''; window.dispatchEvent(new Event('karta:models-refreshed'));
      } else if (saved.origin === 'file' && (url.trim() !== saved.base_url || !!key)) {
        const result = await updateProvider(saved.name, { base_url: url.trim() !== saved.base_url ? url.trim() : undefined, locality: url.trim() !== saved.base_url ? locality : undefined, credential });
        if (!result.ok) { error = result.message; return; }
        saved = result.provider ?? { ...saved, base_url: url.trim(), locality }; key = '';
      }
      const result = await refreshProviderModels(saved.name);
      if (!result.ok) { error = result.message || 'Connection failed. Check the service address and credentials, then retry.'; return; }
      await setModels(saved.name,result.models);
      if (!models.length) error = 'Connected, but the service returned no models. Make a model available and retry.';
      window.dispatchEvent(new Event('karta:models-refreshed'));
    } finally { busy = false; }
  }
</script>
<section class="workspace-page model-connection" class:onboarding aria-label="Connect an AI model">
  <div class="connection-page">
    <header><h1>{onboarding?'Sign in with your Provider':'Connect an AI model'}</h1><p class="muted">Choose the service that will power your assistant. You can change this later in Settings.</p></header>
    {#if loading}<p role="status" class="muted">Loading providers…</p>{:else if unavailable}<p role="alert">Could not load providers.</p><button class="studio-btn" onclick={() => void load()}>Retry</button>{/if}
    {#if existing.length}
      <div class="existing"><h2>Already configured</h2>{#each existing as provider (provider.name)}<button type="button" class="studio-btn" disabled={busy} onclick={() => selectExisting(provider)}>{provider.name}</button>{/each}</div>
    {/if}
    {#if chatGPTAvailable&&!onboarding}<button class="studio-btn" disabled={busy} onclick={() => chatGPTDialog=true}>Continue with ChatGPT</button>{:else if !hostOperator}<p class="muted">Authorize ChatGPT from the host computer, then choose its available models here.</p>{/if}
    <form onsubmit={testConnection}>
      <fieldset disabled={busy || loading || unavailable} class="connection-options"><legend class="sr-only">Model location</legend>
        {#if onboarding && chatGPTAvailable}<label class="connection-choice"><input type="radio" name="location" checked={planSelected} onchange={()=>{planSelected=true;saved=undefined;invalidate()}}/><Globe size={20}/><span><strong>Sign in with ChatGPT</strong><small>Use your supported ChatGPT account.</small></span></label>{/if}
        <label class="connection-choice"><input type="radio" name="location" checked={!planSelected && locality === 'local'} onchange={() => chooseLocality('local')} /><HardDrive size={20} /><span><strong>On this device</strong><small>Connect to a local AI service such as Ollama.</small></span></label>
        <label class="connection-choice"><input type="radio" name="location" checked={!planSelected && locality === 'cloud'} onchange={() => chooseLocality('cloud')} /><Globe size={20} /><span><strong>Online AI service</strong><small>Connect to an OpenAI-compatible provider.</small></span></label>
      </fieldset>
      {#if onboarding && planSelected && !saved}{#if error}<p class="connection-error" role="alert">{error}</p>{/if}{:else}
      <fieldset class="connection-fields" disabled={busy || loading || unavailable}>
        {#if onboarding&&locality==='cloud'&&!saved}<label>AI service<select value={onlinePreset} onchange={event=>choosePreset(event.currentTarget.value)}><option value="openai">OpenAI API</option><option value="openrouter">OpenRouter</option><option value="custom">Other compatible service</option></select></label>{/if}
        {#if !onboarding||advanced}<label>Provider name<input value={name} oninput={(event) => { name = event.currentTarget.value; invalidate(); }} readonly={!!saved} required pattern={'[a-z0-9][a-z0-9-]{0,63}'} /></label>{/if}
        {#if !onboarding||advanced||locality==='unknown'||(locality==='cloud'&&onlinePreset==='custom')}<label>Service address<input type="url" value={url} oninput={(event) => { url = event.currentTarget.value; invalidate(); }} readonly={saved?.origin === 'config' || saved?.origin === 'account'} required placeholder="https://example.com/v1" /><small class="muted">{locality === 'local' ? 'Use the API address of the service running on this device.' : 'Your message content may be sent to this online service.'}</small></label>{/if}
        {#if onboarding}<button type="button" class="studio-btn" onclick={()=>advanced=!advanced}>{advanced?'Hide advanced settings':'Advanced connection settings'}</button>{/if}
        {#if locality !== 'local' && saved?.origin !== 'config' && saved?.origin !== 'account'}<label>API key<input type="password" value={key} oninput={(event) => { key = event.currentTarget.value; invalidate(); }} autocomplete="off" /><small class="muted">{saved ? 'Leave blank to retain the existing credential.' : 'If required, stored in your OS keyring.'}</small></label>{/if}
        {#if saved}<p class="muted caption">Provider saved. Retry the connection here, or edit its advanced settings.</p>{/if}
        {#if !onboarding||models.length}<div><button class="studio-btn" type="submit">{busy ? 'Connecting…' : saved ? 'Retry connection' : 'Connect and test'}</button></div>{/if}
        {#if error}<p class="connection-error" role="alert">{error}</p>{/if}
        {#if models.length}<p class="connection-success" role="status"><CheckCircle2 size={16} /> Connection successful · {models.length} available</p>
          <label>Model<select bind:value={model}>{#if onboarding}<option value="">Choose a chat model</option>{/if}{#each models as item (item.id)}<option value={item.id}>{item.display_name ?? item.id}{onboarding&&unverified.includes(item.id)?' · Unverified':''}</option>{/each}</select></label>
        {/if}
      </fieldset>{/if}
      <footer>{#if !onboarding}<button type="button" class="studio-btn" disabled={busy} onclick={onback}>Back to chat</button>{/if}<button type="button" class="studio-btn" disabled={busy} onclick={onsettings}>Advanced settings</button>{#if onboarding && planSelected && !saved}<button class="studio-btn primary" type="button" disabled={busy||loading} onclick={()=>chatGPTDialog=true}>Continue with ChatGPT</button>{:else if onboarding&&!models.length}<button class="studio-btn primary" type="submit" disabled={busy||loading||unavailable}>{busy?'Connecting…':'Connect and test'}</button>{:else}<button type="button" class="studio-btn primary" disabled={busy || !model || !saved} onclick={() => saved && onchoose(`${saved.name}/${model}`)}>{onboarding?'Continue':'Use this model'}</button>{/if}</footer>
    </form>
  </div>
{#if chatGPTDialog}<ChatGPTAuthorization onclose={() => chatGPTDialog=false} onconnected={a => void accountConnected(a)} />{/if}
</section>
<style>
  .model-connection { height: 100%; overflow: auto; padding: var(--ds-space-6); }
  .onboarding{height:auto;padding:0;overflow:visible}.onboarding .connection-page{max-width:100%;gap:var(--ds-space-3)}.onboarding h1{font-size:calc(32px * var(--ds-type-scale));letter-spacing:-.035em}.onboarding .connection-choice{min-height:64px;padding:var(--ds-space-3);gap:var(--ds-space-2)}.onboarding .connection-fields{border:0;padding:0;background:transparent}.onboarding footer .primary{background:var(--ds-color-brand-action);color:var(--ds-color-on-brand-action)}
  .onboarding .connection-choice>input{order:3}.onboarding .connection-choice>span{flex:1;min-width:0}.onboarding footer{margin-top:var(--ds-space-3)}
  .connection-page { max-width: 700px; margin-inline: auto; display: grid; gap: var(--ds-space-4); }
  h1 { font-size: var(--ds-font-dialog); font-weight: var(--ds-weight-heading); margin-bottom: var(--ds-space-1); }
  h2 { font-size: var(--ds-font-control); }
  .existing { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-2); }
  form, fieldset { display: grid; gap: var(--ds-space-3); min-width: 0; }
  fieldset { border: 0; padding: 0; margin: 0; }
  .connection-choice { display: flex; align-items: center; gap: var(--ds-space-3); padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); cursor: pointer; }
  .connection-choice > input[type="radio"] { width: 18px; height: 18px; min-height: 0; padding: 0; margin: 0; flex: none; accent-color: var(--ds-color-accent); }
  .connection-choice:has(input:checked) { border-color: var(--ds-color-accent-text); }
  .connection-choice span { display: grid; }
  .connection-choice small { color: var(--ds-color-muted); }
  .connection-fields { padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); border-radius: var(--ds-radius-control); }
  .connection-fields label { display: grid; gap: var(--ds-space-1); }
  .connection-fields input, .connection-fields select { width: 100%; min-width: 0; padding: var(--ds-space-2); background: var(--ds-color-field); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
  .connection-error { color: var(--ds-color-danger-text); overflow-wrap: anywhere; }
  .connection-success { color: var(--ds-color-success-text); display: flex; align-items: center; gap: var(--ds-space-2); }
  footer { display: flex; justify-content: flex-end; flex-wrap: wrap; gap: var(--ds-space-2); padding-top: var(--ds-space-3); border-top: 1px solid var(--ds-color-border); }
  footer button:first-child { margin-inline-end: auto; }
</style>
