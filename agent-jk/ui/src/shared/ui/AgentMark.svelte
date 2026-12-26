<script lang="ts">
  let { label, tone = 0 }: { label: string; tone?: number } = $props();
  const initials = $derived(label.trim().split(/[\s-]+/).slice(0, 2)
    .map((word) => Array.from(word)[0] ?? '').join('').toUpperCase());
</script>

<span class="agent-mark" class:sage={tone % 3 === 1} class:tone-three={tone % 3 === 2} aria-hidden="true">{initials}</span>

<style>
  .agent-mark {
    display: grid;
    place-items: center;
    width: 36px;
    height: 36px;
    flex: none;
    border-radius: var(--ds-radius-control);
    color: var(--ds-color-agent-badge-text);
    background: var(--ds-color-agent-badge);
    font-weight: 700;
  }
  .sage{background:var(--ds-color-agent-badge-second,var(--ds-color-agent-badge));color:var(--ds-color-agent-badge-second-text,var(--ds-color-agent-badge-text))}
  .tone-three{background:var(--ds-color-agent-badge-third,var(--ds-color-agent-badge));color:var(--ds-color-agent-badge-third-text,var(--ds-color-agent-badge-text))}
</style>
