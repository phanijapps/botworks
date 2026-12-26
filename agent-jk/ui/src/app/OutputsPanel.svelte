<script lang="ts">
 import {artifactCatalog} from '../entities/artifact/catalog.svelte';
 import ArtifactCard from '../entities/artifact/ArtifactCard.svelte';
 const published=$derived(artifactCatalog.items.filter(a=>a.session_id===sessions.activeId&&a.published));
  import { FileText, MessageSquare, Eye } from '@lucide/svelte';
  import type { Sessions } from '../entities/session/session.svelte';
  import { chatAttachmentDownload, type ChatAttachment } from '../shared/api/client';
  import { resultTitle, resultBlocks } from '../shared/ui/surface/result-output';
  import AttachmentPreview from './AttachmentPreview.svelte';
  import ResultThumbnail from '../shared/ui/surface/ResultThumbnail.svelte';
  import ResultActions from '../shared/ui/surface/ResultActions.svelte';
  let { sessions, deliverables, onmessage }: {
    sessions: Sessions;
    deliverables: { path: string; state: string }[];
    onmessage: (id: string) => void;
  } = $props();
  let previewFile = $state<ChatAttachment>();
  const results = $derived(sessions.messages.filter(m => m.surface && resultBlocks(m.surface).length > 0).reverse());
  const files = $derived(sessions.messages.flatMap(m => (m.attachments ?? []).map(file => ({ file, message: m.id }))).reverse());
  const links = $derived.by(() => {
    const map = new Map<string, { url: string; message: string; site: string }>();
    for (const m of sessions.messages) {
      if (m.role !== 'assistant' && m.role !== 'user') continue;
      const sourceRows = m.surface ? resultBlocks(m.surface).filter(block => block.component === 'Sources').flatMap(block => Array.isArray(block.rows) ? block.rows : []) : [];
      for(const row of sourceRows){
        const link=row.find(value=>/^https?:\/\//.test(value));
        if(link){try{const u=new URL(link);map.set(u.href,{url:u.href,message:m.id,site:row[0]===link?u.hostname:row[0]});}catch{/* invalid source */}}
      }
      const sources=sourceRows.flat();
      for (const text of [m.content, ...sources]) {
        for (const match of text.matchAll(/https?:\/\/[^\s<>"\])]+/g)) {
          try {
            const url = new URL(match[0].replace(/[.,;:!?]+$/, ''));
            if (!map.has(url.href)) map.set(url.href, { url: url.href, message: m.id, site: url.hostname });
          } catch { /* incomplete mention */ }
        }
      }
    }
    return [...map.values()].reverse();
  });
</script>

<div class="outputs" role="tabpanel" aria-label="Outputs" tabindex="0">
  {#if artifactCatalog.enabled && published.length}<section><h3>Published artifacts</h3>{#each published as artifact(artifact.id)}<ArtifactCard {artifact} compact/>{/each}</section>{/if}
  {#if results.length}
    <section>
      <h3>{results.length===1?'Generated result':'Generated results'}</h3>
      {#each results as message (message.id)}
        {#if message.surface}
          <div class="result-output">
            <ResultThumbnail surface={message.surface} />
            <div class="result-title"><div><strong>{resultTitle(message.surface)}</strong><small>{#if resultBlocks(message.surface).find(block=>block.component==='Table')}Table · {resultBlocks(message.surface).find(block=>block.component==='Table')?.rows?.length ?? 0} options{:else}Generated result{/if}</small></div></div>
            <ResultActions surface={message.surface} compact sessionId={sessions.activeId} messageId={message.id} ward={sessions.active?.ward} />
            <button class="jump" aria-label="Show in chat" title="Show in chat" onclick={() => onmessage(message.id)}><MessageSquare size={14} /></button>
          </div>
        {/if}
      {/each}
    </section>
  {/if}
  {#if files.length || deliverables.length}
    <section>
      <h3>Files <span>{files.length + deliverables.length}</span></h3>
      {#each files as { file, message } (`${message}:${file.id}`)}
        <div class="output-row">
          <span class="file-icon"><FileText size={16} /></span>
          <div class="item"><a href={chatAttachmentDownload(sessions.activeId, file.id)} download={file.name}>{file.name}</a><small>Uploaded · {Math.ceil(file.size / 1024)} KB</small></div>
          <button class="icon-button" aria-label={`Preview ${file.name}`} onclick={() => previewFile = file}><Eye size={14} /></button>
          <button class="icon-button" aria-label={`Show ${file.name} in chat`} onclick={() => onmessage(message)}><MessageSquare size={14} /></button>
        </div>
      {/each}
      {#each deliverables as file (file.path)}
        <div class="output-row"><span class="file-icon"><FileText size={16} /></span><div class="item"><strong>{file.path.split('/').at(-1)}</strong><small>{file.path}</small><small>{file.state === 'WRITE_OBSERVED' ? 'Written by this session' : file.state === 'MISSING' ? 'Missing' : file.state === 'PRESENT' ? 'Available' : 'Recorded deliverable'}</small></div></div>
      {/each}
    </section>
  {/if}
  {#if links.length}
    <section>
      <h3>Sources</h3>
      {#each links as link (link.url)}
        <div class="output-row source-row"><div class="item"><a href={link.url} target="_blank" rel="noopener noreferrer">{link.site}</a></div><button class="icon-button" aria-label={`Show link to ${link.site} in chat`} onclick={() => onmessage(link.message)}><MessageSquare size={14} /></button></div>
      {/each}
    </section>
  {/if}
  {#if !(published.length || results.length || files.length || deliverables.length || links.length)}
    <p class="muted">Files, generated results and links from this conversation will appear here.</p>
  {/if}
</div>
{#if previewFile}<AttachmentPreview sessionId={sessions.activeId} file={previewFile} onclose={() => previewFile = undefined} />{/if}
<style>
  .outputs { min-height: 0; overflow: auto; padding: var(--ds-space-3); font-size: var(--ds-font-nav); }
  section { margin-block-end: var(--ds-space-6); }
  h3 { display: flex; justify-content: space-between; font-weight: var(--ds-weight-semibold); margin: 0 0 var(--ds-space-2); font-size: var(--ds-font-nav); }
  h3 span, small { color: var(--ds-color-muted); font-size: var(--ds-font-caption); font-weight: 400; }
  .result-output { background: var(--ds-color-work-surface); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); margin-block: var(--ds-space-2); min-width: 0; }
  .result-title { display: flex; align-items: center; gap: var(--ds-space-2); }
  .result-title > div, .item { min-width: 0; display: grid; flex: 1; }
  .item a, strong, small { overflow-wrap: anywhere; }
  .jump { display: flex; align-items: center; justify-content: center; gap: var(--ds-space-2); border-top: 1px solid var(--ds-color-border-subtle); padding-block: var(--ds-space-2); width: 100%; color: var(--ds-color-accent-text); font-size: var(--ds-font-caption); }
  .output-row { display: flex; align-items: center; gap: var(--ds-space-2); padding-block: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .file-icon { display: grid; place-items: center; width: 32px; height: 34px; flex: none; border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-work-surface); color: var(--ds-color-accent-text); }
  .item a { color: var(--ds-color-text); text-decoration: none; font-weight: var(--ds-weight-medium); }
  .item a:hover { text-decoration: underline; }
  .outputs{padding:14px;font-size:12px}
  section{margin-block-end:16px}
  h3{font-size:12px;margin:6px 0 10px}
  .result-output{position:relative;padding:11px;border-radius:9px;display:grid;gap:6px;background:var(--ds-color-result-body)}
  .result-title{font-size:12px;gap:0}
  .jump{position:absolute;right:8px;top:68px;width:26px;height:26px;border:0;opacity:0}
  .result-output:hover .jump,.jump:focus-visible{opacity:1}
  .result-title small{font-size:10px}
  .output-row{font-size:11px;padding:8px 0}
  .source-row{border:0;padding:0;min-height:26px}
  .source-row a{font-weight:400;color:var(--ds-color-muted)}
  .source-row .icon-button{height:26px;min-height:26px;opacity:0}
  .source-row:hover .icon-button,.source-row:focus-within .icon-button{opacity:1}
</style>
