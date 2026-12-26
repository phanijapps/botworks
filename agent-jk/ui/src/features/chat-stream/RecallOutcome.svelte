<script lang="ts">
  // "Memories returned by recall" — the records a memory_recall call
  // returned, as chips with score and lanes (memory-browse). Per call,
  // matched by call id; an empty page says so; the raw text stays
  // available in the folded detail.
  import type { ReturnedHit } from './steps';
  let { hits }: { hits: ReturnedHit[] } = $props();
</script>

<div class="recall-outcome" aria-label="Memories returned by recall">
  {#if hits.length === 0}
    <p class="result ref">no memories matched</p>
  {:else}
    <p class="result ref">{hits.length} memor{hits.length === 1 ? 'y' : 'ies'} returned by recall:</p>
    <ul class="hits">
      {#each hits as h (h.id)}
        <li>
          <span class="content">{h.content}</span>
          <span class="meta">score {h.score.toFixed(2)}{#if h.lanes.length} · {h.lanes.join(', ')}{/if}</span>
        </li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  .hits { margin: 0; padding-left: 1.1rem; display: grid; gap: .25rem; font-size: .72rem; }
  .hits li { display: flex; flex-wrap: wrap; gap: .4rem; align-items: baseline; }
  .content { color: var(--ds-color-text); }
  .meta { color: var(--ds-color-muted); font-family: var(--ds-font-control); font-size: .68rem; }
</style>
