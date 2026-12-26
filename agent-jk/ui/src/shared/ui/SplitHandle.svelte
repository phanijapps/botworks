<script lang="ts">
  import { onDestroy } from 'svelte';
  import { RESIZE_FINE_STEP, RESIZE_STEP } from './sizing';
  // An accessible panel separator (APG "window splitter"), OVERLAID on a
  // docked panel's inner edge: it consumes no track width. Pointer drag
  // (captured, touch included) and keyboard parity: ←/→ ±16 (⇧ ±4),
  // Home/End = the panel's min/max, Enter or double-click = default.
  // The value is the PANEL's width; moving the splitter right grows a
  // left panel and shrinks a right one. (workspace-panels 2.1)
  let {
    label, controls, side, value, min, max, onchange, onreset, ondrag,
  }: {
    /** Accessible name, e.g. "Resize left sidebar". */
    label: string;
    /** The id of the panel this separator resizes. */
    controls: string;
    /** Which panel edge the handle sits on: the left panel's trailing edge or the right panel's leading edge. */
    side: 'left' | 'right';
    /** The panel's current (effective) width. */
    value: number;
    /** The range the panel can take NOW (the window's caps applied). */
    min: number;
    max: number;
    /** A requested width (the owner clamps it into the preference). */
    onchange: (width: number) => void;
    onreset: () => void;
    /** Drag start/stop — the owner suspends its width transition while dragging. */
    ondrag?: (dragging: boolean) => void;
  } = $props();

  // Right of the splitter = a wider LEFT panel, a narrower RIGHT panel.
  const dir = $derived(side === 'left' ? 1 : -1);

  let handle: HTMLDivElement;
  let dragging = $state(false);
  let pointerId: number | null = null;
  let startX = 0;
  let startValue = 0;

  function start(event: PointerEvent) {
    if (event.button !== 0 || dragging) return;
    event.preventDefault(); // no text selection while dragging
    handle.setPointerCapture(event.pointerId);
    pointerId = event.pointerId;
    startX = event.clientX;
    startValue = value;
    dragging = true;
    ondrag?.(true);
  }
  function move(event: PointerEvent) {
    if (!dragging || event.pointerId !== pointerId) return;
    onchange(startValue + (event.clientX - startX) * dir);
  }
  /** Idempotent: pointer up, pointercancel, lost capture (a breakpoint
   *  crossing can remove the handle mid-drag) and component destruction
   *  all end the drag — the owner's `dragging` flag never survives it. */
  function endDrag() {
    if (!dragging) return;
    dragging = false;
    if (pointerId !== null && handle.hasPointerCapture(pointerId)) handle.releasePointerCapture(pointerId);
    pointerId = null;
    ondrag?.(false);
  }
  function stop(event: PointerEvent) {
    if (event.pointerId === pointerId) endDrag();
  }
  onDestroy(endDrag);
  function onkeydown(event: KeyboardEvent) {
    let next: number | null = null;
    switch (event.key) {
      case 'ArrowRight': next = value + (event.shiftKey ? RESIZE_FINE_STEP : RESIZE_STEP) * dir; break;
      case 'ArrowLeft': next = value - (event.shiftKey ? RESIZE_FINE_STEP : RESIZE_STEP) * dir; break;
      case 'Home': next = min; break;
      case 'End': next = max; break;
      case 'Enter': event.preventDefault(); onreset(); return;
      default: return;
    }
    event.preventDefault();
    onchange(next);
  }
</script>

<!-- APG window splitter: a focusable separator with pointer + keyboard control. -->
<!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
<div
  bind:this={handle!}
  class="split-handle"
  class:right={side === 'right'}
  class:dragging
  role="separator"
  aria-orientation="vertical"
  aria-controls={controls}
  aria-label={label}
  aria-valuemin={min}
  aria-valuemax={max}
  aria-valuenow={value}
  tabindex="0"
  onpointerdown={start}
  onpointermove={move}
  onpointerup={stop}
  onpointercancel={stop}
  onlostpointercapture={endDrag}
  onkeydown={onkeydown}
  ondblclick={() => onreset()}
></div>

<style>
  /* 6px hit area over the panel's inner edge: half inside, half over the centre. No track width. */
  .split-handle { position: absolute; top: 0; bottom: 0; width: 6px; cursor: col-resize; touch-action: none; z-index: 2; }
  .split-handle:not(.right) { right: -3px; }
  .split-handle.right { left: -3px; }
  /* A short grip locates the resize target without drawing a full divider at rest. */
  .split-handle::after { content: ''; position: absolute; inset: 50% auto auto 50%; width: 2px; height: 16px;
    transform: translate(-50%, -50%); border-radius: var(--ds-radius-pill); background: var(--ds-color-composer-border); }
  /* Show the resize line on hover, focus or drag. High Contrast also shows its resting edge. */
  .split-handle::before { content: ''; position: absolute; top: 0; bottom: 0; left: 50%; width: 1px; transform: translateX(-50%); background: var(--ds-color-workspace-outline); }
  @media (hover: hover) { .split-handle:hover::before { width: 3px; background: var(--ds-color-focus); } }
  .split-handle:focus-visible::before, .split-handle.dragging::before { width: 3px; background: var(--ds-color-focus); }
  @media (hover: hover) { .split-handle:hover::after { background: var(--ds-color-focus); } }
  .split-handle:focus-visible::after, .split-handle.dragging::after { background: var(--ds-color-focus); }
  .split-handle:focus-visible { outline-offset: -2px; }
  @media (prefers-reduced-motion: no-preference) { .split-handle::before { transition: width 120ms ease, background-color 120ms ease; } }
</style>
