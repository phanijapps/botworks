<script lang="ts">
  import { tick, untrack, type Snippet } from 'svelte';
  import { ArrowRight, Check, ChevronDown, Files, MessageSquare, Search, ClipboardList, Layout, Folder, Lock } from '@lucide/svelte';
  import { getAgent } from '../../shared/api/client';
  import { putOnboarding, installOnboardingSkills, type OnboardingState, type OnboardingCollection } from '../../shared/api/onboarding';
  import { createPersonalAssistant, type PersonalProfile } from './assistant-setup';
  let { initial, provider, onclose, onfinished }: {
    initial:OnboardingState;
    provider:Snippet<[(model:string)=>void,(busy:boolean)=>void]>;
    onclose:()=>void;
    onfinished:(progress:OnboardingState)=>void|Promise<void>;
  } = $props();
  const seed = untrack(()=>initial);
  let progress = $state<OnboardingState>(seed);
  let model = $state(seed.status === 'in_progress' ? seed.model || '' : '');
  let step = $state(seed.status==='in_progress' && seed.model ? 1 : 0);
  let profile = $state<PersonalProfile>({assistant:seed.status==='in_progress'&&seed.agent ? seed.agent.replaceAll('-',' ') : 'My Assistant',person:'',role:'',interests:'',preferences:''});
  let busy = $state(false), providerBusy = $state(false), error = $state(''), installNotice = $state('');
  let selected = $state(seed.collections.filter(pack=>pack.recommended).flatMap(pack=>pack.skills.map(skill=>skill.name)));
  let expanded = $state<string[]>([]);
  let heading=$state<HTMLElement>();
  const stages = ['Connect your AI','Make it yours','Choose skills','Start working'];
  const glyphs = {files:Files,message:MessageSquare,search:Search,plan:ClipboardList,design:Layout,folder:Folder};
  const total = $derived(progress.collections.flatMap(pack=>pack.skills).length);
  const allSelected = $derived(selected.length === total);
  const pendingAgent = $derived(progress.status==='in_progress' && !!progress.agent && !!progress.operation_id);
  let readyToResume = $state(false);
  $effect(()=>{
    const name = progress.status==='in_progress' ? progress.agent : undefined;
    if (!name) return;
    let alive=true;
    void getAgent(name).then(result=>{if(alive && result.ok && result.data.type==='ward' && result.data.ward===name) readyToResume=true;});
    return ()=>{alive=false;};
  });
  async function goto(value:number){
    step=value;error='';await tick();heading?.focus();
  }
  async function chooseModel(value:string){
    busy=true;error='';
    try{
      progress=await putOnboarding({revision:progress.revision,status:'in_progress',model:value});
      model=value;readyToResume=false;await goto(1);
    }catch(cause){error=cause instanceof Error?cause.message:'Could not save connection.';}
    finally{busy=false;}
  }
  async function skip(){
    if(busy||providerBusy)return;
    if(!progress.operator){onclose();return;}
    busy=true;error='';
    try{progress=await putOnboarding({revision:progress.revision,status:'skipped'});onclose();}
    catch(cause){error=cause instanceof Error?cause.message:'Could not skip setup.';}
    finally{busy=false;}
  }
  async function resetPending(){
    busy=true;error='';
    try{
      progress=await putOnboarding({revision:progress.revision,status:'in_progress',reset_pending:true});
      readyToResume=false;model='';await goto(0);
    }catch(cause){error=cause instanceof Error?cause.message:'Could not restart setup.';}
    finally{busy=false;}
  }
  function count(pack:OnboardingCollection){return pack.skills.filter(skill=>selected.includes(skill.name)).length;}
  function togglePack(pack:OnboardingCollection){
    const names=pack.skills.map(skill=>skill.name);
    selected=count(pack)===names.length ? selected.filter(name=>!names.includes(name)) : [...new Set([...selected,...names])];
  }
  function toggleSkill(name:string){selected=selected.includes(name)?selected.filter(item=>item!==name):[...selected,name];}
  function toggleExpand(name:string){expanded=expanded.includes(name)?expanded.filter(item=>item!==name):[...expanded,name];}
  function toggleAll(){selected=allSelected?progress.collections.filter(pack=>pack.recommended).flatMap(pack=>pack.skills.map(skill=>skill.name)):progress.collections.flatMap(pack=>pack.skills.map(skill=>skill.name));}
  async function complete(skipFailed=false){
    if(busy)return;
    busy=true;error='';installNotice='';
    try{
      if(!skipFailed){
        const result=await installOnboardingSkills(selected);
        const failed=result.results.filter(item=>item.status==='failed');
        if(failed.length){installNotice=failed.length+' selected skills could not be installed. Retry or continue with the available skills.';return;}
      }
      const agent=await createPersonalAssistant(progress,model,profile,value=>progress=value);
      progress=await putOnboarding({revision:progress.revision,status:'completed',model,agent:agent.name,operation_id:progress.operation_id,fingerprint:progress.fingerprint});
      await onfinished(progress);
    }catch(cause){error=cause instanceof Error?cause.message:'Could not create assistant.';}
    finally{busy=false;}
  }
  async function resumeAssistant(){
    if(!progress.agent||!progress.model||!progress.operation_id)return;
    busy=true;error='';
    try{
      progress=await putOnboarding({revision:progress.revision,status:'completed',model:progress.model,agent:progress.agent,operation_id:progress.operation_id,fingerprint:progress.fingerprint});
      await onfinished(progress);
    }catch(cause){error=cause instanceof Error?cause.message:'Could not resume assistant.';}
    finally{busy=false;}
  }
