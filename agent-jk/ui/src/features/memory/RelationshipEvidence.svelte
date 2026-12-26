<script lang="ts">
  import { untrack } from 'svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import { getKnowledgeRelationship } from '../../shared/api/client';
  import { createLatest, type RelationshipDetail } from './memory-rules';
  import RelationshipInspector from './RelationshipInspector.svelte';
  import type { WorkspaceReads } from './workspace-reads';

  let { reads, revision, relationshipId, names, wide, onopenSession, sessionKnown, onregistry, onclose }: {
    reads: WorkspaceReads;
    revision: number;
    relationshipId: string;
    names: Map<string, string>;
    wide: boolean;
    onopenSession?: (sessionId: string) => void;
    sessionKnown: (id: string) => boolean;
    onregistry?: () => void;
    onclose: () => void;
  } = $props();

  let detail = $state<RelationshipDetail | null>(null);
  let status = $state('Loading the relationship…');
  let error = $state('');
  let controller: AbortController | undefined;
  const latest = createLatest();

  // Only the presentation moves across the breakpoint. The visible edge
  // keeps this request owner, so resizing never cancels or repeats its GET.
  $effect(() => {
    relationshipId;
    revision;
    untrack(() => void load());
    return () => { controller?.abort(); latest.next(); };
  });

  async function load() {
    controller?.abort();
    controller = new AbortController();
    const token = latest.next();
    const id = relationshipId;
    detail = null;
    error = '';
    status = 'Loading the relationship…';
    const res = await reads.get('relationship', [id, 20], controller.signal, (signal) => getKnowledgeRelationship(id, 20, signal));
    if (!latest.isCurrent(token) || (!res.ok && res.aborted)) return;
    if (res.ok) {
      detail = res.value;
      const r = res.value.relationship;
      status = `Selected: ${r.type} (${r.type_status}) — support ${r.support} ${r.support === 1 ? 'session' : 'sessions'}`;
    } else {
      error = res.error;
      status = 'Could not load the relationship';
    }
  }
</script>

{#snippet evidence()}
  <RelationshipInspector {detail} {status} {error} {names} {onopenSession} {sessionKnown} {onregistry} {onclose} onretry={() => void load()} />
{/snippet}

{#if wide}
  <aside class="evidence">{@render evidence()}</aside>
{:else}
  <Modal kind="sheet" label="Connection details" {onclose}>
    <div class="evidence-sheet">{@render evidence()}</div>
  </Modal>
{/if}

<style>
  .evidence { position: sticky; top: .5rem; max-height: calc(100dvh - 5rem); overflow: auto; }
  .evidence-sheet { height: 100%; overflow: auto; padding: .75rem; }
</style>
