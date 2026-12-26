<script lang="ts">
  import { onDestroy, untrack } from 'svelte';
  import { brand } from '../shared/brand.generated';
  import { syncChatMessages, type ChatMessage } from '../shared/api/client';
  import { closeNativeResult, type FloatingResultReference } from '../shared/platform/desktop';
  import ResultCard from '../shared/ui/surface/ResultCard.svelte';
  import ResultActions from '../shared/ui/surface/ResultActions.svelte';
  import { X } from '@lucide/svelte';
  let { token }: { token: string } = $props();
  let reference = $state<FloatingResultReference>();
  let result = $state<ChatMessage>();
  let error = $state('');
  let generation = 0;
  const channel = new BroadcastChannel('botworks-result:'+untrack(()=>token));
  channel.onmessage = async event => {
    const returned = event.data?.returned as FloatingResultReference | undefined;
    if (returned && reference?.sessionId===returned.sessionId && reference?.messageId===returned.messageId) { closeNativeResult(token,true); return; }
    const next = event.data as FloatingResultReference;
    if (!next || typeof next.sessionId !== 'string' || typeof next.messageId !== 'string') return;
    const current = ++generation;
    reference = next; result = undefined; error = '';
    try {
      let cursor=0;
      for (;;) {
        const page = await syncChatMessages(cursor, 200, next.sessionId);
        if (current!==generation) return;
        const found = page.messages.find(item=>item.id===next.messageId && item.surface);
        if(found){result=found;break;}
        if(!page.truncated){error='Result is no longer available.';break;}
        cursor=page.nextCursor;
      }
    } catch { if(current===generation) error='Could not load result.'; }
  };
  channel.postMessage('ready');
  onDestroy(()=>channel.close());
</script>
<div class="floating-window">
  <header><img src="/icon-192.png" alt="" /><strong>{brand.name} · Result</strong><button aria-label="Close floating result" onclick={()=>closeNativeResult(token)}><X size={17}/></button></header>
  <main>
    {#if result?.surface}<ResultCard surface={result.surface}/><button class="return" onclick={()=>{ if(reference) channel.postMessage({return:reference}); }}>Open conversation</button><ResultActions surface={result.surface} sessionId={reference?.sessionId} messageId={reference?.messageId} ward={reference?.ward ?? undefined}/>
    {:else if error}<p role="alert">{error}</p>{:else}<p role="status">Loading result…</p>{/if}
  </main>
</div>
<style>
.floating-window{height:100dvh;display:flex;flex-direction:column;background:var(--ds-color-background)}
header{height:45px;display:flex;align-items:center;gap:8px;padding:5px 10px;background:var(--ds-color-rail-background);color:var(--ds-color-navigation-text)}
header img{width:28px;height:28px} header strong{flex:1}header button{min-width:29px;min-height:29px;display:grid;place-items:center}
main{overflow:auto;flex:1;padding:14px}
</style>
