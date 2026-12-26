<script lang="ts">
  // A single-pointer alternative to dragging the separator (WCAG 2.5.7):
  // a disclosure with Narrower / Wider / Reset. Clicks alone walk the
  // panel's whole range; Escape closes and returns focus to the trigger;
  // focus leaving the group closes it. (workspace-panels, gate G5)
  import { UnfoldHorizontal } from '@lucide/svelte';
  import { tick } from 'svelte';
  let { label, onnarrower, onwider, onreset }: {
    /** The panel's name, e.g. "Resize left sidebar". */
    label: string;
    onnarrower: () => void;
    onwider: () => void;
    onreset: () => void;
  } = $props();
  let open = $state(false);
  let wrap: HTMLDivElement;
  let trigger: HTMLButtonElement;
  // svelte-ignore state_referenced_locally (the label is constant per instance)
  const id = `resize-menu-${label.toLowerCase().replace(/[^a-z]+/g, '-')}`;
  async function close(restoreFocus: boolean) {
    open = false;
    if (restoreFocus) { await tick(); trigger?.focus(); }
  }
  function onkey(event: KeyboardEvent) {
    if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); void close(true); }
  }
  function onfocusout(event: FocusEvent) {
    // Focus left the group (clicked elsewhere, or the window lost focus):
    // close the popover.
    const next = event.relatedTarget as Node | null;
    if (open && (!next || !wrap.contains(next))) open = false;
  }
</script>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<!-- (the wrapper only listens for Escape and focus leaving; the popover carries role=group) -->
<div class="resize-menu" bind:this={wrap!} onkeydown={onkey} onfocusout={onfocusout}>
  <button bind:this={trigger!} class="icon-button" aria-label={label} title={label} aria-expanded={open} aria-controls={open ? id : undefined} onclick={() => (open = !open)}><UnfoldHorizontal size={16} /></button>
  {#if open}
    <div {id} class="resize-pop" role="group" aria-label={label}>
      <button onclick={() => onnarrower()}>Narrower</button>
      <button onclick={() => onwider()}>Wider</button>
      <button onclick={() => { onreset(); void close(true); }}>Reset width</button>
    </div>
  {/if}
</div>

<style>
  .resize-menu { position: relative; display: inline-flex; }
  .resize-pop { position: absolute; top: calc(100% + 4px); right: 0; z-index: 20; display: grid; min-width: 9rem; padding: 4px; border: 1px solid var(--ds-color-border); border-radius: 8px; background: var(--ds-color-surface); color: var(--ds-color-text); box-shadow: var(--ds-shadow-popover); }
  .resize-pop button { text-align: left; padding: 6px 10px; min-height: 32px; border-radius: 6px; font-size: 0.8125rem; white-space: nowrap; }
</style>
