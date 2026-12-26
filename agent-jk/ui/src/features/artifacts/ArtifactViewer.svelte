<script lang="ts">
  import { Download, Ellipsis, Files, X } from '@lucide/svelte';
  import { dragNativeArtifact } from '../../shared/platform/desktop';
  import { brand } from '../../shared/brand.generated';
  import { copyText } from '../../shared/clipboard';
  import { artifactCatalog as catalog } from '../../entities/artifact/catalog.svelte';
  import { artifactContent, artifactViewer, setArtifactPublication, deleteArtifact, isOffice, isMarkdown } from '../../shared/api/artifacts';
  let { id, initialRevision='', native=false, onclose, onsession }: {
    id:string; initialRevision?:string; native?:boolean; onclose:()=>void; onsession:(id:string)=>void;
  }=$props();
  let revisionId=$state(''), message=$state(''), interactive=$state(false), sharesOpen=$state(false);
  let menuOpen=$state(false), markdownSource=$state(false);
  let menuTrigger=$state<HTMLButtonElement>();
  const selected=$derived(catalog.items.find(a=>a.id===id));
  const revision=$derived(selected?.revisions.find(r=>r.id===(revisionId||initialRevision||selected?.current_revision)));
  // Metadata refreshes replace catalog records. Stable primitive inputs keep
  // the preview mounted until the user selects a different immutable revision.
  const previewRevision=$derived(revision?.id||'');
  const previewTitle=$derived(selected?.title||'');
  const markdown=$derived(!!revision && isMarkdown(revision));
  const safeImage=$derived(revision&&['image/png','image/jpeg','image/gif','image/webp'].includes(revision.mime));
  const safeText=$derived(revision&&['text/plain','text/csv','application/json'].includes(revision.mime.split(';')[0]));
  $effect(()=>{id;initialRevision;revisionId='';message='';interactive=false;sharesOpen=false;markdownSource=false;});
  $effect(()=>{void catalog.refresh();const timer=setInterval(()=>void catalog.refresh(),10000);return()=>clearInterval(timer);});
  async function copy(raw=false){
    if(!selected)return;
    const path=raw?artifactContent(selected.id,revision?.id):artifactViewer(selected.id,revisionId||initialRevision||undefined);
    message=await copyText(new URL(path,location.origin).href)?'Link copied.':'Could not copy the link.';
  }
  async function publish(published:boolean){
    if(!selected||!revision)return;
    try{await setArtifactPublication(selected.id,revision.id,published);await catalog.refresh();}
    catch{message='Could not update publication.';}
  }
  async function remove(){
    if(!selected||!window.confirm('Delete this artifact and all its revisions?'))return;
    try{await deleteArtifact(selected.id);await catalog.refresh();onclose();}
    catch{message='Could not delete artifact.';}
  }
  function closeMenu(){menuOpen=false;menuTrigger?.focus();}
</script>

