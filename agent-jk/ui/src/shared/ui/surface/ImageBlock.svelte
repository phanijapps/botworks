<script lang="ts">
  import type { components } from '../../api/schema';

  let { image, source, title }: { image: components['schemas']['SurfaceImage']; source: string; title: string } = $props();
  let failed = $state(false);
  let dialog = $state<HTMLDialogElement>();
  let open = $state(false);

  function openImage() {
    dialog?.showModal();
    open = true;
  }
</script>

{#if failed}
  <p role="status">Image unavailable. {image.alt}</p>
{:else}
  <figure>
    <div class="image">
      <img src={source} alt={image.alt} loading="lazy" onerror={() => { failed = true; }} />
      {#each image.pins ?? [] as pin, index}
        <span class="pin" aria-hidden="true" style:left={100 * pin.x + '%'} style:top={100 * pin.y + '%'}>{index + 1}</span>
      {/each}
    </div>
    {#if image.pins?.length}
      <ol aria-label="Image annotations">
        {#each image.pins as pin}<li>{pin.label}</li>{/each}
      </ol>
    {/if}
  </figure>
  <button type="button" class="studio-btn" onclick={openImage}>Open full size</button>
  <dialog bind:this={dialog} aria-label={title + ' original image'} onclose={() => { open = false; }}>
    <div class="viewer">
      <form method="dialog"><button type="submit" class="studio-btn">Close image</button></form>
      {#if open}<img src={source} alt={image.alt} />{/if}
    </div>
  </dialog>
{/if}

<style>
  figure { margin: 0 0 var(--ds-space-2); min-width: 0; }
  .image { position: relative; inline-size: fit-content; max-inline-size: 100%; }
  img { display: block; max-inline-size: 100%; block-size: auto; border-radius: var(--ds-radius-sm); }
  .image img { max-block-size: 18rem; }
  .pin { position: absolute; transform: translate(-50%, -50%); display: grid; place-items: center;
    inline-size: 1.35rem; block-size: 1.35rem; border: 1px solid var(--ds-color-border-strong);
    border-radius: 50%; background: var(--ds-color-surface); color: var(--ds-color-text); font-weight: 600; }
  ol { margin: var(--ds-space-2) 0 0; padding-inline-start: var(--ds-space-5); }
  dialog { max-inline-size: min(90vw, 74rem); max-block-size: 90vh; color: var(--ds-color-text);
    background: var(--ds-color-surface); padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-md); }
  .viewer { display: grid; gap: var(--ds-space-3); justify-items: end; }
</style>
