<script lang="ts">
  let { handle, ward, model, override, onconfigure }: {
    handle: string;
    ward?: string | null;
    model?: string;
    override?: boolean;
    onconfigure?: () => void;
  } = $props();
</script>

<footer class="agent-status" aria-label="Agent chat status">
  <div class="metadata">
    <code class="handle">${handle}</code>
    {#if ward}<span><small>Ward</small> {ward}</span>{/if}
    {#if model}<span><small>{override ? 'Model override' : 'Model pin'}</small> {model}</span>{/if}
  </div>
  {#if onconfigure}
    <button type="button" id="configure-chat-agent" class="studio-btn" onclick={onconfigure}>Configure</button>
  {/if}
</footer>

<style>
  .agent-status {
    grid-row: 4;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--ds-space-1) var(--ds-space-3);
    min-width: 0;
    padding: var(--ds-space-1) var(--chat-trailing-inset) var(--ds-space-1) var(--chat-leading-inset);
    border-block-start: 1px solid var(--ds-color-border-subtle);
    font-size: var(--ds-font-caption);
    color: var(--ds-color-text);
  }
  .metadata {
    flex: 1 1 12rem;
    min-width: 0;
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--ds-space-1) var(--ds-space-3);
    overflow-wrap: anywhere;
  }
  .metadata small { font: inherit; color: var(--ds-color-muted); }
  .handle { font-family: var(--ds-font-mono); }
  .agent-status button { min-height: var(--ds-control-compact); margin-inline-start: auto; }
</style>
