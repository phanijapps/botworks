<script lang="ts">
  import { Sparkles } from '@lucide/svelte';
  import CapabilityCard from './CapabilityCard.svelte';
  import { getHealth, type MemoryEmbeddingsHealth } from '../../../shared/api/client';

  // Semantic recall's state, read from the daemon's health
  // (memory-recall-embeddings D-E1): on or off, why, how many records
  // still lack an embedding, and — when off — the command that turns it
  // on. Read-only: setup is the operator's explicit act in a terminal.
  let open = $state(false);
  let embeddings = $state<MemoryEmbeddingsHealth | null>(null);
  let error = $state('');
  let loaded = $state(false);

  // Before the first read there is no verdict: unknown, never "off". A
  // collapsed card used to say "off" because it only read when expanded.
  const unknown = $derived(!embeddings);
  const on = $derived(embeddings?.producer === 'on');

  const reasonText = $derived(
    embeddings
      ? embeddings.reason === 'cold_cache'
        ? 'the embedding model is not fetched yet'
        : embeddings.reason === 'init_failed'
          ? 'the model or its runtime failed to load'
          : embeddings.reason === 'no_model'
            ? 'no embedding model is configured'
            : ''
      : ''
  );

  // load reads the producer; a failed read keeps the last good reading and
  // shows the error, so one dropped request never flips a live "on" to "off".
  async function load() {
    error = '';
    try {
      const h = await getHealth();
      embeddings = h.memory?.embeddings ?? null;
    } catch (e) {
      error = e instanceof Error ? e.message : String(e);
    } finally {
      loaded = true;
    }
  }

  // A runtime state, not a setting: read as soon as the card exists
  // (collapsed or not), again on every open, and every few seconds while the
  // producer is not on — it initialises after the server starts listening,
  // so the first read can legitimately say "not yet". No polling once on.
  $effect(() => {
    void load();
    if (on) return;
    const timer = setInterval(() => void load(), 5000);
    return () => clearInterval(timer);
  });
  $effect(() => {
    if (open) void load();
  });
</script>

<CapabilityCard
  icon={Sparkles}
  title="Semantic recall"
  description="Whether memory is embedded for meaning-based search"
  badge={unknown ? 'unknown' : on ? 'on' : 'off'}
  badgeTone={on ? 'ok' : unknown ? '' : 'warn'}
  summary={embeddings ? (on ? `${embeddings.model} · ${embeddings.pending} pending` : `off — ${reasonText}`) : 'reading the daemon…'}
  bind:open
>
  {#if error}
    <p class="muted" role="alert" style="font-size:var(--ds-font-nav)">Could not read the daemon's health: {error}</p>
  {:else if unknown}
    <p class="muted" style="font-size:var(--ds-font-nav)">
      This daemon's health does not report the memory producer (an older daemon).
    </p>
  {:else if embeddings}
    <dl class="kv">
      <dt>Producer</dt>
      <dd>{on ? 'on' : 'off'}</dd>
      <dt>Model</dt>
      <dd><code>{embeddings.model}</code></dd>
      <dt>Records awaiting an embedding</dt>
      <dd>{embeddings.pending}</dd>
      {#if !on && reasonText}
        <dt>Why</dt>
        <dd>{reasonText}</dd>
      {/if}
    </dl>
    {#if !on}
      <p class="muted" style="font-size:var(--ds-font-nav);margin-top:var(--ds-space-3)">
        To turn it on, run <code>zbot daemon setup</code> once (it fetches the model and its runtime under
        the daemon's home), then restart the daemon. The daemon itself never downloads.
      </p>
    {/if}
  {/if}
</CapabilityCard>