</script>
<section class="onboarding" aria-label="Set up your assistant">
  <aside class="steps">
    <h2>Get started</h2>
    <nav aria-label="Setup progress">
      {#each stages as title,i}
        <button type="button" class:active={step===i} class:done={step>i} aria-current={step===i?'step':undefined}
          disabled={busy||providerBusy||i>step||i===step||pendingAgent} onclick={()=>void goto(i)}>
          <span class="number">{#if step>i}<Check size={15}/>{:else}{i+1}{/if}</span>{title}
        </button>
      {/each}
    </nav>
    <div class="local-note"><Lock size={16}/><span>Built around your local workspace. Your model connection is yours to choose.</span></div>
  </aside>
  <div class="setup-main">
    <header class="setup-top"><div class="mobile-progress"><span>Step {step+1} of 4</span><div>{#each stages as _,i}<span class:active={i<=step}></span>{/each}</div></div>
      <button class="studio-btn" type="button" disabled={busy||providerBusy} onclick={()=>void skip()}>Skip setup</button></header>
    <div class="content">
      {#if !progress.operator}
        <div class="body"><h1>Set up from your host computer</h1><p class="muted">Open Botworks on the computer running the daemon to connect an AI service and create your assistant.</p></div>
      {:else if readyToResume}
        <div class="body"><h1>Finish your assistant</h1><p class="muted">Your assistant was already created. Open its conversation to continue.</p><button class="studio-btn primary" disabled={busy} onclick={()=>void resumeAssistant()}>Start working <ArrowRight size={16}/></button></div>
      {:else if step===0}
        <div class="body provider-body">{@render provider(value=>void chooseModel(value), value=>providerBusy=value)}</div>
      {:else if step===1}
        <div class="body">
          <h1 bind:this={heading} tabindex="-1">Make it yours</h1><p class="muted intro">Give your assistant a name and tell it a little about how you work. You can edit this anytime.</p>
          <div class="person-preview"><span class="avatar">{profile.assistant.trim()[0]?.toUpperCase()||'A'}</span><div><strong>{profile.assistant||'My Assistant'}</strong><small>Personal assistant · {model}</small></div></div>
          <div class="profile-grid">
            <label class="full">What should we call your assistant?<input bind:value={profile.assistant} maxlength="60" disabled={pendingAgent} placeholder="My Assistant"/></label>
            <label>Your preferred name (optional)<input bind:value={profile.person} maxlength="120" placeholder="Alex"/></label>
            <label>Your role (optional)<input bind:value={profile.role} maxlength="240" placeholder="Product manager"/></label>
            <label class="full">What are you interested in? (optional)<input bind:value={profile.interests} maxlength="500" placeholder="Product design, research, finance…"/></label>
            <label class="full">How do you like to work? (optional)<textarea bind:value={profile.preferences} maxlength="1000" placeholder="Short summaries, clear action items, practical examples…"></textarea></label>
          </div>
          <p class="notice"><Lock size={16}/>Saved in your local assistant configuration. An online AI provider may receive these preferences when you use the assistant.</p>
        </div>
      {:else}
        <div class="body skills-body">
          <h1 bind:this={heading} tabindex="-1">Give your assistant skills</h1><p class="muted intro">Choose useful collections for {profile.assistant}. Explore individual skills to tailor the starter pack.</p>
          <div class="pack-layout"><div>
            <div class="pack-toolbar"><strong>{selected.length} of {total} selected</strong><button type="button" class="studio-btn" disabled={busy} onclick={toggleAll}>{allSelected?'Use recommended':'Select all'}</button></div>
            <div class="packs">
              {#each progress.collections as pack (pack.name)}
                {@const Icon=glyphs[pack.icon as keyof typeof glyphs]||Folder}
                <section class="pack">
                  <div class="pack-row">
                    <input type="checkbox" aria-label={'Select '+pack.name} checked={count(pack)===pack.skills.length} indeterminate={count(pack)>0&&count(pack)<pack.skills.length} disabled={busy} onchange={()=>togglePack(pack)}/>
                    <span class="pack-icon"><Icon size={19}/></span>
                    <button class="pack-name" type="button" disabled={busy} onclick={()=>togglePack(pack)}><strong>{pack.name}</strong><small>{pack.description}</small></button>
                    <span class="pack-count">{count(pack)}/{pack.skills.length}</span>
                    <button type="button" class="expand" aria-label={'Show '+pack.name+' skills'} aria-expanded={expanded.includes(pack.name)} onclick={()=>toggleExpand(pack.name)}><ChevronDown size={16}/></button>
                  </div>
                  {#if expanded.includes(pack.name)}<div class="skill-rows">
                    {#each pack.skills as skill (skill.name)}<label class="skill-row"><input type="checkbox" checked={selected.includes(skill.name)} disabled={busy} onchange={()=>toggleSkill(skill.name)}/><span><strong>{skill.label}</strong><small>{skill.description}{skill.installed?' · Already installed':''}{skill.runtime_note?' · '+skill.runtime_note:''}</small></span></label>{/each}
                  </div>{/if}
                </section>
              {/each}
            </div>
          </div><aside class="summary"><h2>Your starter pack</h2><div class="summary-num">{selected.length}</div><small>skills selected</small><hr/><p><Check size={16}/>Bundled locally with Botworks</p><p><Check size={16}/>Existing skills are preserved</p><p><Check size={16}/>Manage anytime in Settings</p><hr/><small>Some skills may need a local runtime or explicit online access when first used.</small></aside></div>
        </div>
      {/if}
      {#if error}<p class="error" role="alert">{error} {#if pendingAgent}<button class="studio-btn" type="button" disabled={busy} onclick={()=>void resetPending()}>Start setup over</button>{/if}</p>{/if}
      {#if installNotice}<p class="error" role="status">{installNotice} <button class="studio-btn" onclick={()=>void complete(true)} disabled={busy}>Continue with available skills</button></p>{/if}
    </div>
    {#if progress.operator&&!readyToResume&&step>0}<footer><button type="button" class="studio-btn" disabled={busy||pendingAgent} onclick={()=>void goto(step-1)}>Back</button>
      <div class="footer-actions">{#if step===2}<small>{selected.length} selected</small>{/if}<button type="button" class="studio-btn primary" disabled={busy||!profile.assistant.trim()} onclick={()=>step===1?void goto(2):void complete()}>{busy?'Creating assistant…':step===1?'Continue':'Create my assistant'} <ArrowRight size={17}/></button></div></footer>{/if}
  </div>
</section>
<style>
  .onboarding{flex:1;min-height:0;display:grid;grid-template-columns:235px minmax(0,1fr);background:var(--ds-color-background);color:var(--ds-color-text);overflow:hidden;}
  .steps{background:var(--ds-color-index-background);color:var(--ds-color-index-text);border-inline-end:1px solid var(--ds-color-index-border);padding:34px 15px 24px;display:flex;flex-direction:column;gap:18px;}
  .steps h2{font-size:var(--ds-font-dialog);font-weight:650;padding-inline-start:12px;letter-spacing:-.02em;}
  .steps nav{display:grid;gap:4px}.steps nav button{display:flex;align-items:center;gap:11px;text-align:start;padding:11px 12px;min-height:52px;border-radius:var(--ds-radius-control);color:var(--ds-color-index-text);font-size:var(--ds-font-control);}
  .steps nav button.active{background:var(--ds-color-index-selected);font-weight:650;opacity:1;}
  .steps nav button:not(.active):enabled:hover{background:var(--ds-color-index-hover);}
  .number{height:25px;width:25px;border-radius:50%;border:1px solid var(--ds-color-index-border);display:grid;place-items:center;font-size:var(--ds-font-caption);flex:none;}
  .active .number{background:var(--ds-color-rail-background);color:var(--ds-color-navigation-text);border-color:var(--ds-color-rail-background);}
  .done .number{color:var(--ds-color-index-success);}
  .local-note{display:flex;gap:9px;padding:15px 11px 0;margin-top:auto;border-top:1px solid var(--ds-color-index-border);color:var(--ds-color-index-muted);font-size:var(--ds-font-caption);}
  .setup-main{min-width:0;min-height:0;display:flex;flex-direction:column;}
  .setup-top{display:flex;justify-content:flex-end;padding:8px 20px;flex:none;}
  .content{flex:1;min-height:0;overflow:auto;min-width:0;}
  .body{max-width:850px;margin-inline:auto;padding:20px 36px 24px;}
  .body h1{font-size:calc(32px * var(--ds-type-scale));font-weight:680;letter-spacing:-.035em;line-height:1.2;margin:0;}
  .intro{margin-top:8px;margin-bottom:25px;max-width:65ch;line-height:1.55;}
  .person-preview{display:flex;align-items:center;gap:12px;border:1px solid var(--ds-color-border);background:var(--ds-color-work-surface);padding:15px;border-radius:var(--ds-radius-control);margin-bottom:20px;}
  .person-preview small,.pack-name small,.summary small{display:block;color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
  .avatar,.pack-icon{width:42px;height:42px;border-radius:var(--ds-radius-control);background:var(--ds-color-accent-soft);color:var(--ds-color-accent-text);display:grid;place-items:center;font-weight:700;flex:none;}
  .profile-grid{display:grid;grid-template-columns:1fr 1fr;gap:16px;}
  .profile-grid label{display:grid;gap:6px;font-weight:550;min-width:0;}
  .profile-grid input,.profile-grid textarea{width:100%;padding:11px 12px;border:1px solid var(--ds-color-border-strong);border-radius:var(--ds-radius-control);background:var(--ds-color-field);min-height:44px;color:var(--ds-color-text);}
  .profile-grid textarea{min-height:76px;resize:vertical;}.full{grid-column:1/-1;}
  .notice{display:flex;gap:8px;color:var(--ds-color-muted);font-size:var(--ds-font-caption);margin-top:13px;align-items:flex-start;}
  .notice :global(svg),.local-note :global(svg){flex:none;}
  .skills-body{max-width:1040px;}.pack-layout{display:grid;grid-template-columns:minmax(0,1fr) 235px;gap:22px;align-items:start;}
  .pack-toolbar{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:12px;color:var(--ds-color-accent-text);}
  .packs{border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-work-surface);overflow:hidden;}
  .pack+.pack{border-top:1px solid var(--ds-color-border);}
  .pack-row{display:flex;align-items:center;gap:11px;padding:12px 13px;min-height:76px;}
  .pack-row input,.skill-row input{width:18px;height:18px;flex:none;accent-color:var(--ds-color-accent);}
  .pack-icon{width:35px;height:35px;}.pack-name{flex:1;min-width:0;text-align:start;padding:0;display:grid;gap:3px;background:none;min-height:44px;}
  .pack-name:hover{color:var(--ds-color-accent-text);}.pack-name strong{font-size:var(--ds-font-control);font-weight:650;}
  .pack-count{font-size:var(--ds-font-caption);color:var(--ds-color-muted);white-space:nowrap;}
  .expand{min-width:32px;min-height:36px;display:grid;place-items:center;color:var(--ds-color-muted);}
  .expand[aria-expanded=true] :global(svg){transform:rotate(180deg);}
  .skill-rows{padding:0 12px 10px 58px;}.skill-row{display:flex;gap:9px;align-items:flex-start;padding:9px 0;border-top:1px solid var(--ds-color-border);font-size:var(--ds-font-caption);min-height:44px;}
  .skill-row small{display:block;color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
  .summary{padding:17px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-work-background);}
  .summary h2{font-size:var(--ds-font-control);}.summary-num{font-size:calc(38px * var(--ds-type-scale));font-weight:680;line-height:1.1;letter-spacing:-.04em;margin:15px 0 3px;}
  .summary hr{border:0;border-top:1px solid var(--ds-color-border);margin:15px 0;}.summary p{display:flex;gap:8px;font-size:var(--ds-font-caption);margin:11px 0;align-items:flex-start;}
  .summary p :global(svg){flex:none;color:var(--ds-color-success-text);}
  footer{padding:13px 36px;border-top:1px solid var(--ds-color-border);display:flex;align-items:center;justify-content:space-between;gap:10px;min-height:65px;flex:none;}
  .footer-actions{display:flex;align-items:center;gap:9px;}.footer-actions small{color:var(--ds-color-muted);}.footer-actions button{background:var(--ds-color-brand-action);color:var(--ds-color-on-brand-action);}
  .error{max-width:850px;margin:12px auto;padding:0 24px;color:var(--ds-color-danger-text);}
  .mobile-progress{display:none;}
  @media(max-width:1000px){.onboarding{grid-template-columns:200px minmax(0,1fr);}.body{padding:18px 24px;}.pack-layout{grid-template-columns:minmax(0,1fr);}.summary{display:none;}}
  @media(max-width:760px){.onboarding{display:block;}.steps{display:none;}.setup-main{height:100%;}.setup-top{justify-content:space-between;align-items:center;padding:8px 12px;}.mobile-progress{display:flex;gap:8px;align-items:center;font-size:var(--ds-font-caption);color:var(--ds-color-muted);}.mobile-progress div{display:flex;gap:4px;}.mobile-progress div span{width:16px;height:4px;background:var(--ds-color-border);border-radius:8px;}.mobile-progress div span.active{background:var(--ds-color-accent);}.body{padding:14px 16px;}.body h1{font-size:calc(25px * var(--ds-type-scale));}.profile-grid{grid-template-columns:minmax(0,1fr);}.full{grid-column:auto;}.pack-row{gap:8px;padding:9px;}.pack-icon{width:30px;height:30px;}.skill-rows{padding-left:28px;}.expand{min-width:44px;min-height:44px;}footer{padding:10px 12px;}footer button{min-height:44px;}.footer-actions{gap:5px;}}
  @media(max-width:360px){.pack-icon{display:none;}.footer-actions small{font-size:var(--ds-font-caption);}.body{padding-inline:12px;}}
</style>
