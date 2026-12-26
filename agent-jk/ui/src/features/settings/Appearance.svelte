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
  import { FONTS, FONT_SIZES, type FontFamily, type FontSize } from '../../shared/styles/fonts';
  import { rovingKey } from '../../shared/ui/roving';

  let { theme, scheme, resolved, fontFamily, fontSize, composerAnimation, onanimation, ontheme, onscheme, onfont, onfontsize, onreset }: {
    theme: ThemeId;
    scheme: SchemeChoice;
    resolved: Scheme;
    fontFamily: FontFamily;
    fontSize: FontSize;
    composerAnimation: boolean;
    onanimation: (enabled: boolean) => void;
    onfont: (font: FontFamily) => void;
    onfontsize: (size: FontSize) => void;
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

  const themeEls = $state<Partial<Record<ThemeId, HTMLButtonElement>>>({});
  const schemeEls = $state<Partial<Record<SchemeChoice, HTMLButtonElement>>>({});

  function onThemeKey(event: KeyboardEvent) {
    rovingKey(event, THEME_IDS, theme, (id) => { ontheme(id as ThemeId); void tick().then(() => themeEls[id as ThemeId]?.focus()); }); // a grid: all four arrows
  }
  function onSchemeKey(event: KeyboardEvent) {
    rovingKey(event, SCHEME_IDS, scheme, (id) => { onscheme(id as SchemeChoice); void tick().then(() => schemeEls[id as SchemeChoice]?.focus()); }, 'horizontal');
  }
</script>

<section class="appearance" aria-label="Appearance">
  <div class="typography">
    <label>Font
      <select value={fontFamily} onchange={(e) => onfont(e.currentTarget.value as FontFamily)}>
        {#each FONTS as font (font.id)}<option value={font.id}>{font.label}</option>{/each}
      </select>
    </label>
    <label>Font size
      <select value={fontSize} onchange={(e) => onfontsize(e.currentTarget.value as FontSize)}>
        {#each FONT_SIZES as size (size.id)}<option value={size.id}>{size.label}</option>{/each}
      </select>
    </label>
  </div>
  <div class="motion-preference">
    <label class="motion-label">
      <span>Composer animation<small>Animate the outline while work is in progress.</small></span>
      <input type="checkbox" role="switch" aria-label="Composer animation" checked={composerAnimation} onchange={(event) => onanimation(event.currentTarget.checked)} />
    </label>
  </div>
  <h3>Scheme</h3>
  <!-- svelte-ignore a11y_interactive_supports_focus -->
  <!-- (the group is not focusable; its radios carry the roving tabindex) -->
  <div class="scheme" role="radiogroup" aria-label="Scheme" onkeydown={onSchemeKey}>
    {#each SCHEMES as s (s.id)}
      <button role="radio" aria-checked={scheme === s.id} tabindex={scheme === s.id ? 0 : -1} class:selected={scheme === s.id} bind:this={schemeEls[s.id]} onclick={() => onscheme(s.id)}>{s.label}</button>
    {/each}
  </div>

  <h3>Theme</h3>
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

  <figure class="appearance-preview" aria-label="Conversation appearance preview">
    <figcaption>Preview</figcaption>
    <div><span class="preview-user">Review the release notes.</span><p><strong>Research Agent</strong><br />Two decisions are still open.</p></div>
  </figure>
  <div class="appearance-actions">
    <button class="secondary" onclick={onreset}><RotateCcw size={14} aria-hidden="true" /> Reset appearance</button>
  </div>
</section>

<style>
  .appearance { display: grid; gap: var(--ds-space-3); align-content: start; }
  .typography { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: var(--ds-space-4); }
  .typography label { display: grid; gap: var(--ds-space-2); min-width: 0; font-weight: var(--ds-weight-semibold); }
  .motion-preference{border-block-start:1px solid var(--ds-color-border);padding-block-start:var(--ds-space-3);}
  .motion-label{display:flex;align-items:center;justify-content:space-between;gap:var(--ds-space-3);font-size:var(--ds-font-control);min-height:36px;}
  .motion-label small{display:block;font-size:var(--ds-font-caption);color:var(--ds-color-muted);margin-block-start:3px;}
  .motion-label input{width:18px;height:18px;accent-color:var(--ds-color-accent);flex:none;}
  .appearance h3 { margin: 0; font-size: var(--ds-font-control); font-weight: 600; }
  .appearance-preview { margin: 0; border-block-start: 1px solid var(--ds-color-border); padding-block-start: var(--ds-space-3); }
  .appearance-preview figcaption { font-weight: var(--ds-weight-semibold); font-size: var(--ds-font-control); margin-block-end: var(--ds-space-2); }
  .appearance-preview > div { display: grid; gap: var(--ds-space-3); padding: var(--ds-space-4); border-radius: var(--ds-radius-control); background: var(--ds-color-background); font-size: var(--ds-font-chat); line-height: var(--ds-line-chat); }
  .appearance-preview strong { font-size: var(--ds-font-nav); }
  .preview-user { justify-self: end; padding: var(--ds-space-1) var(--ds-space-2); background: var(--ds-color-hover); border-radius: var(--ds-radius-control); }
  .scheme { display: inline-flex; gap: 2px; padding: 3px; border: 1px solid var(--ds-color-border-strong); border-radius: var(--ds-radius-control); width: max-content; }
  .scheme button { padding: var(--ds-space-2) var(--ds-space-4); min-height: var(--ds-control-compact); border-radius: calc(var(--ds-radius-control) - 3px); font-size: var(--ds-font-nav); font-weight: 500; color: var(--ds-color-muted); }
  .scheme button.selected { background: var(--ds-color-primary); color: var(--ds-color-on-primary); }
  .themes { display: grid; grid-template-columns: repeat(auto-fill, minmax(11rem, 1fr)); gap: var(--ds-space-3); }
  .theme-card { display: grid; gap: var(--ds-space-1); text-align: left; padding: var(--ds-space-2); min-height: 66px; border-radius: 10px; border: 2px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-text); cursor: pointer; }
  .theme-card.selected { border-color: var(--ds-color-accent); background: var(--ds-color-hover); }
  .swatches { display: flex; height: var(--ds-space-3); border-radius: var(--ds-radius-control); overflow: hidden; border: 1px solid var(--ds-color-border); }
  .swatch { flex: 1; }
  .theme-name { font-weight: 600; font-size: var(--ds-font-control); }
  .theme-desc { font-size: var(--ds-font-nav); }
  .appearance-actions { display: flex; gap: var(--ds-space-2); margin-top: var(--ds-space-2); }
  .secondary { display: inline-flex; align-items: center; gap: var(--ds-space-2); padding: var(--ds-space-2) var(--ds-space-3); min-height: var(--ds-control-standard); border-radius: var(--ds-radius-control); font-size: var(--ds-font-nav); font-weight: 500; background: var(--ds-color-surface); border: 1px solid var(--ds-color-border); color: var(--ds-color-text); }
  @media (hover: hover) { .secondary:hover { background: var(--ds-color-hover); } }
</style>
