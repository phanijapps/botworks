<script lang="ts">
  import { onMount, tick } from 'svelte';
  import { ChevronLeft } from '@lucide/svelte';
  import AgentForm from './AgentForm.svelte';
  import { getAgent, type AgentDetail } from '../../shared/api/client';

  let { agentName, onreturn, onsaved }: {
    agentName?: string;
    onreturn: () => void;
    onsaved: () => Promise<void>;
  } = $props();

  let agent = $state<AgentDetail>();
  let error = $state('');
  let loading = $state(false);
  let canRetry = $state(false);
  let shell: HTMLElement;
  let disposed = false;

  onMount(() => {
    void load();
    return () => { disposed = true; };
  });

  async function load() {
    void tick().then(() => shell?.focus());
    if (!agentName) {
      error = 'This chat has no agent to configure.';
      return;
    }
    loading = true;
    error = '';
    const result = await getAgent(agentName);
    if (disposed) return;
    loading = false;
    if (result.ok && result.data.type === 'ward') {
      agent = result.data;
      await tick();
      shell?.querySelector<HTMLElement>('button')?.focus();
    } else {
      error = result.ok || result.code === 'not_found' ? 'This agent is no longer available.' : result.error;
      canRetry = !result.ok && result.code !== 'not_found';
    }
  }

  async function saved() {
    await onsaved();
    if (!disposed) onreturn();
  }
</script>

<section bind:this={shell} class="workspace-page" class:authoring-page={!!agent} aria-label="Agent configuration" tabindex="-1">
  {#if agent}
    <AgentForm initial={agent} fromChat oncancel={onreturn} onsaved={saved} />
  {:else}
    <button type="button" class="directory-back" onclick={onreturn}><ChevronLeft size={16} aria-hidden="true" /> Back to chat</button>
    <header class="workspace-page-head"><h1>Configure agent</h1></header>
    {#if loading}<p class="muted" role="status">Loading agent…</p>{/if}
    {#if error}<p role="alert">{error}</p>{/if}
    {#if canRetry && !loading}<div><button type="button" class="studio-btn" onclick={() => void load()}>Retry</button></div>{/if}
  {/if}
</section>

<style>
  .authoring-page { align-content: stretch; overflow: hidden; }
</style>
