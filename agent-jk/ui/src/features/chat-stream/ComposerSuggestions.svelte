<script lang="ts">
  import { Bot, BookOpen, ChevronRight, X } from '@lucide/svelte';
  import type { Suggestion } from './composer-commands';
  let { id, title, items, selected, onpick, onclose, status='', note='' }: {
    id:string;title:string;items:Suggestion[];selected:number;onpick:(key:string)=>void;onclose:()=>void;status?:string;note?:string;
  }=$props();
  $effect(()=>{
    const current=items[selected];
    if(current)document.getElementById(`${id}-${current.key}`)?.scrollIntoView({block:'nearest'});
  });
</script>
<section class="suggestions" aria-label={title}>
  <header><div><strong>{title}</strong>{#if note}<small>{note}</small>{/if}</div><button type="button" aria-label="Close suggestions" onclick={onclose}><X size={16}/></button></header>
  <ul {id} role="listbox" aria-label={title}>
    {#each items as item,index (item.key)}
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <li id={`${id}-${item.key}`} role="option" aria-selected={selected===index} class:selected={selected===index}
        tabindex="-1" onmousedown={event=>event.preventDefault()} onclick={()=>onpick(item.key)}>
        {#if item.kind==='agent'}<Bot size={17} aria-hidden="true"/>{:else}<BookOpen size={17} aria-hidden="true"/>{/if}
        <div class="label"><span>{item.name}</span>{#if item.secondary}<small>{item.secondary}</small>{/if}{#if item.description}<small class="description">{item.description}</small>{/if}</div>
        <ChevronRight size={14} aria-hidden="true"/>
      </li>
    {/each}
  </ul>
  {#if status}<p role="status">{status}</p>{/if}
</section>
<style>
.suggestions{position:absolute;inset-block-end:calc(100% + 6px);inset-inline-start:clamp(.75rem,3vw,2rem);width:min(420px,calc(100% - 24px));max-height:min(360px,calc(var(--workspace-visible-height,100dvh) - 100px));display:flex;flex-direction:column;z-index:26;overflow:hidden;background:var(--ds-color-surface-raised);border:1px solid var(--ds-color-border);border-radius:var(--ds-radius-control);box-shadow:var(--ds-shadow-popover);}
header{display:flex;align-items:center;justify-content:space-between;gap:8px;padding:6px 12px;border-bottom:1px solid var(--ds-color-border);flex:none;}
header div{display:grid;gap:3px;}
header button{display:grid;place-items:center;flex:none;width:32px;height:32px;border-radius:var(--ds-radius-control);color:var(--ds-color-muted);}
header button:hover{background:var(--ds-color-hover);}
header strong{font-size:var(--ds-font-nav);font-weight:var(--ds-weight-semibold);}
small{font-size:var(--ds-font-caption);color:var(--ds-color-muted);}
ul{min-height:0;overflow:auto;overscroll-behavior:contain;list-style:none;margin:0;padding:4px;}
li{display:flex;align-items:center;gap:10px;padding:7px 8px;border-radius:var(--ds-radius-control);min-height:44px;cursor:pointer;}
li :global(svg){flex:none;color:var(--ds-color-muted);}
li.selected,li:hover{background:var(--ds-color-hover);}
.label{display:grid;gap:2px;min-width:0;flex:1;}
.label span{font-size:var(--ds-font-nav);font-weight:var(--ds-weight-semibold);overflow-wrap:anywhere;}
.description{overflow:hidden;text-overflow:ellipsis;white-space:nowrap;}
p{margin:0;padding:12px;color:var(--ds-color-muted);font-size:var(--ds-font-nav);}
@media(max-width:800px),(max-width:1000px) and (max-height:500px){.suggestions{inset-inline:8px;width:auto;max-height:min(290px,calc(var(--workspace-visible-height,100dvh) - 165px));}li{min-height:48px;}header button{width:44px;height:44px;}}
@media(max-width:1000px) and (max-height:500px){.suggestions{max-height:calc(var(--workspace-visible-height,100dvh) - 190px);}}
</style>
