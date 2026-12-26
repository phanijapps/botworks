<script lang="ts">
  // The composer's picked skill (S2b): what the next message will carry.
  import type { PickedSkill } from './composer-pick';
  let { skill, onRemove }: { skill: PickedSkill; onRemove: () => void } = $props();
</script>

<span class="picked-skill" data-testid="picked-skill">
  <span class="picked-skill-name">Skill: {skill.name}</span>
  <button type="button" class="studio-btn" aria-label={`Remove the picked skill ${skill.name}`} onclick={onRemove}>Remove</button>
</span>

<style>
  .picked-skill { display: inline-flex; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-caption); color: var(--ds-color-text); }
  .picked-skill-name { padding-inline: var(--ds-space-2); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); }
</style>
