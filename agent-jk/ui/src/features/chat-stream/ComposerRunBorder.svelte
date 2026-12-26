<script lang="ts">
  let { lap, paused = false, onmotionsuppressed }: {
    lap: number;
    paused?: boolean;
    onmotionsuppressed: (id: number) => void;
  } = $props();
  let ray = $state<SVGSVGElement>();
  $effect(() => {
    const element = ray;
    if (!element) return;
    const id = lap;
    const finish = () => onmotionsuppressed(id);
    if (getComputedStyle(element).display === 'none') {
      finish();
      return;
    }
    element.addEventListener('animationcancel', finish);
    return () => element.removeEventListener('animationcancel', finish);
  });
  const segments = Array.from({ length: 20 }, (_, index) => {
    const position = index * 4 / 19;
    const start = Math.min(Math.floor(position), 3);
    const mix = (position - start) * 100;
    const lead = index * .62;
    return {
      dash: `0 ${lead} 1.04 ${98.96 - lead}`,
      stroke: `color-mix(in oklab, var(--ds-color-composer-ray-${start + 1}), var(--ds-color-composer-ray-${start + 2}) ${mix}%)`,
      width: 1 + Math.min(index / 6, 1) * 1.35,
      opacity: Math.min((index + 2) / 7, 1),
    };
  });
</script>

<span class="composer-run-border" aria-hidden="true">
  {#if lap}
    <svg class="composer-run-ray" class:paused width="100%" height="100%" bind:this={ray}>
      {#each segments as segment (segment.dash)}
        <rect pathLength="100" stroke-dasharray={segment.dash} stroke-width={segment.width}
          stroke-opacity={segment.opacity} style:stroke={segment.stroke} />
      {/each}
    </svg>
  {/if}
</span>
<style>
  .composer-run-border {
    pointer-events: none;
    position: absolute;
    inset: -1px;
    border-radius: inherit;
    border: 1px solid var(--ds-color-composer-active, var(--ds-color-composer-border));
  }
  .composer-run-ray {
    position: absolute;
    inset: -1px;
    width: calc(100% + 2px);
    height: calc(100% + 2px);
    overflow: visible;
    fill: none;
    display: var(--ds-composer-ray-display, block);
    animation: composer-lap var(--ds-motion-composer-lap) linear infinite;
  }
  .composer-run-ray.paused { animation-play-state: paused; visibility: hidden; }
  rect {
    x: 1px;
    y: 1px;
    width: calc(100% - 2px);
    height: calc(100% - 2px);
    rx: calc(var(--ds-radius-control) - 1px);
  }
  @keyframes composer-lap {
    from { stroke-dashoffset: -8; }
    to { stroke-dashoffset: -108; }
  }
  @media (prefers-reduced-motion: reduce), (forced-colors: active) {
    .composer-run-ray { display: none; animation: none; }
  }
</style>
