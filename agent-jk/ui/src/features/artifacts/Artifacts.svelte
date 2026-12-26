<script lang="ts">
 import { Search } from '@lucide/svelte';
 import { artifactCatalog as catalog } from '../../entities/artifact/catalog.svelte';
 import ArtifactCard from '../../entities/artifact/ArtifactCard.svelte';
 let query=$state(''),format=$state('all'),ward=$state('all'),filter=$state('all');
 const formats=$derived([...new Set(catalog.items.map(a=>a.revisions.at(-1)?.filename.split('.').at(-1)?.toUpperCase()||'FILE'))]);
 const wards=$derived([...new Set(catalog.items.map(a=>a.ward).filter(Boolean))]);
 const filtered=$derived(catalog.items.filter(a=>(filter==='all'||(filter==='published')===a.published)&&(ward==='all'||a.ward===ward)&&(format==='all'||a.revisions.at(-1)?.filename.split('.').at(-1)?.toUpperCase()===format)&&[a.title,a.agent,a.ward].join(' ').toLowerCase().includes(query.toLowerCase())));
 $effect(()=>{void catalog.refresh();const timer=setInterval(()=>void catalog.refresh(),15000);return()=>clearInterval(timer);});
</script>
<section class="artifacts" aria-label="Artifacts">
 {#if !catalog.enabled}
  <header><h1>Artifacts</h1></header><p class="empty">{catalog.loading?'Loading artifacts…':catalog.error||'Artifacts are disabled. Enable them in Settings.'}</p>
 {:else}
  <div class="library-layout">
  <aside class="library-index" aria-label="Artifact filters"><h2>Library</h2>
    <button class:chosen={filter==='all'&&ward==='all'} onclick={()=>{filter='all';ward='all'}}>All artifacts <small>{catalog.items.length}</small></button>
    <button class:chosen={filter==='published'&&ward==='all'} onclick={()=>{filter='published';ward='all'}}>Published <small>{catalog.items.filter(a=>a.published).length}</small></button>
    <button class:chosen={filter==='unpublished'&&ward==='all'} onclick={()=>{filter='unpublished';ward='all'}}>Unpublished <small>{catalog.items.filter(a=>!a.published).length}</small></button>
    {#if wards.length}<h3>Workspaces</h3>{#each wards as w}<button class:chosen={ward===w} onclick={()=>{ward=w;filter='all'}}>{w}</button>{/each}{/if}
  </aside>
  <div class="library-main"><header><div><h1>Artifacts</h1><small>Published work from your agents, ready to open and revisit.</small></div></header>
  <div class="library">
   <div class="filters"><label><Search size={16}/><input aria-label="Search artifacts" placeholder="Search artifacts…" bind:value={query}/></label><select aria-label="File format" bind:value={format}><option value="all">All formats</option>{#each formats as f}<option value={f}>{f}</option>{/each}</select><select aria-label="Workspace" bind:value={ward}><option value="all">All workspaces</option>{#each wards as w}<option value={w}>{w}</option>{/each}</select><select aria-label="Publication state" bind:value={filter}><option value="all">All artifacts</option><option value="published">Published</option><option value="unpublished">Unpublished</option></select></div>
   {#if catalog.error}<p role="alert">{catalog.error}</p>{/if}
   {#if filtered.length}<div class="grid">{#each filtered as artifact(artifact.id)}<ArtifactCard {artifact}/>{/each}</div>{:else}<p class="empty">{catalog.loading?'Loading artifacts…':'Ask your agent to publish a file. Published artifacts appear here.'}</p>{/if}
  </div></div></div>
 {/if}
</section>
<style>
 .artifacts{height:100%;min-height:0;display:flex;flex-direction:column;background:var(--ds-color-background);overflow:hidden;}
 header{display:flex;align-items:center;gap:10px;padding:18px 24px;border-bottom:1px solid var(--ds-color-border);flex-wrap:wrap;}
 h1{font-size:var(--ds-font-page);margin:0;font-weight:650;}small{color:var(--ds-color-muted);}
 .library-layout{display:grid;grid-template-columns:205px minmax(0,1fr);flex:1;min-height:0;}
 .library-index{background:var(--ds-color-index-background);color:var(--ds-color-index-text);border-right:1px solid var(--ds-color-index-border);padding:16px 11px;overflow:auto;}
 .library-index h2{font-size:var(--ds-font-dialog);font-weight:650;margin:0 3px 12px;}
 .library-index h3{font-size:var(--ds-font-caption);color:var(--ds-color-index-muted);margin:20px 7px 7px;}
 .library-index button{display:flex;width:100%;align-items:center;justify-content:space-between;gap:10px;padding:8px;border:0;border-radius:var(--ds-radius-control);background:none;text-align:left;cursor:pointer;color:inherit;font-size:var(--ds-font-nav);}
 .library-index button.chosen{background:var(--ds-color-index-selected);font-weight:650;}
 .library-index button:hover{background:var(--ds-color-index-hover);}
 .library-main{min-width:0;min-height:0;display:flex;flex-direction:column;}
 .library{padding:20px 24px;overflow:auto;min-height:0;flex:1;}
 .filters{display:flex;gap:8px;margin-bottom:20px;flex-wrap:wrap;}
 .filters label{display:flex;align-items:center;gap:7px;flex:1 1 240px;max-width:340px;width:auto;padding:7px 10px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-field);}
 input{border:0;outline:none;background:none;color:inherit;width:100%;min-width:0;}
 select{width:auto;flex:0 0 auto;max-width:100%;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);padding:7px;background:var(--ds-color-field);color:inherit;}
 .grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(100%,240px),1fr));gap:16px;}
 .empty{color:var(--ds-color-muted);padding:24px;text-align:center;}
 @media(max-width:800px){.library-layout{grid-template-columns:minmax(0,1fr)}.library-index{display:none}.filters label{max-width:none;flex:1 0 100%}.filters select{flex:1 1 auto;min-width:0}header,.library{padding:12px;}}
</style>
