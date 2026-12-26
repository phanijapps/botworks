<script lang="ts">
  import { onMount } from 'svelte';
  import type { Snippet } from 'svelte';
  let { label, kind = 'settings', compact = false, fullOnNarrow = false, onclose, children }: {
    label: string; kind?: 'settings' | 'left' | 'right' | 'sheet' | 'dialog'; compact?: boolean; fullOnNarrow?: boolean; onclose: () => void; children: Snippet;
  } = $props();
  let dialog: HTMLDialogElement;
  onMount(() => {
    const active = document.activeElement as HTMLElement | null;
    const opener = active && active !== document.body ? active : document.querySelector<HTMLElement>('[aria-label="Toggle left sidebar"]');
    dialog.showModal();
    return () => { dialog.close(); opener?.focus({ preventScroll: true }); };
  });
  function trapFocus(event: KeyboardEvent) {
    if (event.key !== 'Tab' || !(event.target instanceof Element) || event.target.closest('dialog') !== dialog) return;
    const controls = [...dialog.querySelectorAll<HTMLElement>('button:not(:disabled), input:not(:disabled), select:not(:disabled), textarea:not(:disabled), a[href], details > summary, [tabindex="0"]')].filter(el => el.getClientRects().length > 0);
    const first = controls[0];
    const last = controls.at(-1);
    if (event.shiftKey && document.activeElement === first) { event.preventDefault(); last?.focus(); }
    else if (!event.shiftKey && document.activeElement === last) { event.preventDefault(); first?.focus(); }
  }
</script>

<dialog bind:this={dialog!} aria-label={label} class:settings={kind === 'settings'} class:left={kind === 'left'} class:right={kind === 'right'} class:sheet={kind === 'sheet'} class:card-dialog={kind === 'dialog'} class:compact class:full-on-narrow={fullOnNarrow} onkeydown={trapFocus} oncancel={(event) => { event.preventDefault(); onclose(); }} onclick={(event) => { if (event.target === dialog) { const rect = dialog.getBoundingClientRect(); if (event.clientX < rect.left || event.clientX > rect.right || event.clientY < rect.top || event.clientY > rect.bottom) onclose(); } }}>
  <div class="modal-body">{@render children()}</div>
</dialog>

<style>
  dialog { padding: 0; color: var(--ds-color-text); background: var(--ds-color-background); border: 1px solid var(--ds-color-border); max-width: none; max-height: none; overflow: hidden; }
  dialog::backdrop { background: var(--ds-color-overlay); }
  .settings { width: calc(100vw - 4rem); height: calc(100dvh - 4rem); margin: auto; border-radius: var(--ds-radius-dialog); }
  .card-dialog { width: min(56rem, calc(100vw - 1.5rem)); max-height: calc(100dvh - 1.5rem); margin: auto; background: var(--ds-color-surface-raised); border-radius: var(--ds-radius-dialog); box-shadow: var(--ds-shadow-popover); }
  .card-dialog.compact { width: min(33rem, calc(100vw - 1.5rem)); }
  .modal-body { height: 100%; min-height: 0; }
  /* A content-sized card cannot resolve a percentage height against itself in WebKit. */
  .card-dialog .modal-body { height: auto; }
  .left, .right { width: min(300px, calc(100vw - 2rem)); height: 100dvh; margin: 0; }
  .right { margin-left: auto; }
  .sheet { width: 100%; height: min(42rem, 85dvh); margin: auto 0 0; border-radius: var(--ds-radius-dialog) var(--ds-radius-dialog) 0 0; }
  @media (max-width:800px), (max-width:1000px) and (max-height:500px) {
    .card-dialog.full-on-narrow { width:100vw;height:var(--workspace-visible-height,100dvh);max-height:var(--workspace-visible-height,100dvh);margin:0;border:0;border-radius:0; }
    .left, .right, .settings { width:100vw;height:var(--workspace-visible-height,100dvh);max-width:100%;margin:0;border:0;border-radius:0; }
  }
</style>
