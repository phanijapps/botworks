<script lang="ts">
  import { onDestroy } from 'svelte';
  import { Check, Copy, CircleAlert } from '@lucide/svelte';
  import { copyText } from '../../shared/clipboard';

  let { text }: { text: string } = $props();
  let feedback = $state<'copied' | 'failed' | ''>('');
  let pending = false;
  let mounted = true;
  let reset: ReturnType<typeof setTimeout> | undefined;
  const status = $derived(feedback === 'copied' ? 'Message copied' : feedback === 'failed' ? 'Could not copy message' : '');

  onDestroy(() => {
    mounted = false;
    clearTimeout(reset);
  });

  async function copy() {
    if (pending) return;
    pending = true;
    clearTimeout(reset);
    feedback = '';
    const copied = await copyText(text);
    pending = false;
    if (!mounted) return;
    feedback = copied ? 'copied' : 'failed';
    reset = setTimeout(() => { feedback = ''; }, copied ? 1600 : 4000);
  }
</script>

<span class="message-action">
  <button type="button" class="copy-message" class:failed={feedback === 'failed'} aria-label="Copy message"
    title={status || 'Copy message'} onclick={() => void copy()}>
    {#if feedback === 'copied'}<Check size={15} aria-hidden="true" />
    {:else if feedback === 'failed'}<CircleAlert size={15} aria-hidden="true" />
    {:else}<Copy size={15} aria-hidden="true" />{/if}
  </button>
  <span class="sr-only" role="status">{status}</span>
</span>

<style>
  .message-action { position: relative; display: inline-flex; flex: none; align-self: start; }
  .copy-message { display: grid; place-items: center; inline-size: 24px; block-size: 24px; padding: 0; color: var(--ds-color-muted); }
  .copy-message:hover, .copy-message:focus-visible { color: var(--ds-color-text); }
  .copy-message.failed { color: var(--ds-color-danger-text); }
</style>
