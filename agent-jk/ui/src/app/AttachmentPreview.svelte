<script lang="ts">
  import { onMount } from 'svelte';
  import { X, Download } from '@lucide/svelte';
  import { readChatAttachment, chatAttachmentDownload, type ChatAttachment } from '../shared/api/client';
  import Modal from '../shared/ui/Modal.svelte';
  let { sessionId, file, onclose }: { sessionId: string; file: ChatAttachment; onclose: () => void } = $props();
  let loading = $state(true);
  let content = $state('');
  let image = $state('');
  let notice = $state('');
  onMount(() => {
    const controller = new AbortController();
    const ext = file.name.split('.').at(-1)?.toLowerCase();
    const imageType = ({ png: 'image/png', jpeg: 'image/jpeg', jpg: 'image/jpeg', webp: 'image/webp' } as Record<string, string>)[ext ?? ''];
    const textual = ['txt', 'md', 'csv', 'tsv', 'json', 'log', 'yaml', 'yml'].includes(ext ?? '');
    if (!imageType && !textual || file.size > 8 * 1024 * 1024) {
      loading = false;
      notice = 'Download this file to open it with a local app.';
      return;
    }
    void readChatAttachment(sessionId, file.id, controller.signal).then(async blob => {
      if (controller.signal.aborted) return;
      if (blob.size > 8 * 1024 * 1024) { notice = 'This file is too large for an in-app preview.'; return; }
      if (imageType) image = URL.createObjectURL(new Blob([blob], { type: imageType }));
      else content = await blob.text();
    }).catch(() => { if (!controller.signal.aborted) notice = 'Could not load the preview. Try downloading the file.'; }).finally(() => { loading = false; });
    return () => { controller.abort(); if (image) URL.revokeObjectURL(image); };
  });
</script>
<Modal label={file.name} kind="dialog" onclose={onclose}>
  <div class="preview">
    <header><h2>{file.name}</h2><a class="studio-btn" href={chatAttachmentDownload(sessionId, file.id)} download={file.name}><Download size={15} /> Download</a><button class="icon-button" aria-label="Close file preview" onclick={onclose}><X size={18} /></button></header>
    {#if loading}<p role="status">Loading file…</p>{:else if notice}<p class="muted">{notice}</p>{:else if image}<img src={image} alt={file.name} />{:else}<pre>{content || 'Empty file'}</pre>{/if}
  </div>
</Modal>
<style>
  .preview { padding: var(--ds-space-4); max-height: 88dvh; overflow: auto; }
  header { display: flex; align-items: center; gap: var(--ds-space-2); margin-bottom: var(--ds-space-4); }
  h2 { flex: 1; min-width: 0; overflow-wrap: anywhere; font-size: var(--ds-font-dialog); }
  img { max-width: 100%; max-height: 70dvh; object-fit: contain; }
  pre { white-space: pre-wrap; overflow-wrap: anywhere; font-size: var(--ds-font-nav); }
</style>
