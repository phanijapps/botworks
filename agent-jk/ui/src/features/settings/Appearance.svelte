<script lang="ts">
  // Settings → Appearance (workspace-themes design.md): the scheme choice
  // (System / Light / Dark) and the theme picker — APG radio groups with
  // roving tabindex; a selection applies at once (the store writes the
  // colours). Swatches come from the registry, so the preview never
  // drifts from what a theme renders. The store is passed in as props +
  // callbacks (features never import the app layer).
  import { tick } from 'svelte';
  import { RotateCcw } from '@lucide/svelte';
  import { THEMES, swatches, type Scheme, type SchemeChoice, type ThemeId } from '../../shared/styles/themes.ts';
  import { rovingKey } from '../../shared/ui/roving';

  let { theme, scheme, resolved, ontheme, onscheme, onreset }: {
    theme: ThemeId;
    scheme: SchemeChoice;
    resolved: Scheme;
    ontheme: (theme: ThemeId) => void;
    onscheme: (scheme: SchemeChoice) => void;
    onreset: () => void;
  } = $props();

  const SCHEMES: { id: SchemeChoice; label: string }[] = [
    { id: 'system', label: 'System' },
    { id: 'light', label: 'Light' },
    { id: 'dark', label: 'Dark' },
  ];
  const THEME_IDS = THEMES.map((t) => t.id);
  const SCHEME_IDS = SCHEMES.map((s) => s.id);

  const themeEls: Partial<Record<ThemeId, HTMLButtonElement>> = {};
  const schemeEls: Partial<Record<SchemeChoice, HTMLButtonElement>> = {};

  function onThemeKey(event: KeyboardEvent) {
    rovingKey(event, THEME_IDS, theme, (id) => { ontheme(id as ThemeId); void tick().then(() => themeEls[id as ThemeId]?.focus()); }); // a grid: all four arrows
  }
  function onSchemeKey(event: KeyboardEvent) {
    rovingKey(event, SCHEME_IDS, scheme, (id) => { onscheme(id as SchemeChoice); void tick().then(() => schemeEls[id as SchemeChoice]?.focus()); }, 'horizontal');
  }
</script>

<section class="appearance" aria-label="Appearance">
  <h3>Scheme</h3>
  <p class="muted description">Light or dark, or follow your system.</p>
  <!-- svelte-ignore a11y_interactive_supports_focus -->
  <!-- (the group is not focusable; its radios carry the roving tabindex) -->
  <div class="scheme" role="radiogroup" aria-label="Scheme" onkeydown={onSchemeKey}>
    {#each SCHEMES as s (s.id)}
      <button role="radio" aria-checked={scheme === s.id} tabindex={scheme === s.id ? 0 : -1} class:selected={scheme === s.id} bind:this={schemeEls[s.id]} onclick={() => onscheme(s.id)}>{s.label}</button>
    {/each}
  </div>

  <h3>Theme</h3>
  <p class="muted description">Every surface follows the theme; each one is measured for contrast in both schemes.</p>
  <!-- svelte-ignore a11y_interactive_supports_focus -->
  <div class="themes" role="radiogroup" aria-label="Theme" onkeydown={onThemeKey}>
    {#each THEMES as t (t.id)}
      <button
        role="radio"
        aria-checked={theme === t.id}
        tabindex={theme === t.id ? 0 : -1}
        class="theme-card"
        class:selected={theme === t.id}
        bind:this={themeEls[t.id]}
        aria-describedby={`theme-${t.id}-desc`}
        onclick={() => ontheme(t.id)}
      >
        <span class="swatches" aria-hidden="true">
          {#each swatches(t.id, resolved) as s (s.label)}<span class="swatch" style:background={s.value}></span>{/each}
        </span>
        <span class="theme-name">{t.label}</span>
        <span class="theme-desc muted" id={`theme-${t.id}-desc`}>{t.description}</span>
      </button>
    {/each}
  </div>

  <div class="appearance-actions">
    <button class="secondary" onclick={onreset}><RotateCcw size={14} aria-hidden="true" /> Reset appearance</button>
  </div>
</section>

<style>
  .appearance { display: grid; gap: var(--ds-space-3); align-content: start; }
  .appearance h3 { margin: 0; font-size: var(--ds-font-control); font-weight: 600; }
  .description { margin: 0; font-size: var(--ds-font-nav); }
  .scheme { display: inline-flex; gap: 2px; padding: 3px; border: 1px solid var(--ds-color-border-strong); border-radius: var(--ds-radius-control); width: max-content; }
  .scheme button { padding: var(--ds-space-2) var(--ds-space-4); min-height: 32px; border-radius: calc(var(--ds-radius-control) - 3px); font-size: var(--ds-font-nav); font-weight: 500; color: var(--ds-color-muted); }
  .scheme button.selected { background: var(--ds-color-primary); color: var(--ds-color-on-primary); }
  .themes { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: var(--ds-space-3); }
  .theme-card { display: grid; gap: var(--ds-space-2); text-align: left; padding: var(--ds-space-3); min-height: 112px; border-radius: 10px; border: 2px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-text); cursor: pointer; }
  .theme-card.selected { border-color: var(--ds-color-accent); box-shadow: inset 0 0 0 1px var(--ds-color-accent); }
  .swatches { display: flex; height: 2rem; border-radius: 6px; overflow: hidden; border: 1px solid var(--ds-color-border); }
  .swatch { flex: 1; }
  .theme-name { font-weight: 600; font-size: var(--ds-font-control); }
  .theme-desc { font-size: var(--ds-font-nav); }
  .appearance-actions { display: flex; gap: var(--ds-space-2); margin-top: var(--ds-space-2); }
  .secondary { display: inline-flex; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-2) var(--ds-space-3); min-height: 36px; border-radius: var(--ds-radius-control); font-size: var(--ds-font-nav); font-weight: 500; background: var(--ds-color-surface); border: 1px solid var(--ds-color-border); color: var(--ds-color-text); }
  @media (hover: hover) { .secondary:hover { background: var(--ds-color-hover); } }
</style>
