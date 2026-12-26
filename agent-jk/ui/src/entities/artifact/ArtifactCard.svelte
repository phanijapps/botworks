<script lang="ts">
  import {copyText} from '../../shared/clipboard';
  import { FileText, Download, Link, ArrowUpRight } from '@lucide/svelte';
  import { artifactContent, artifactViewer, type Artifact } from '../../shared/api/artifacts';
  import ArtifactPreview from './ArtifactPreview.svelte';
  import { artifactCatalog } from './catalog.svelte';
  let {artifact,compact=false}:{artifact:Artifact;compact?:boolean}=$props();
  const revision=$derived(artifact.revisions.find(r=>r.id===artifact.current_revision));
  const rich=$derived(artifact.published && artifactCatalog.policy?.rich_previews === true && !!revision);
  let copied=$state('');
  async function copy(){copied=await copyText(new URL(artifactViewer(artifact.id),location.origin).href)?'Copied':'Copy failed';}
</script>
<article class:compact class="artifact-card">
  {#if !compact || rich}
    <a class="preview" aria-label={'Open '+artifact.title} href={artifactViewer(artifact.id)} target="_blank" rel="noopener">
      {#if rich && revision}<ArtifactPreview id={artifact.id} {revision} officeAvailable={artifactCatalog.policy?.office_available === true} {compact}/>{:else}<FileText size={36}/><span>{revision?.filename.split('.').at(-1)?.toUpperCase()||'FILE'}</span>{/if}
    </a>
  {/if}
  <div class="info">
    <strong>{artifact.title}</strong>
    <small>{revision?.filename ?? 'File'} · v{artifact.revisions.length} · {artifact.published?'Published':'Unpublished'}</small>
    <div class="actions">
      <a class="studio-btn" href={artifactViewer(artifact.id)} target="_blank" rel="noopener"><ArrowUpRight size={14}/>Open</a>
      {#if artifact.published}<button class="studio-btn" onclick={copy} aria-label="Copy artifact link"><Link size={14}/>{copied||'Copy link'}</button><a href={artifactContent(artifact.id)} download aria-label="Download artifact"><Download size={15}/></a>{/if}
    </div>
  </div>
</article>
<style>
 .artifact-card{border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);overflow:hidden;background:var(--ds-color-surface);min-width:0;}
 .preview{display:grid;place-content:center;justify-items:center;gap:8px;border:0;background:var(--ds-color-work-background);color:var(--ds-color-muted);width:100%;height:145px;overflow:hidden;cursor:pointer;}
 .preview:has(:global(.sample)){display:block;}
 .compact .preview{height:90px;}
 .info{padding:12px;display:grid;gap:5px;min-width:0;overflow-wrap:anywhere;}
 small{color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
 .actions{display:flex;align-items:center;gap:5px;flex-wrap:wrap;margin-top:4px;}
 .actions a:not(.studio-btn){color:var(--ds-color-accent-text);display:inline-grid;place-items:center;min-width:32px;min-height:32px;}
 .compact .info{padding:10px;}
 @media(max-width:800px){.actions a,.actions button{min-height:44px;}}
</style>
