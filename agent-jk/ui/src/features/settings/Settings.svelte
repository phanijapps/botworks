<script lang="ts">
  import { X, Palette, Server, Volume2, Files, Plug, BookOpen, Shapes, ScrollText, SlidersHorizontal } from '@lucide/svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import Providers from './Providers.svelte';
  import Speech from './Speech.svelte';
 import Artifacts from './Artifacts.svelte';
  import McpServers from './McpServers.svelte';
  import SharedSkills from './SharedSkills.svelte';
  import SkillSuggestionsCard from './SkillSuggestionsCard.svelte';
  import { sections, type Section } from './fixtures';
  import Advanced from './advanced/Advanced.svelte';
  import type { FontFamily, FontSize } from '../../shared/styles/fonts';
  import Appearance from './Appearance.svelte';
  import type { Scheme, SchemeChoice, ThemeId } from '../../shared/styles/themes.ts';
  // The appearance store, typed structurally (features never import app).
  let { appearance, onclose, onsetup, initialSection = 'Appearance' }: { appearance: { theme: ThemeId; scheme: SchemeChoice; resolved: Scheme; fontFamily: FontFamily; fontSize: FontSize; composerAnimation: boolean; reset: () => void }; onclose: () => void; onsetup?:()=>Promise<boolean>; initialSection?: Section } = $props();
  let section = $state<Section>('Appearance');
  let setupError=$state(false);
  $effect(() => { section = initialSection; }); // the app may open Settings on a given section
  const icons = [Palette, Server, Volume2, Files, Plug, BookOpen, Shapes, ScrollText, SlidersHorizontal];

</script>

<Modal label="Settings" {onclose}>
  <div class="settings-layout">
    <nav class="settings-nav" aria-label="Settings sections">
      <h1>Settings</h1>
      {#if onsetup}<button type="button" class="studio-btn" onclick={async()=>{setupError=!(await onsetup?.());}}>Set up assistant</button>{#if setupError}<p role="alert" class="muted">Could not open setup. Retry when the daemon is available.</p>{/if}{/if}
      <div class="section-links">
        {#each sections as item, i}
          {@const Icon = icons[i]}
          <button class:active={section === item} aria-current={section === item ? 'page' : undefined} onclick={() => section = item}><Icon size={16} strokeWidth={1.6} />{item}</button>
        {/each}
      </div>
    </nav>
    <section class="settings-content" aria-label={`${section} settings`}>
      <header><div><h2>{section}</h2><p class="muted">{section === 'Appearance' ? 'Font, text size, theme and color scheme.' : section === 'Providers' ? 'The model providers your workspace is configured to use.' : section === 'Speech' ? 'Choose a local voice and model for read aloud.' : section === 'Artifacts' ? 'Control artifact publishing and optional previews.' : section === 'MCP' ? 'Give your agents a way to work with your tools.' : section === 'Skills' ? 'Choose where Botworks discovers your skills, and how it suggests them.' : section === 'Components' ? 'Browse component types and create reusable agent layouts.' : section === 'Logging' ? 'Understand what’s happening in your workspace.' : 'Fine-tune the foundations of your workspace.'}</p></div><button class="icon-button" onclick={onclose} aria-label="Close Settings"><X size={20} /></button></header>
      {#if section === 'Appearance'}
        <Appearance theme={appearance.theme} scheme={appearance.scheme} resolved={appearance.resolved} fontFamily={appearance.fontFamily} fontSize={appearance.fontSize} composerAnimation={appearance.composerAnimation} onanimation={(value) => appearance.composerAnimation = value} onfont={(value) => (appearance.fontFamily = value)} onfontsize={(value) => (appearance.fontSize = value)} ontheme={(t) => (appearance.theme = t)} onscheme={(s) => (appearance.scheme = s)} onreset={appearance.reset} />
      {:else if section === 'Providers'}
        <Providers />
      {:else if section === 'Speech'}
        <Speech />
      {:else if section === 'Artifacts'}
 <Artifacts />
 {:else if section === 'MCP'}
        <McpServers />
      {:else if section === 'Skills'}
        <SharedSkills />
        <SkillSuggestionsCard />
      {:else if section === 'Components'}
        {#await import('./Components.svelte') then { default: Components }}
          <Components />
        {:catch}
          <p class="muted">The component library could not be displayed.</p>
        {/await}
      {:else if section === 'Logging'}
        <p class="muted">Logging controls and log export are unavailable in this version.</p>
      {:else if section === 'Advanced'}
        <Advanced />
        <p class="muted">Runtime configuration is managed in <code>~/.zbot/config.yaml</code>.</p>
      {/if}
    </section>
  </div>
</Modal>

<style>
  .settings-layout { height: 100%; display: grid; grid-template-columns: 240px minmax(0, 1fr); }
  .settings-nav { display: flex; flex-direction: column; gap: var(--ds-space-4); padding: var(--ds-space-4); border-right: 1px solid var(--ds-color-border); min-height: 0; overflow-y: auto; }
  h1 { font-size: 1.25rem; padding: var(--ds-space-2); font-weight: 600; }
  .section-links { display: flex; flex-direction: column; gap: var(--ds-space-1); }
  .section-links button { display: flex; align-items: center; gap: var(--ds-space-3); padding: var(--ds-space-2) var(--ds-space-3); min-height: var(--ds-control-standard); font-size: var(--ds-font-nav); text-align: left; color: var(--ds-color-muted); }
  .section-links .active { background: var(--ds-color-hover); color: var(--ds-color-text); font-weight: 600; }
  .settings-content { overflow-y: auto; padding: var(--ds-space-8); }
  header { display: flex; justify-content: space-between; align-items: flex-start; gap: var(--ds-space-4); margin-bottom: var(--ds-space-6); }
  h2 { font-size: var(--ds-font-dialog); font-weight: 600; margin-bottom: var(--ds-space-2); letter-spacing: -0.025em; }
  @media (max-width: 767px) {
    .settings-layout { grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr); }
    .settings-nav { padding: var(--ds-space-3); gap: var(--ds-space-2); border-right: 0; border-bottom: 1px solid var(--ds-color-border); }
    .settings-nav h1 { display: none; }
    .section-links { flex-direction: row; overflow-x: auto; }
    .section-links button { flex-shrink: 0; }
    .settings-content { padding: var(--ds-space-4); }
  }
</style>
