<script lang="ts">
  import { Volume2, Pause, Play, Square, LoaderCircle } from '@lucide/svelte';
  import { onDestroy } from 'svelte';
  import { speechPlayer } from '../../shared/speech-player.svelte';
  let { sessionId, messageId, onsettings }: { sessionId: string; messageId: string; onsettings?: () => void } = $props();
  const key = $derived(`${sessionId}:${messageId}`);
  const active = $derived(speechPlayer.key === key);
  const state = $derived(active ? speechPlayer.state : 'idle');
  onDestroy(() => { if (speechPlayer.key === key) speechPlayer.stop(); });
</script>
<div class="read-aloud" class:active={active}>
  {#if state === 'preparing'}
    <span role="status"><LoaderCircle size={15} /> Preparing audio…</span>
    <button type="button" aria-label="Cancel speech" onclick={speechPlayer.stop}><Square size={15}/></button>
  {:else if state === 'playing' || state === 'paused'}
    {#if state === 'playing'}
      <button type="button" aria-label="Pause speech" onclick={() => void speechPlayer.pause()}><Pause size={16}/></button>
    {:else}
      <button type="button" aria-label="Resume speech" onclick={() => void speechPlayer.resume()}><Play size={16}/></button>
    {/if}
    <span role="status">{state === 'paused' ? 'Paused' : 'Reading aloud'} {speechPlayer.progress}</span>
    <button type="button" aria-label="Stop speech" onclick={speechPlayer.stop}><Square size={15}/></button>
  {:else}
    <button type="button" class="speak" aria-label="Read aloud" title="Read aloud using local voice" onclick={() => void speechPlayer.read(sessionId,messageId)}><Volume2 size={16}/><span>Read aloud</span></button>
    {#if state === 'failed'}<span class="speech-error" role="status">{speechPlayer.error}</span>{#if onsettings}<button type="button" onclick={onsettings}>Speech settings</button>{/if}{/if}
  {/if}
</div>
<style>
  .read-aloud { display:flex;align-items:center;gap:4px;flex-wrap:wrap;min-width:0;color:var(--ds-color-muted);font-size:var(--ds-font-caption); }
  .read-aloud button { display:inline-flex;align-items:center;justify-content:center;gap:5px;min-height:28px;min-width:28px;padding:4px 6px;border-radius:var(--ds-radius-control); }
  .read-aloud button:hover,.read-aloud button:focus-visible { background:var(--ds-color-hover);color:var(--ds-color-text); }
  .read-aloud span[role="status"] { display:inline-flex;align-items:center;gap:4px; }
  .speech-error { color:var(--ds-color-danger-text);overflow-wrap:anywhere; }
  @media (max-width:800px),(pointer:coarse) { .read-aloud button{min-height:44px;min-width:44px} }
</style>
