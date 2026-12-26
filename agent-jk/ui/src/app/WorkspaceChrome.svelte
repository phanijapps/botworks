<script lang="ts">
  import { Maximize2, Minimize2, Pin, Minus, Square, X, ChevronDown, Waypoints } from '@lucide/svelte';
  import { brand } from '../shared/brand.generated';
  import { isDesktopWindow, nativeWindowAction, nativeDrag, openNativeGraph, type WorkspaceMode } from '../shared/platform/desktop';
  let { mode, onchange, onreset, onskills, onnavigate }: { mode: WorkspaceMode; onchange: (mode: WorkspaceMode) => void; onreset: () => void; onskills: () => void; onnavigate: () => void } = $props();
  let menu = $state(false);
  let pinned = $state(false);
  const native = isDesktopWindow();
  function change(next: WorkspaceMode) { menu = false; onchange(next); }
  function toggleMenu() { if(mode==='pocket'||mode==='monitor'){ change('focus'); return; } menu=!menu; }
  function pin() { pinned = !pinned; nativeWindowAction(pinned ? 'pin' : 'unpin'); }
</script>
<header role="group" class="workspace-brand" class:pocket={mode==='pocket'} aria-label="Botworks window controls">
  <button class="mark" aria-label="Window modes" aria-expanded={menu} onclick={toggleMenu}><img src="/icon-192.png" alt="" /></button>
  <button class="word" aria-label="Choose workspace mode" aria-expanded={menu} onclick={toggleMenu}>{brand.name.toLowerCase()}<span>.</span></button>
  <div class="drag" onpointerdown={nativeDrag} role="presentation"><span></span></div>
  <div class="actions">
    {#if native}<button type="button" aria-label="Keep on top" title="Keep on top" aria-pressed={pinned} onclick={pin}><Pin size={16}/></button>{/if}
    {#if native}<button type="button" aria-label="Knowledge graph" title="Knowledge graph" onclick={() => openNativeGraph()}><Waypoints size={16}/></button>{/if}
    {#if native}
      <button type="button" aria-label={mode==='workbench'?'Contract window':'Expand window'} title={mode==='workbench'?'Contract window':'Expand window'} onclick={()=>change(mode==='workbench'?'focus':'workbench')}>
        {#if mode==='workbench'}<Minimize2 size={16}/>{:else}<Maximize2 size={16}/>{/if}
      </button>
    {/if}
    {#if native}
      <i></i><button type="button" title="Minimize" aria-label="Minimize window" onclick={()=>nativeWindowAction('minimize')}><Minus size={16}/></button>
      <button type="button" title="Maximize or restore" aria-label="Maximize or restore window" onclick={()=>nativeWindowAction('maximize')}><Square size={14}/></button>
      <button class="close" type="button" title="Close" aria-label="Close window" onclick={()=>nativeWindowAction('close')}><X size={16}/></button>
    {:else}
      <button type="button" aria-label="Choose workspace mode" title="Choose workspace mode" onclick={toggleMenu}><ChevronDown size={15}/></button>
    {/if}
  </div>
  {#if menu}
    <div class="modes" role="group" aria-label="Workspace modes">
      {#each ['pocket','focus','workbench','monitor'] as item}
        <button type="button" aria-pressed={mode===item} onclick={()=>change(item as WorkspaceMode)}>{item[0].toUpperCase()+item.slice(1)}</button>
      {/each}
      <button type="button" onclick={()=>{onnavigate();menu=false;}}>Toggle navigation</button>
      <button type="button" onclick={()=>{onskills();menu=false;}}>Skills</button>
      <button type="button" onclick={()=>{onreset();menu=false;}}>Restore Botworks defaults</button>
    </div>
  {/if}
</header>
<style>
  .workspace-brand{position:relative;display:flex;align-items:center;gap:8px;padding:5px 10px;height:45px;flex:none;background:var(--ds-color-rail-background);color:var(--ds-color-navigation-text);z-index:20}
  .workspace-brand.pocket{height:30px}
  .mark{display:grid;place-items:center;padding:0;border-radius:6px;min-height:30px}.mark img{width:28px;height:28px}
  .pocket .mark{display:none}
  .word{min-height:24px;font-size:calc(15px * var(--ds-type-scale));font-weight:720;letter-spacing:-.02em;padding:0;white-space:nowrap}
  .word span{color:var(--ds-color-rail-selected)}
  .pocket .word{font-size:12px}
  .drag{flex:1;height:100%;min-width:0;display:grid;place-items:center;cursor:move;--wails-draggable:drag}
  .drag span{width:45px;max-width:90%;height:4px;border-radius:5px;background:var(--ds-color-navigation-border)}
  .actions{display:flex;gap:2px;align-items:center}
  .actions button{width:29px;height:29px;display:grid;place-items:center;border-radius:7px}
  .pocket .actions button{width:24px;height:24px}
  .actions button:hover,.mark:hover{background:var(--ds-color-navigation-hover)}
  .actions button[aria-pressed=true]{color:var(--ds-color-rail-selected)}
  .actions .close:hover{background:var(--ds-color-danger-text);color:var(--ds-color-on-danger)}
  .actions i{height:19px;width:1px;background:var(--ds-color-navigation-border);margin:0 3px}
  .modes{position:absolute;top:calc(100% + 4px);left:10px;display:grid;padding:6px;background:var(--ds-color-surface-raised);color:var(--ds-color-text);box-shadow:var(--ds-shadow-popover);border:1px solid var(--ds-color-border);border-radius:8px;z-index:30}
  .modes button{padding:7px 12px;text-align:left;border-radius:6px;font-size:var(--ds-font-nav)}
  .modes button:hover,.modes button[aria-pressed=true]{background:var(--ds-color-hover)}
  @media(max-width:460px){.actions button{width:26px}.drag span{width:28px}}
</style>
