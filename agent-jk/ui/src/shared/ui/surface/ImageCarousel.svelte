<script lang="ts">
  import { ChevronLeft, ChevronRight } from '@lucide/svelte';
  import type { components } from '../../api/schema';
  import { surfaceImageURL } from '../../api/client';
  import ImageBlock from './ImageBlock.svelte';

  let { blocks, messageId, preview }: {
    blocks: components['schemas']['SurfaceComponent'][];
    messageId: string;
    preview: boolean;
  } = $props();

  let index = $state(0);
  let selected = $derived(Math.min(index, blocks.length - 1));
  let block = $derived(blocks[selected]);
  const source = (id: string) => preview ? '/icon-192.png' : surfaceImageURL(messageId, id);

  function navigate(event: KeyboardEvent) {
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return;
    switch (event.key) {
      case 'ArrowLeft': index = Math.max(0, selected - 1); break;
      case 'ArrowRight': index = Math.min(blocks.length - 1, selected + 1); break;
      case 'Home': index = 0; break;
      case 'End': index = blocks.length - 1; break;
      default: return;
    }
    event.preventDefault();
  }
</script>

<section aria-label="Image gallery">
  <div class="navigation" role="group" aria-label="Image controls">
    <button type="button" class="studio-btn" aria-label="Previous image" aria-disabled={selected === 0} onkeydown={navigate}
      onclick={() => { index = Math.max(0, selected - 1); }}><ChevronLeft size={16} /></button>
    <span class="position" aria-live="polite">{selected + 1} of {blocks.length}</span>
    <button type="button" class="studio-btn" aria-label="Next image" aria-disabled={selected === blocks.length - 1} onkeydown={navigate}
      onclick={() => { index = Math.min(blocks.length - 1, selected + 1); }}><ChevronRight size={16} /></button>
    <div class="thumbnails" role="group" aria-label="Image thumbnails">
      {#each blocks as thumbnail, i (thumbnail.id)}
        <button type="button" class="thumbnail" aria-label={`Show image ${i + 1}: ${thumbnail.title}`}
          aria-pressed={i === selected} onkeydown={navigate} onclick={() => { index = i; }}>
          <img src={source(thumbnail.id)} alt="" loading="lazy" />
        </button>
      {/each}
    </div>
  </div>
  {#if block?.image}
    {#key block.id}
      <h3>{block.title}</h3>
      <ImageBlock image={block.image} title={block.title ?? 'Image'} source={source(block.id)} />
      {#if block.text}<p>{block.text}</p>{/if}
    {/key}
  {/if}
</section>

<style>
  section { min-width: 0; }
  .navigation { display: flex; align-items: center; gap: var(--ds-space-2); flex-wrap: wrap; margin-block-end: var(--ds-space-3); }
  .position { color: var(--ds-color-muted); min-inline-size: 5ch; text-align: center; font-variant-numeric: tabular-nums; }
  [aria-disabled="true"] { opacity: .5; cursor: default; }
  .thumbnails { display: flex; gap: var(--ds-space-2); flex-wrap: wrap; }
  .thumbnail { display: grid; place-items: center; inline-size: 2.75rem; block-size: 2.25rem;
    overflow: hidden; border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-sm);
    background: var(--ds-color-surface); cursor: pointer; }
  .thumbnail[aria-pressed="true"] { border-color: var(--ds-color-accent-text); }
  .thumbnail img { inline-size: 100%; block-size: 100%; object-fit: cover; }
  h3 { font-size: var(--ds-font-body); font-weight: 600; margin-block-end: var(--ds-space-2); }
  p { margin-block: var(--ds-space-2); overflow-wrap: anywhere; }
</style>
