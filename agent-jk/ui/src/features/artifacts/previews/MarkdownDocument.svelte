<script lang="ts">
  import { readArtifactText } from '../../../shared/api/artifacts';
  import { renderMarkdown } from '../../../shared/markdown/render';
  import { codeCopy } from '../../../shared/markdown/code-copy';
  import { copyText } from '../../../shared/clipboard';
  let { id, revision, source = false }: {id: string; revision: string; source?: boolean} = $props();
  let text = $state(''), error = $state(''), ready = $state(false), copied = $state(false);
  $effect(() => {
    const controller = new AbortController();
    text = ''; error = ''; ready = false; copied = false;
    void readArtifactText(id, revision, controller.signal).then(raw => {
      if (!controller.signal.aborted) { text = raw; ready = true; }
    }).catch(cause => {
      if (!controller.signal.aborted) error = cause instanceof Error ? cause.message : 'Preview unavailable.';
    });
    return () => controller.abort();
  });
</script>
{#if error}<p role="alert" class="notice">{error} Download the original to view it.</p>
{:else if !ready}<p role="status" class="notice">Preparing preview…</p>
{:else}
  <article class="document" class:source aria-label={source ? 'Markdown source' : 'Rendered Markdown'}>
    {#if source}
      <button type="button" class="studio-btn copy-source" onclick={async () => { copied = await copyText(text); }}>{copied ? 'Copied' : 'Copy source'}</button>
      <pre class="raw">{text}</pre>
    {:else}<div class="prose" use:codeCopy>{@html renderMarkdown(text, true, true)}</div>{/if}
  </article>
{/if}
<style>
  .document{align-self:start;justify-self:center;width:min(100%,900px);min-height:100%;padding:clamp(22px,5vw,60px) clamp(18px,6vw,72px);background:var(--ds-color-work-surface);color:var(--ds-color-text);overflow-wrap:anywhere;min-width:0;line-height:1.7;font-size:var(--ds-font-chat);}
  .prose :global(h1),.prose :global(h2),.prose :global(h3),.prose :global(h4),.prose :global(h5),.prose :global(h6){font-weight:650;line-height:1.25;margin:1.35em 0 .5em;}
  .prose :global(h1){font-size:2em;letter-spacing:-.035em;}
  .prose :global(h2){font-size:1.55em;letter-spacing:-.02em;}
  .prose :global(h3){font-size:1.22em;}
  .prose :global(:first-child){margin-top:0;}
  .prose :global(p),.prose :global(ul),.prose :global(ol){margin:.85em 0;}
  .prose :global(ul),.prose :global(ol){padding-inline-start:1.5em;}
  .prose :global(ul){list-style:disc;}.prose :global(ol){list-style:decimal;}
  .prose :global(li){margin:.25em 0;}
  .prose :global(a){color:var(--ds-color-accent-text);text-decoration:underline;}
  .prose :global(blockquote){margin:1em 0;padding:.3em 1em;border-inline-start:3px solid var(--ds-color-border-strong);color:var(--ds-color-muted);}
  .prose :global(hr){border:0;border-top:1px solid var(--ds-color-border);margin:1.5em 0;}
  .prose :global(pre),.raw{white-space:pre-wrap;overflow-wrap:anywhere;background:var(--ds-color-field);padding:14px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);font-size:.86em;line-height:1.6;}
  .prose :global(pre:has(.code-copy-btn)){padding-top:36px;}
  .prose :global(.code-copy-btn){position:absolute;top:6px;right:6px;font-size:var(--ds-font-caption);padding:2px 8px;border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);background:var(--ds-color-surface);color:var(--ds-color-text);}
  .prose :global(code){font-family:var(--ds-font-mono);}
  .prose :global(table){display:block;max-width:100%;overflow:auto;border-collapse:collapse;margin:1.2em 0;font-size:.92em;}
  .prose :global(th),.prose :global(td){padding:7px 10px;border:1px solid var(--ds-color-border);text-align:start;}
  .prose :global(th){background:var(--ds-color-hover);font-weight:650;}
  .raw{margin-top:12px;}
  .notice{padding:24px;color:var(--ds-color-muted);}
  @media(max-width:600px){.document{padding:20px 16px;font-size:var(--ds-font-chat)}}
</style>
