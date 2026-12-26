<script lang="ts">
  // The rail's ward peek (rail-peek design.md "The component cut"): a
  // non-modal dialog popup that shows a ward's sessions beside the rail —
  // the SAME rows the expanded sidebar renders, passed in as a snippet, so
  // "exactly as the expanded sidebar lists them" holds by construction. It
  // owns no state: Sidebar's reducer decides (app/rail-peek-rules.ts) and
  // this component reports what the pointer, focus and keyboard did.
  import type { Snippet } from 'svelte';
  import type { SessionView } from '../shared/api/client';
  import { PEEK, type PeekPlace } from './rail-peek-rules';

  export type PeekEntry = { session: SessionView; isWarden: boolean };

  let {
    title, count, entries, place, left, row, openedByKey = false, onopen, onenter, onleave, onback, onforward,
  }: {
    title: string;
    /** The ward's sessions as the expanded block groups them. */
    entries: PeekEntry[];
    /** The ward's session count (0 = the empty state: offer the icon's own action). */
    count: number;
    place: PeekPlace;
    /** The flyout's left edge: the icon's right + the tooltip's gap. */
    left: number;
    /** The expanded block's row, rendered once per session. */
    row: Snippet<[PeekEntry]>;
    /** → opened it: focus the first session row on mount (a hover never moves focus). */
    openedByKey?: boolean;
    /** "Open in sidebar" / "Start its warden": the icon's own action (expand + open). */
    onopen: () => void;
    onenter: () => void; onleave: () => void;
    /** ← inside the peek: close and return focus to the icon. */
    onback: () => void;
    /** → inside the peek: focus the first row again (idempotent, as on the icon). */
    onforward: () => void;
  } = $props();

  let root = $state<HTMLElement | null>(null);
  /** Land on the first session row — for an empty ward on its "Start its warden" action. */
  export function focusFirst() {
    // preventScroll: the flyout is position: fixed but lives inside the
    // scrolling rail list for Tab order — a focus-induced scroll of that
    // list would move the icon the flyout is anchored to.
    root?.querySelector<HTMLElement>('.peek-rows button, .peek-start')?.focus({ preventScroll: true });
  }
  // → moved focus in: focus the first row on mount (a hover never moves focus).
  $effect(() => {
    if (openedByKey) focusFirst();
  });

  function onKey(e: KeyboardEvent) {
    if (e.defaultPrevented) return;
    if (e.key === 'ArrowLeft') { e.preventDefault(); onback(); }
    else if (e.key === 'ArrowRight') { e.preventDefault(); onforward(); }
  }
</script>

<div
  bind:this={root}
  class="ward-peek"
  role="dialog"
  aria-labelledby="ward-peek-title"
  style:left={`${left}px`}
  style:top={place.anchor === 'top' ? `${place.top}px` : undefined}
  style:bottom={place.anchor === 'bottom' ? `${place.bottom}px` : undefined}
  style:max-height={`${place.maxHeight}px`}
  style:width={`${PEEK.width}px`}
  tabindex="-1"
  onpointerenter={onenter}
  onpointerleave={onleave}
  onkeydown={onKey}
>
  <div class="peek-header">
    <h3 id="ward-peek-title" class="peek-title">{title}</h3>
    <span class="peek-count">{count === 0 ? 'no sessions yet' : `${count} session${count > 1 ? 's' : ''}`}</span>
    {#if count > 0}<button type="button" class="peek-open" onclick={() => onopen()}>Open in sidebar</button>{/if}
  </div>
  {#if count === 0}
    <p class="peek-empty">This ward has no sessions yet.</p>
    <button type="button" class="peek-start" onclick={() => onopen()}>Start its warden</button>
  {:else}
    <ul class="peek-rows">
      {#each entries as entry (entry.session.id)}
        <li>{@render row(entry)}</li>
      {/each}
    </ul>
  {/if}
</div>

<style>
  /* The flyout: fixed beside the rail (the list scrolls and clips, and the
   * <li> it lives in must not create a containing block — see Sidebar). It
   * never coexists with the tooltip, so it takes the tooltip's layer. The
   * rows themselves are styled by Sidebar (the shared snippet). */
  .ward-peek { position: fixed; z-index: 20; display: flex; flex-direction: column; overflow: hidden; border-radius: 8px; border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-text); box-shadow: var(--ds-shadow-tooltip); }
  .peek-header { position: sticky; top: 0; display: flex; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-2) var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border); background: var(--ds-color-surface); }
  .peek-title { flex: 1; min-width: 0; margin: 0; font-size: 0.8rem; font-weight: 600; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .peek-count { color: var(--ds-color-muted); font-size: 0.68rem; white-space: nowrap; }
  .peek-open { flex-shrink: 0; padding: 2px 8px; border-radius: 6px; border: 1px solid var(--ds-color-accent); background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); font-size: 0.7rem; font-weight: 500; cursor: pointer; }
  .peek-rows { flex: 1; min-height: 0; overflow-y: auto; overscroll-behavior: contain; display: grid; gap: 2px; margin: 0; padding: var(--ds-space-1); list-style: none; }
  .peek-empty { margin: 0; padding: var(--ds-space-2) var(--ds-space-3); color: var(--ds-color-muted); font-size: 0.75rem; }
  .peek-start { display: flex; margin: 0 var(--ds-space-2) var(--ds-space-2); padding: var(--ds-space-2); min-height: 34px; align-items: center; justify-content: center; border-radius: 8px; border: 1px solid var(--ds-color-accent); background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); font-size: 0.78rem; font-weight: 500; cursor: pointer; }
  @media (hover: hover) {
    .peek-open:hover, .peek-start:hover { background: var(--ds-color-accent); color: var(--ds-color-on-accent); }
  }
</style>
