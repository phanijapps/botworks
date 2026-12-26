<script lang="ts">
  // Skill suggestions (U2): the operator's two decisions — whether skills are
  // offered to the model at all, and whether a decision model served on this
  // device re-ranks them. Each change saves at once, like the card above it;
  // the status line is the daemon's probe, never a guess made here. Ranking
  // is on exactly when a model is chosen: "on, no model yet" is a moment in
  // this card, not a saved state.
  import { getModels, getSkillSuggestions, listProviders, putSkillSuggestions, type SkillSuggestions } from '../../shared/api/client';

  let settings = $state<SkillSuggestions | null>(null);
  let localModels = $state<string[]>([]); // "provider/model" of the models served on this device
  let choosing = $state(false); // the rank box is ticked and no model is chosen yet
  let pending = $state(false);
  let error = $state('');

  const enabled = $derived(settings?.enabled ?? true);
  const model = $derived(settings?.decision_model ?? '');
  const ranking = $derived(model !== '');

  // The same rule the daemon keeps, spelled its way: a model is on this
  // device when its provider's address is localhost, ::1, or a loopback
  // address — four numbers, the first 127, and nothing that merely starts
  // with "127.". The ranker reads people's messages, so nothing off the box
  // is offered as a choice; the daemon refuses any that slip through.
  function onThisDevice(baseUrl: string): boolean {
    try {
      const host = new URL(baseUrl).hostname.replace(/^\[|\]$/g, '').toLowerCase();
      const loopbackV4 = /^127(\.\d{1,3}){3}$/;
      return host === 'localhost' || host === '::1' || loopbackV4.test(host) || /^::ffff:127(\.\d{1,3}){3}$/.test(host);
    } catch {
      return false;
    }
  }

  async function load() {
    try {
      const [current, models, providers] = await Promise.all([getSkillSuggestions(), getModels(), listProviders()]);
      settings = current;
      const local = new Set(providers.filter((p) => onThisDevice(p.base_url ?? '')).map((p) => p.name));
      localModels = models.filter((m) => local.has(m.provider)).map((m) => `${m.provider}/${m.id}`).sort();
    } catch (e) {
      error = e instanceof Error ? e.message : 'The skill suggestions could not be read.';
    }
  }

  async function save(next: { enabled: boolean; decision_model: string }) {
    pending = true;
    error = '';
    try {
      settings = await putSkillSuggestions(next);
    } catch (e) {
      error = e instanceof Error ? e.message : 'Save failed';
    } finally {
      pending = false;
    }
  }

  function toggleSuggestions(checked: boolean) {
    void save({ enabled: checked, decision_model: model });
  }

  function toggleRanking(checked: boolean) {
    if (!checked) {
      const wasChoosing = choosing;
      choosing = false;
      if (wasChoosing && !ranking) return; // nothing was saved, so there is nothing to unsave
      void save({ enabled, decision_model: '' });
      return;
    }
    choosing = true; // the model list appears; nothing is saved until one is chosen
  }

  function chooseModel(value: string) {
    choosing = false;
    void save({ enabled, decision_model: value });
  }

  // One line under the rows: what is in effect, or the problem and the way back.
  const status = $derived.by<{ tone: '' | 'warn'; text: string }>(() => {
    if (choosing && localModels.length === 0) {
      return { tone: 'warn', text: 'No decision model is served on this device. Install one in Ollama, then reopen Settings; until then suggestions use the built-in ranker.' };
    }
    if (choosing) return { tone: '', text: 'Choose a model to rank with. Until then suggestions use the built-in ranker.' };
    if (!settings) return { tone: '', text: '' };
    switch (settings.decision_model_status) {
      case 'off':
        return { tone: '', text: 'Off. The model can still search for and load a skill on its own, and skills you pick with / still load.' };
      case 'no_model':
        return { tone: '', text: 'Suggestions use the built-in ranker.' };
      case 'not_reachable':
        return { tone: 'warn', text: `Can't reach ${settings.decision_model} right now. Suggestions use the built-in ranker until it answers.` };
      case 'not_installed':
        return { tone: 'warn', text: `${settings.decision_model} isn't installed. Install it, or choose another model; suggestions use the built-in ranker until then.` };
      case 'not_local':
        return { tone: 'warn', text: `${settings.decision_model} is no longer served on this device. Choose a model served here; suggestions use the built-in ranker until then.` };
      case 'ready':
        return { tone: '', text: `Ready. Suggestions are ranked by ${settings.decision_model} from your next message.` };
      default:
        return { tone: '', text: '' };
    }
  });

  $effect(() => { void load(); });