<svelte:window onkeydown={event=>{if(menuOpen&&event.key==="Escape"){event.preventDefault();closeMenu();}}}/>
<svelte:head><title>{selected?.title||'Artifact'} · {brand.name}</title></svelte:head>
<section class="artifact-viewer" aria-label="Artifact viewer">
  <header class="overlay">
    <button class="brand-mark" aria-label={native?"Return to Botworks":"Botworks artifact library"} onclick={onclose}><img src="/icon-192.png" alt=""/><span>{brand.name.toLowerCase()}.</span></button>
    <div class="title" role="presentation" onpointerdown={event=>{if(native)dragNativeArtifact(event)}}><h1 title={selected?.title||'Artifact'}>{selected?.title||'Artifact'}</h1></div>
    {#if selected && revision && catalog.enabled}
      {#if selected.published && markdown}<div class="document-mode" role="group" aria-label="Markdown view"><button type="button" aria-pressed={!markdownSource} onclick={()=>markdownSource=false}>Rendered</button><button type="button" aria-pressed={markdownSource} onclick={()=>markdownSource=true}>Source</button></div>{/if}
      {#if selected.published}
        <a class="overlay-button" href={artifactContent(selected.id,revision.id)} download aria-label="Download original" title="Download original"><Download size={18}/></a>
      {/if}
      <div class="options">
        <button class="overlay-button" bind:this={menuTrigger} aria-label="Artifact options" aria-expanded={menuOpen} aria-controls={menuOpen?"artifact-options":undefined} title="Artifact options" onclick={()=>menuOpen=!menuOpen}><Ellipsis size={20}/></button>
        {#if menuOpen}<div class="menu" id="artifact-options">
          <label>Version <select aria-label="Revision" value={revision.id} onchange={e=>{revisionId=e.currentTarget.value;interactive=false;sharesOpen=false;closeMenu();}}>{#each selected.revisions as r,i}<option value={r.id}>v{i+1}</option>{/each}</select></label>
          <button onclick={()=>{void copy();closeMenu()}}>Copy viewer link</button>
          <button onclick={()=>{void copy(true);closeMenu()}}>Copy file link</button>
          {#if selected.published&&revision.share_allowed&&catalog.policy?.external_sharing}<button onclick={()=>{sharesOpen=!sharesOpen;closeMenu()}}>Guest links</button>{/if}
          {#if selected.published&&catalog.policy?.interactive_html&&catalog.policy?.interactive_available&&revision.mime.startsWith('text/html')}<button onclick={()=>{interactive=!interactive;closeMenu()}}>{interactive?'Static preview':'Interactive preview'}</button>{/if}
          {#if selected.session_id}<button onclick={()=>{onsession(selected!.session_id);closeMenu()}}>Source chat</button>{/if}
          {#if selected.published&&revision.id!==selected.current_revision}<button onclick={()=>{void publish(true);closeMenu()}}>Restore version</button>{/if}
          <button onclick={()=>{void publish(!selected!.published);closeMenu()}}>{selected.published?'Unpublish':'Publish again'}</button>
          <button onclick={()=>{void remove();closeMenu()}}>Delete artifact</button>
        </div>{/if}
      </div>
    {/if}
    {#if native}<button class="overlay-button" aria-label="Close artifact window" onclick={onclose}><X size={18}/></button>{/if}
  </header>
  {#if message}<p class="notice" role="status">{message}</p>{/if}
  {#if selected&&revision&&catalog.enabled}
    {#if sharesOpen&&catalog.policy?.external_sharing&&selected.published}
      {#await import('./ArtifactShares.svelte') then {default:ArtifactShares}}<ArtifactShares id={selected.id} revision={revision.id} onclose={()=>sharesOpen=false}/>{/await}
    {/if}
    <main class="content">
      {#if selected.published && interactive && catalog.policy?.interactive_html && catalog.policy?.interactive_available && revision.mime.startsWith('text/html')}
        {#await import('./previews/InteractiveDocument.svelte') then {default: InteractiveDocument}}<InteractiveDocument {id} revision={previewRevision} title={previewTitle}/>{/await}
      {:else if selected.published && markdown}
        {#await import('./previews/MarkdownDocument.svelte') then {default: MarkdownDocument}}<MarkdownDocument {id} revision={previewRevision} source={markdownSource}/>{/await}
      {:else if selected.published && catalog.policy?.rich_previews && catalog.policy?.office_available && isOffice(revision.filename)}
        {#await import('./previews/OfficePreview.svelte') then {default: OfficePreview}}<OfficePreview {id} revision={previewRevision} title={previewTitle}/>{/await}
      {:else if selected.published && safeImage}<img alt={selected.title} src={artifactContent(id,previewRevision,true)}/>
      {:else if selected.published && catalog.policy?.rich_previews && (revision.mime.startsWith('text/html')||revision.mime==='image/svg+xml')}
        {#await import('./previews/StaticDocument.svelte') then {default: StaticDocument}}<StaticDocument {id} revision={previewRevision} title={previewTitle}/>{/await}
      {:else if selected.published && (revision.mime==='application/pdf'||safeText)}<iframe title={selected.title} sandbox="" src={artifactContent(id,previewRevision,true)}></iframe>
      {:else}<div class="fallback"><Files size={45}/><h2>{revision.filename}</h2><p>{selected.published?'Download the original file to view it.':'This artifact is unpublished.'}</p>{#if selected.published}<a class="studio-btn" href={artifactContent(selected.id,revision.id)} download><Download size={16}/>Download original</a>{/if}</div>{/if}
    </main>
  {:else}
    <main class="content"><p role="status">{catalog.loading?'Loading artifact…':catalog.error||(!catalog.enabled?'Artifacts are disabled.':'Artifact unavailable.')}</p></main>
  {/if}
</section>

<style>
  .artifact-viewer{height:100dvh;min-height:0;display:flex;flex-direction:column;background:var(--ds-color-background);overflow:hidden;}
  .overlay{position:relative;z-index:2;display:flex;align-items:center;gap:8px;min-height:48px;padding:4px 10px;background:var(--ds-color-rail-background);color:var(--ds-color-navigation-text);}
  .brand-mark{display:flex;align-items:center;gap:6px;flex:none;font-size:var(--ds-font-nav);font-weight:650;}
  .brand-mark img{width:28px;height:28px;}
  .title{flex:1;min-width:0;}
  h1{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:var(--ds-font-nav);font-weight:550;margin:0;}
  .overlay-button{display:grid;place-items:center;min-width:40px;min-height:40px;border-radius:var(--ds-radius-control);color:inherit;cursor:pointer;}
  .overlay-button:hover,.brand-mark:hover{background:var(--ds-color-navigation-hover);}
  .document-mode{display:flex;gap:2px;padding:2px;border:1px solid var(--ds-color-navigation-border);border-radius:var(--ds-radius-control);flex:none;}
  .document-mode button{padding:5px 8px;font-size:var(--ds-font-caption);min-height:32px;border-radius:var(--ds-radius-control);color:inherit;}
  .document-mode button[aria-pressed="true"]{background:var(--ds-color-navigation-hover);font-weight:650;}
  .options{position:relative;flex:none;}
  .menu{position:absolute;inset:calc(100% + 4px) 0 auto auto;z-index:3;min-width:190px;padding:6px;background:var(--ds-color-surface-raised);color:var(--ds-color-text);border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);box-shadow:var(--ds-shadow-popover);display:grid;}
  .menu button,.menu label{padding:8px 10px;min-height:40px;text-align:start;font-size:var(--ds-font-nav);}
  .menu button:hover{background:var(--ds-color-hover);}
  .menu label{display:flex;align-items:center;justify-content:space-between;gap:10px;}
  .menu select{padding:6px;background:var(--ds-color-field);color:inherit;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);}
  .content{display:grid;place-items:center;flex:1;min-height:0;min-width:0;overflow:auto;background:var(--ds-color-work-background);}
  .content > img{max-width:100%;max-height:100%;object-fit:contain;}
  .content :global(iframe){width:100%;height:100%;min-height:0;border:0;}
  .fallback{text-align:center;display:grid;justify-items:center;gap:10px;padding:24px;overflow-wrap:anywhere;}
  .notice{padding:6px 12px;margin:0;font-size:var(--ds-font-caption);}
  @media(max-width:600px){.overlay{gap:6px;padding-inline:8px;}.brand-mark span{display:none;}.overlay-button{min-width:44px;min-height:44px;}.menu button,.document-mode button{min-height:44px;}.document-mode button{padding:4px 6px;}}
</style>
