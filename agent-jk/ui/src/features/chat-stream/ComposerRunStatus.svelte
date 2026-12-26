<script lang="ts">
  import { ChevronDown, Pause, Play } from '@lucide/svelte';
  import { tick } from 'svelte';

  let { lap, paused, ontoggle, below = false }: {lap: number; paused: boolean; ontoggle: () => void; below?: boolean} = $props();
  let open = $state(false);
  let root: HTMLDivElement;
  let trigger = $state<HTMLButtonElement>();
  let action = $state<HTMLButtonElement>();
  let activeLap = 0;

  $effect(() => {
    if (lap !== activeLap) {
      activeLap = lap;
      open = false;
    }
  });
  async function toggle() {
    open = !open;
    if (open) {
      await tick();
      action?.focus();
    }
  }
  function close(restore = false) {
    open = false;
    if (restore) trigger?.focus();
  }
  function outside(event: PointerEvent) {
    if (open && event.target instanceof Node && !root.contains(event.target)) close();
  }
  function keydown(event: KeyboardEvent) {
    if (open && event.key === 'Escape') {
      event.preventDefault();
      event.stopPropagation();
      close(true);
    }
  }
</script>

<svelte:window onpointerdown={outside} />
<div class="working-status" bind:this={root} onfocusout={(event) => {
  if (event.relatedTarget instanceof Node && !root.contains(event.relatedTarget)) close();
}}>
  {#if lap}
    <button class="working-trigger" type="button" aria-label="Working display options" aria-expanded={open}
      data-composer-motion-toggle bind:this={trigger} onkeydown={keydown} onclick={toggle}>
      <span class="status-dot" aria-hidden="true"></span> Working <ChevronDown size={13} aria-hidden="true" />
    </button>
    {#if open}
      <div class="working-menu" class:below role="group" aria-label="Animation controls">
        <button type="button" bind:this={action} data-composer-motion-toggle onkeydown={keydown} onclick={() => {
          ontoggle();
          close(true);
        }}>
          {#if paused}<Play size={15} aria-hidden="true" /> Resume composer animation
          {:else}<Pause size={15} aria-hidden="true" /> Pause composer animation{/if}
        </button>
      </div>
    {/if}
  {:else}
    <span class="working-label" role="status"><span class="status-dot" aria-hidden="true"></span> Working</span>
  {/if}
</div>

<style>
  .working-status{position:relative;justify-self:start;min-width:0;max-width:100%;width:max-content;}
  .working-trigger,.working-label{display:inline-flex;align-items:center;gap:6px;min-height:24px;padding:2px 7px;color:var(--ds-color-muted);font-size:var(--ds-font-caption);line-height:1.2;border-radius:var(--ds-radius-control);}
  .working-trigger{cursor:pointer;}
  .working-trigger:hover,.working-trigger[aria-expanded="true"]{background:var(--ds-color-hover);color:var(--ds-color-text);}
  .status-dot{width:6px;height:6px;border-radius:50%;background:var(--ds-color-accent);flex:none;}
  .working-menu{position:absolute;z-index:30;inset-inline-start:0;inset-block-end:calc(100% + 4px);min-width:max-content;padding:4px;background:var(--ds-color-surface-raised);border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);box-shadow:var(--ds-shadow-popover);}
  .working-menu.below{inset-block-end:auto;inset-block-start:calc(100% + 4px);}
  .working-menu button{display:flex;align-items:center;gap:8px;min-height:34px;padding:6px 9px;font-size:var(--ds-font-control);color:var(--ds-color-text);border-radius:var(--ds-radius-control);}
  .working-menu button:hover{background:var(--ds-color-hover);}
  @media(max-width:600px), (max-width:1000px) and (max-height:500px){
    .working-trigger,.working-menu button{min-height:44px;}
  }
</style>
