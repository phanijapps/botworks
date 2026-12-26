<script lang="ts">
  import { tick } from 'svelte';
  import { Maximize2, Copy, Download, X, Folder, Ellipsis } from '@lucide/svelte';
  import { saveSessionOutput, type AgentSurface } from '../../api/client';
  import { copyText } from '../../clipboard';
  import { exportResult, resultText, resultTitle } from './result-output';
  import { floatNativeResult } from '../../platform/desktop';
  import ResultCard from './ResultCard.svelte';

  let { surface, compact = false, sessionId, messageId, ward }: { surface: AgentSurface; compact?: boolean; sessionId?: string; messageId?: string; ward?: string } = $props();
  let opened = $state(false);
  let opener = $state<HTMLButtonElement>();
  let closer = $state<HTMLButtonElement>();
  let copied = $state('');
  let more = $state(false);
  let saving = $state(false);
  let saveStatus = $state('');
  async function save() {
    if (!sessionId || !messageId || !ward || saving) return;
    saving = true;
    try { saveStatus = `Saved to ${await saveSessionOutput(sessionId, messageId)}`; }
    catch (error) { saveStatus = error instanceof Error ? error.message : 'Could not save the result.'; }
    finally { saving = false; }
  }
  async function open() {
    if (sessionId && messageId && floatNativeResult({sessionId,messageId,ward})) return;
    opened = true;
    await tick(); closer?.focus();
  }
  async function close() { opened = false; await tick(); opener?.focus(); }
  async function copy() { copied = await copyText(resultText(surface)) ? 'Copied' : 'Copy failed'; }
</script>
<div class="result-actions" class:compact>
  <button class="action" type="button" bind:this={opener} onclick={open}><Maximize2 size={14} /> {compact ? 'Float result' : 'Open result'}</button>
  {#if !compact || more}<button class="action secondary-action" type="button" onclick={copy}><Copy size={14} /> {copied || 'Copy result'}</button>
  <button class="action secondary-action" type="button" onclick={() => exportResult(surface)}><Download size={14} /> Export</button>
  {#if sessionId && messageId && ward}<button class="action" type="button" disabled={saving} onclick={() => void save()}><Folder size={14} /> {saving ? 'Saving…' : 'Save to workspace'}</button>{/if}
  {/if}
  {#if compact}<button class="action" aria-expanded={more} aria-label="More result actions" onclick={()=>more=!more}><Ellipsis size={16}/></button>{/if}
  {#if saveStatus}<small role="status">{saveStatus}</small>{/if}
</div>
{#if opened}
  <div class="floating-result" role="dialog" tabindex="-1" aria-label={resultTitle(surface)} onkeydown={event=>{if(event.key==='Escape'){event.stopPropagation();void close();}}}>
    <div class="result-preview">
      <header><h2>{resultTitle(surface)}</h2><button class="icon-button" aria-label="Close result" bind:this={closer} onclick={close}><X size={18} /></button></header>
      <ResultCard {surface} />
    </div>
  </div>
{/if}
<style>
  .result-actions { display: flex; flex-wrap: wrap; gap: var(--ds-space-1); margin-block: var(--ds-space-1); color: var(--ds-color-muted); }
  .action { display: inline-flex; align-items: center; gap: var(--ds-space-1); min-height: var(--ds-control-compact); padding: var(--ds-space-1) var(--ds-space-2); font-size: var(--ds-font-caption); border-radius: var(--ds-radius-control); }
  .action:hover { background: var(--ds-color-hover); color: var(--ds-color-text); }
  .result-preview { padding: var(--ds-space-4); max-height: 88dvh; overflow: auto; }
  header { display: flex; align-items: center; justify-content: space-between; gap: var(--ds-space-2); }
  h2 { font-size: var(--ds-font-dialog); }
  .result-actions {gap:5px;font-size:11px}
  .action{font-size:calc(11px * var(--ds-type-scale));min-height:32px;padding:4px 7px;color:var(--ds-color-accent-text)}
  .compact .secondary-action {font-size:11px;gap:4px;padding:3px;min-height:24px}
  .compact .secondary-action:hover,.compact .secondary-action:focus-visible{font-size:11px;gap:4px}
  .floating-result{position:fixed;right:24px;bottom:24px;width:min(360px,calc(100vw - 32px));max-height:min(500px,85vh);overflow:auto;z-index:45;background:var(--ds-color-surface-raised);border:1px solid var(--ds-color-border);border-radius:12px;box-shadow:var(--ds-shadow-popover)}
  .floating-result .result-preview{padding:14px}
</style>
