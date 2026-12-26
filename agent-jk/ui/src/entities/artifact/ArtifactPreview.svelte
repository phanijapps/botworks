<script lang="ts">
  import { FileText } from '@lucide/svelte';
  import { artifactContent, artifactThumbnail, type ArtifactRevision } from '../../shared/api/artifacts';
  import { previewKind, textCardPreview } from './card-preview';
  let { id, revision, officeAvailable, compact = false }: {
    id: string; revision: ArtifactRevision; officeAvailable: boolean; compact?: boolean;
  } = $props();
  const kind = $derived(previewKind(revision));
  const revisionId = $derived(revision.id);
  const mime = $derived(revision.mime.split(';')[0]);
  let element = $state<HTMLDivElement>();
  let visible = $state(false), failed = $state(false);
  let data = $state<Awaited<ReturnType<typeof textCardPreview>>>();
  $effect(() => {
    if (!element) return;
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) { visible = true; observer.disconnect(); }
    }, {rootMargin: '100px'});
    observer.observe(element);
    return () => observer.disconnect();
  });
  $effect(() => {
    const current = revisionId, type = kind;
    failed = false; data = undefined;
    if (!visible || (type !== 'document' && type !== 'markdown' && type !== 'csv')) return;
    const controller = new AbortController();
    void textCardPreview(id, current, type, controller.signal).then(result => {
      if (!controller.signal.aborted) data = result;
    }).catch(() => { if (!controller.signal.aborted) failed = true; });
    return () => controller.abort();
  });
</script>
<div class="sample" class:compact bind:this={element} aria-hidden="true">
  {#if visible && !failed && kind === 'image'}
    <img src={artifactContent(id,revisionId,true)} alt="" loading="lazy" onerror={()=>failed=true}/>
  {:else if visible && !failed && kind === 'page' && (mime === 'application/pdf' || officeAvailable)}
    <img src={artifactThumbnail(id,revisionId)} alt="" loading="lazy" onerror={()=>failed=true}/>
  {:else if data?.kind === 'document'}
    <iframe title="Static artifact thumbnail" sandbox="" tabindex="-1" srcdoc={data.html}></iframe>
  {:else if data?.kind === 'markdown'}
    <div class="excerpt" inert>{@html data.html}</div>
  {:else if data?.kind === 'csv' && data.rows.length}
    <div class="table"><table><tbody>{#each data.rows as row,i}<tr>{#each row as cell}{#if i===0}<th>{cell}</th>{:else}<td>{cell}</td>{/if}{/each}</tr>{/each}</tbody></table></div>
  {:else}
    <div class="placeholder"><FileText size={compact?24:36}/><span>{revision.filename.split('.').at(-1)?.toUpperCase()||'FILE'}</span></div>
  {/if}
</div>
<style>
  .sample{position:relative;width:100%;height:100%;overflow:hidden;background:var(--ds-color-work-background);pointer-events:none;display:grid;place-items:center;min-width:0;min-height:0;}
  img{width:100%;height:100%;object-fit:contain;min-height:0;}
  iframe{position:absolute;width:400%;height:400%;inset:0;border:0;transform:scale(.25);transform-origin:top left;background:var(--ds-color-work-surface);pointer-events:none;}
  .excerpt,.table{position:absolute;inset:8px 12px 0;padding:8px 10px;overflow:hidden;background:var(--ds-color-work-surface);color:var(--ds-color-text);text-align:start;font-size:9px;line-height:1.4;overflow-wrap:anywhere;}
  .excerpt :global(h1){font-size:15px;font-weight:650;margin:0 0 6px;}
  .excerpt :global(h2),.excerpt :global(h3){font-size:12px;font-weight:650;margin:5px 0;}
  .excerpt :global(p),.excerpt :global(ul),.excerpt :global(ol){margin:4px 0;}
  .excerpt :global(ul),.excerpt :global(ol){padding-inline-start:12px;}
  .excerpt :global(pre){background:var(--ds-color-field);white-space:pre-wrap;}
  .excerpt :global(table),table{border-collapse:collapse;max-width:100%;width:100%;}
  th,td,.excerpt :global(th),.excerpt :global(td){padding:3px 5px;border:1px solid var(--ds-color-border);max-width:80px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}
  th,.excerpt :global(th){background:var(--ds-color-hover);font-weight:650;}
  .placeholder{display:grid;place-items:center;gap:4px;color:var(--ds-color-muted);font-size:var(--ds-font-caption);}
  .compact .excerpt,.compact .table{inset:5px 8px 0;padding:5px 8px;}
</style>