</script>

{#if error}
  <p class="muted" role="alert" style="color:var(--ds-color-danger-text)">{error}</p>
{/if}
<div class="studio-card suggestions" data-testid="skill-suggestions" class:pending aria-busy={pending}>
  <label class="row">
    <span class="row-text">
      <strong>Suggest skills to the model</strong>
      <small>When a message calls for a skill, up to three are offered. The model decides whether to load one. Skills you pick with / always load.</small>
    </span>
    <input type="checkbox" checked={enabled} disabled={pending || !settings} onchange={(event) => toggleSuggestions(event.currentTarget.checked)} />
  </label>
  <label class="row" class:disabled={!enabled}>
    <span class="row-text">
      <strong>Rank suggestions with a local decision model</strong>
      <small>Better at telling a request from a passing mention. Adds about half a second to a message that gets suggestions, while the model is loaded.</small>
    </span>
    <input type="checkbox" checked={ranking || choosing} disabled={pending || !settings || !enabled} onchange={(event) => toggleRanking(event.currentTarget.checked)} />
  </label>
  {#if ranking || choosing}
    <div class="model-row">
      <label for="decision-model">Decision model</label>
      <select id="decision-model" value={model} disabled={pending || localModels.length === 0} onchange={(event) => chooseModel(event.currentTarget.value)}>
        <option value="" disabled={localModels.length > 0}>{localModels.length > 0 ? 'Choose a model' : 'No model on this device'}</option>
        {#each localModels as ref (ref)}
          <option value={ref}>{ref}</option>
        {/each}
      </select>
    </div>
  {/if}
  {#if status.text}
    <p class="status" class:warn={status.tone === 'warn'} role="status"><span class="dot" class:warn={status.tone === 'warn'} class:ok={settings?.decision_model_status === 'ready'} aria-hidden="true"></span>{status.text}</p>
  {/if}
</div>

<style>
  .suggestions { display: grid; }
  .row { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--ds-space-4); padding: var(--ds-space-4); cursor: pointer; }
  .row + .row, .model-row, .status { border-top: 1px solid var(--ds-color-border-subtle); }
  .row-text { display: grid; gap: var(--ds-space-1); max-width: 58ch; }
  .row-text strong { font-size: var(--ds-font-control); }
  .row-text small { color: var(--ds-color-muted); font-size: var(--ds-font-nav); line-height: 1.5; }
  input[type='checkbox'] { width: 20px; height: 20px; min-height: 0; padding: 0; flex: none; margin: var(--ds-space-1) 0 0; accent-color: var(--ds-color-accent); }
  .row.disabled, .suggestions.pending .row, .suggestions.pending .model-row { opacity: 0.55; }
  .model-row { display: flex; align-items: center; justify-content: space-between; gap: var(--ds-space-4); padding: var(--ds-space-3) var(--ds-space-4); }
  .model-row label { font-size: var(--ds-font-control); }
  .model-row select { max-width: 60%; font-size: var(--ds-font-control); color: var(--ds-color-text); background: var(--ds-color-field); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-2) var(--ds-space-3); }
  .status { display: flex; align-items: flex-start; gap: var(--ds-space-2); margin: 0; padding: var(--ds-space-3) var(--ds-space-4); font-size: var(--ds-font-nav); line-height: 1.5; color: var(--ds-color-muted); }
  .status.warn { color: var(--ds-color-danger-text); }
  .dot { width: 8px; height: 8px; border-radius: 50%; flex: none; margin-top: 6px; background: var(--ds-color-muted); }
  .dot.ok { background: var(--ds-color-success); }
  .dot.warn { background: var(--ds-color-danger); }
</style>
