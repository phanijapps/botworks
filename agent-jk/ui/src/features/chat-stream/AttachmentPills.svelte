<script lang="ts">
  import { Paperclip, X } from '@lucide/svelte';
  let { items, label, remove }: {
    items: { key: string; name: string; href?: string; detail?: string; failed?: boolean }[];
    label: string;
    remove?: (key: string) => void;
  } = $props();
</script>

{#if items.length}
  <ul aria-label={label} class="attachment-pills">
    {#each items as item (item.key)}
      <li class:failed={item.failed}>
        {#if item.href}
          <a href={item.href} download={item.name} title={item.name}>
            <Paperclip size={14} aria-hidden="true" /><span>{item.name}</span>
          </a>
        {:else}
          <span class="file-label" title={item.detail ? `${item.name} · ${item.detail}` : item.name}>
            <Paperclip size={14} aria-hidden="true" /><span>{item.name}</span>
            {#if item.detail}<small>{item.detail}</small>{/if}
          </span>
          {#if remove}<button type="button" aria-label={`Remove ${item.name}`} onclick={() => remove?.(item.key)}><X size={14} aria-hidden="true" /></button>{/if}
        {/if}
      </li>
    {/each}
  </ul>
{/if}

<style>
  .attachment-pills { display: flex; flex-wrap: wrap; gap: var(--ds-space-2); min-inline-size: 0; margin: 0; padding: 0; list-style: none; }
  li { display: inline-flex; align-items: center; max-inline-size: 100%; min-inline-size: 0; border-radius: var(--ds-radius-pill); background: var(--ds-color-field); color: var(--ds-color-text); font-size: var(--ds-font-caption); }
  li.failed { color: var(--ds-color-danger-text); }
  a, .file-label { display: inline-flex; align-items: center; gap: var(--ds-space-1); min-inline-size: 0; min-block-size: 28px; padding-inline: var(--ds-space-2); }
  a { color: inherit; text-decoration: none; border-radius: inherit; }
  a:hover { background: var(--ds-color-accent-soft); text-decoration: underline; }
  a > span, .file-label > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  small { white-space: nowrap; }
  button { display: grid; place-items: center; padding: 0; inline-size: 28px; block-size: 28px; flex: none; }
</style>
