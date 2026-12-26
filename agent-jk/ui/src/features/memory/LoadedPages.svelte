<script lang="ts">
  import { PAGE_SIZE } from './workspace-reads';
  let { total, page, onchange }: { total: number; page: number; onchange: (page: number) => void } = $props();
</script>

{#if total > PAGE_SIZE}
  <nav aria-label="Loaded results pages">
    <button type="button" disabled={page === 0} onclick={() => onchange(page - 1)}>Previous</button>
    <span role="status">{page * PAGE_SIZE + 1}–{Math.min((page + 1) * PAGE_SIZE, total)} of {total} loaded</span>
    <button type="button" disabled={(page + 1) * PAGE_SIZE >= total} onclick={() => onchange(page + 1)}>Next</button>
  </nav>
{/if}

<style>
  nav { display: flex; align-items: center; gap: .8rem; flex-wrap: wrap; }
  button { font: inherit; padding: .35rem .65rem; color: var(--ds-color-text); background: var(--ds-color-field); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
  button:disabled, span { color: var(--ds-color-muted); }
</style>
