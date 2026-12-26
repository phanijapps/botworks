<script lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { getContext, onMount, tick } from 'svelte';
  import { ChevronLeft, ChevronRight, LoaderCircle, Sparkles } from '@lucide/svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import { selectTabFromKeyboard } from '../../shared/ui/roving';
  import { commitAgentSetup, draftAgentInstructions, getDefaultModel, getModelCatalog, type CatalogModel, inspectAgentSetup, listWardWorkspace, previewAgentPrompt, updateAgent, type AgentDetail, type AgentPromptPatch, type AgentPromptPreview, type AgentPromptPreviewRequest, type AgentSetupAction, type AgentSetupInspection, type AgentSetupLocation, type WardSummary } from '../../shared/api/client';
  import { buildAgentPayload, emptyAgentForm, formFromDetail, validAgentName, type AgentFormState, type AgentConfigurationTarget } from './agent-form-rules';
  import { agentNavigationKey, type RegisterAgentDraft } from '../../shared/ui/agent-navigation';

  let {
    initial = null,
    fromChat = false,
    initialPurpose = '',
    initialSection,
    onsaved,
    oncancel,
  }: {
    initial?: AgentDetail | null;
    fromChat?: boolean;
    initialPurpose?: string;
    initialSection?: AgentConfigurationTarget;
    onsaved: (saved: AgentDetail) => void | Promise<void>;
    oncancel: () => void;
  } = $props();

  const isCreate = $derived(initial === null);
  let form = $state<AgentFormState>(emptyAgentForm());
  let models = $state<CatalogModel[]>([]);
  const agentEfforts = $derived(models.find(model => `${model.provider}/${model.id}` === form.model.trim())?.accepted_efforts ?? []);
  const fields = {
    identity: { label: 'Identity', hint: 'Define the role the agent takes on.', limit: 8192 },
    goal: { label: 'Goal', hint: 'What should the agent reliably achieve?', limit: 2048 },
    soul: { label: 'Soul', hint: 'Define how the agent sounds and what it values.', limit: 32768 },
    procedure: { label: 'Procedure', hint: 'Write standing instructions for how the agent does its work.', limit: 8192 },
    workflow: { label: 'Workflow', hint: 'Describe the order of work for a typical request.', limit: 8192 },
    tools_and_memory: { label: 'Tools & memory', hint: 'Describe when to use the capabilities available to this agent.', limit: 8192 },
    guardrails: { label: 'Guardrails', hint: 'Describe when the agent should ask, stop, or escalate.', limit: 8192 },
    verification: { label: 'Verification', hint: 'Optional checks before reporting a result.', limit: 8192 },
  } as const;
  type DraftSection = keyof typeof fields;
  type Step = DraftSection | 'ward' | 'review';
  type InstructionSection = DraftSection | 'compiled';
  const creationOrder = ['identity', 'goal', 'soul', 'procedure', 'workflow', 'guardrails', 'verification', 'tools_and_memory'] as const;
  let guided = $state(true);
  const detailedPages: ReadonlyArray<{ key: Step; label: string }> = [
    { key: 'ward', label: 'Ward' },
    ...creationOrder.map((key) => ({ key, label: fields[key].label })),
    { key: 'review', label: 'Review' },
  ];
  const pages = $derived<ReadonlyArray<{ key: Step; label: string }>>(guided ? [{ key: 'identity', label: 'Purpose' }, { key: 'ward', label: 'Workspace' }, { key: 'review', label: 'Review' }] : detailedPages);
  const instructionSections: ReadonlyArray<{ key: InstructionSection; label: string }> = [
    ...(['identity', 'soul', 'procedure', 'workflow', 'tools_and_memory', 'guardrails', 'verification'] as const)
      .map((key) => ({ key, label: fields[key].label })),
    { key: 'compiled', label: 'Compiled prompt' },
  ];
  let editPage = $state<'settings' | 'instructions'>('settings');
  let editSection = $state<InstructionSection>('soul');
  let editAdvanced = $state(false);
  let memorySwitch = $state<HTMLInputElement>();
  let promptCopy = $state('');
  let authored = $state({ goal: '', identity: '', soul: '', procedure: '', workflow: '', tools_and_memory: '', guardrails: '', verification: '' });
  const selectedInstruction = $derived(instructionSections.find((item) => item.key === editSection)!);
  const displayedAgentName = $derived(form.displayName.trim() || initial?.name || '');
  let highLevelGoal = $state('');
  let lastSuggestedGoal = '';
  let guidedDetails = $state(false);
  let inspectingFile = $state(false);
  let heading = $state<HTMLHeadingElement>();
  let candidate = $state<{ section: DraftSection | 'name'; text: string }>();
  let visited = $state(0);
  const pageIndex = $derived(pages.findIndex((page) => page.key === step));
  const soulLabels = { inline: 'Custom Markdown', legacy_file: 'Legacy Markdown file', inherited: 'Inherited', absent: 'None' };
  let previewRetry = $state(0);
  let compiled = $state<{ key: string; result?: AgentPromptPreview; error?: string }>();
  const previewRequest = $derived.by((): AgentPromptPreviewRequest | undefined => {
    if (isCreate && step === 'review') {
      return { mode: 'create', draft: { prompt_kind: form.promptKind.trim(), operating_instructions: createInstructions() } };
    }
    if (!isCreate && editPage === 'instructions' && initial?.revision) {
      return { mode: 'configure', name: initial.name, revision: initial.revision, draft: editPromptPatch() };
    }
    return undefined;
  });
  const previewKey = $derived(previewRequest ? JSON.stringify(previewRequest) : '');
  const previewCurrent = $derived(!!previewKey && compiled?.key === previewKey && !compiled.error && !!compiled.result);
  const prompt = $derived(compiled?.result?.compiled_prompt ?? '');
  const previewError = $derived(compiled?.key === previewKey ? compiled?.error : undefined);
  $effect(() => {
    const request = previewRequest;
    const key = previewKey;
    void previewRetry;
    promptCopy = '';
    if (!request) {
      compiled = undefined;
      return;
    }
    const controller = new AbortController();
    const timer = setTimeout(async () => {
      const result = await previewAgentPrompt(request, controller.signal);
      if (controller.signal.aborted || previewKey !== key) return;
      compiled = result.ok ? { key, result: result.data } : { key, error: result.error, result: compiled?.result };
    }, 180);
    return () => { clearTimeout(timer); controller.abort(); };
  });
  let seededFor = '';
  let initialForm = '';
  let initialAuthoring = '';
  let confirmDiscard = $state(false);
  let leaving = false;
  let draftEpoch = 0;
  const registerDraft = getContext<RegisterAgentDraft | undefined>(agentNavigationKey);
  function hasDraft() {
    return !leaving && !!((isCreate && (step !== (guided ? 'identity' : 'ward') || wardName || wardPath || form.displayName || highLevelGoal)) ||
      initialForm !== JSON.stringify(form) || JSON.stringify(authored) !== initialAuthoring);
  }
  function discardAndLeave() {
    leaving = true;
    oncancel();
  }
  function leaveEditor() {
    if (saving) return;
    if (hasDraft()) confirmDiscard = true;
    else discardAndLeave();
  }
  $effect(() => {
    const key = initial ? `edit:${initial.name}:${initial.source ?? ''}` : 'create';
    if (key !== seededFor) {
      seededFor = key;
      const next = initial ? formFromDetail(initial) : emptyAgentForm();
      if (!initial) next.generativeUI = true;
      authored = {
        goal: initial?.operating_instructions?.goal ?? '',
        identity: initial?.operating_instructions?.identity ?? '',
        procedure: initial?.operating_instructions?.procedure ?? '',
        tools_and_memory: initial?.operating_instructions?.tools_and_memory ?? '',
        workflow: initial?.operating_instructions?.workflow ?? '',
        guardrails: initial?.operating_instructions?.guardrails ?? '',
        verification: initial?.operating_instructions?.verification ?? '',
        soul: initial?.soul ?? '',
      };
      initialAuthoring = JSON.stringify(authored);
      initialForm = JSON.stringify(next);
      form = next;
      if (!initial) highLevelGoal = initialPurpose.slice(0, 2048);
      error = '';
    }
  });
  let wards = $state<WardSummary[]>([]);
  const wardFolder = $derived(wards.find((ward) => ward.name === form.ward)?.location?.path);
  let vaultRoot = $state('');
  let step = $state<Step>('identity');
  let wardMode = $state<'default' | 'custom'>('default');
  let wardName = $state('');
  let manualWard = false;
  let wardPath = $state('');
  let defaultModel = $state('');
  let drafting = $state(false);
  let draftError = $state('');
  let inspected = $state<{ key: string; result: AgentSetupInspection }>();
  let action = $state<AgentSetupAction>();
  let confirmed = $state(false);
  let allowRemote = $state(false);
  let attempt: { key: string; id: string } | undefined;
  const actionLabels: Record<AgentSetupAction, string> = {
    create: 'Create ward folder',
    recreate: 'Recreate ward folder',
    reconnect: 'Reconnect this folder',
    relink: 'Relink moved folder',
    initialize: 'Initialize this folder',
    keep: 'Keep ward files',
    replace: 'Replace ward runtime files',
  };
  const wardSlug = $derived(wardName.trim());
  const customPath = $derived(wardPath.trim());
  const location = $derived<AgentSetupLocation>({ name: wardSlug, ...(wardMode === 'custom' ? { path: customPath } : {}) });
  const locationKey = $derived(JSON.stringify(location));
  const inspection = $derived(inspected?.key === locationKey ? inspected.result : undefined);
  const keepInstructions = $derived(inspection?.has_instructions && action !== 'replace');
  const defaultPath = $derived(vaultRoot && `${vaultRoot.replace(/[\\/]$/, '')}${vaultRoot.includes('\\') ? '\\' : '/'}${wardSlug || 'project-notes'}`);
  let wardsFailed = $state(false);
  let wardsLoading = $state(true);
  async function loadWards() {
    wardsLoading = true;
    wardsFailed = false;
    try {
      const result = await listWardWorkspace();
      vaultRoot = result.vault_root;
      wards = result.wards.filter((ward) => !ward.location?.orphaned);
    }
    catch { wardsFailed = true; }
    finally { wardsLoading = false; }
  }
  let saving = $state(false);
  let error = $state('');
  let advanced = $state(false);
  let nameField = $state<HTMLInputElement>();
  let displayField = $state<HTMLInputElement>();
  let nameOpen = $state(false);
  let manualName = false;
  const invalidName = $derived(isCreate && /^(Name must|duplicate_name:)/.test(error));
  const advancedError = $derived(!invalidName && /^(Enter an absolute|Select or enter|Max steps|Max parallel|Memory recall limit)/.test(error));
  function agentHandle(value: string) {
    return value.toLowerCase().trim().replace(/^[^a-z]+/, '').replace(/[^a-z0-9]+/g, '-').slice(0, 64).replace(/-$/, '');
  }
  function updateDisplayName(event: Event & { currentTarget: HTMLInputElement }) {
    if (isCreate && !manualName) form.name = agentHandle(event.currentTarget.value);
  }
  const builtDraft = $derived(isCreate ? buildAgentPayload({ ...form, ward: wardSlug, systemPrompt: '' }, true) : null);
  const draftName = $derived(form.name.trim());
  onMount(() => {
    void loadWards();
    void getModelCatalog().then(catalog => models = catalog.models ?? []).catch(() => {});
    if (!isCreate && initialSection) {
      if (initialSection === 'instructions') showInstruction('identity');
      else { editPage = 'settings'; editAdvanced = initialSection === 'workspace' || initialSection === 'model'; }
      void tick().then(() => {
        const form = document.querySelector<HTMLElement>('.configure-agent');
        const field = initialSection === 'model' ? 'input[placeholder="provider/model-id"]' : initialSection === 'workspace' ? '#configure-advanced select' : initialSection === 'memory' ? '[aria-label="Alaya memory"]' : initialSection === 'responses' ? '[aria-label="Generative UI"]' : '#authoring-identity';
        form?.querySelector<HTMLElement>(field)?.focus();
      });
    }
    if (isCreate) {
      void getDefaultModel().then((model) => { defaultModel = model; });
      void tick().then(() => guided ? displayField?.focus() : heading?.focus());
    }
    return registerDraft?.(hasDraft);
  });

  async function go(next: Step) {
    if (guided && step === 'identity' && next !== 'identity') {
      if (!form.displayName.trim() || !highLevelGoal.trim()) { error = 'Enter a display name and purpose.'; return; }
      if (!validAgentName(draftName)) { error = 'Name must start with a letter and use lowercase letters, numbers or hyphens.'; nameOpen = true; return; }
      if (!manualWard) wardName = draftName;
    }
    if (guided && next === 'review') {
      if (!inspection || !action || (action === 'replace' && !confirmed)) next = 'ward';
      else suggestInstructions();
    }
    draftEpoch++;
    if (guided && !pages.some(page => page.key === next)) { next = 'review'; guidedDetails = true; }
    step = next;
    visited = Math.max(visited, pages.findIndex((page) => page.key === next));
    candidate = undefined;
    draftError = '';
    await tick();
    heading?.focus();
  }

  async function toggleAuthoring() {
    guided = !guided;
    visited = 0;
    error = '';
    await go(guided ? 'identity' : 'ward');
  }

  function suggestInstructions() {
    if (!authored.goal.trim() || authored.goal === lastSuggestedGoal) {
      authored.goal = highLevelGoal.trim();
      lastSuggestedGoal = authored.goal;
    }
    if (!authored.workflow.trim()) authored.workflow = 'Understand the request, use the available information and tools, verify the result, and explain the outcome clearly.';
    if (!authored.guardrails.trim()) authored.guardrails = 'Ask before taking actions outside the requested scope. Explain uncertainty and limitations.';
  }

  async function generateDraft(section: DraftSection | 'name') {
    if (!highLevelGoal.trim() || drafting || !inspection) return;
    drafting = true;
    candidate = undefined;
    draftError = '';
    try {
      const earlier = creationOrder;
      const entries = earlier.slice(0, earlier.indexOf(section as DraftSection) < 0 ? 0 : earlier.indexOf(section as DraftSection));
      const epoch = ++draftEpoch;
      const snapshot = JSON.stringify([highLevelGoal, authored, step, locationKey, inspection.fingerprint]);
      const result = await draftAgentInstructions({
        goal: section !== 'goal' && authored.goal.trim() ? authored.goal.trim() : highLevelGoal.trim(), section,
        notes: entries.filter((key) => key !== 'soul' && authored[key].trim()).map((key) => fields[key].label + ': ' + authored[key].slice(0, 512)).join('\n\n'),
        setup_location: location, setup_fingerprint: inspection.fingerprint,
      });
      if (epoch !== draftEpoch || snapshot !== JSON.stringify([highLevelGoal, authored, step, locationKey, inspection?.fingerprint])) return;
      if (!result.ok) draftError = result.error;
      else if (result.data.section_text) candidate = { section, text: result.data.section_text };
      else draftError = 'The model did not return a draft for this section.';
    } finally { drafting = false; }
  }

  function acceptDraft() {
    if (!candidate) return;
    if (candidate.section === 'name') {
      form.displayName = candidate.text.slice(0, 256);
      if (!manualName) form.name = agentHandle(form.displayName);
    } else authored[candidate.section] = candidate.text.slice(0, fields[candidate.section].limit);
    candidate = undefined;
  }

  async function importMarkdown(section: 'identity' | 'soul', event: Event & { currentTarget: HTMLInputElement }) {
    const file = event.currentTarget.files?.[0];
    event.currentTarget.value = '';
    if (!file || inspectingFile) return;
    draftError = '';
    if (file.size > fields[section].limit) {
      draftError = `Choose a Markdown file up to ${fields[section].limit / 1024} KiB.`;
      return;
    }
    inspectingFile = true;
    try {
      authored[section] = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(await file.arrayBuffer());
      candidate = undefined;
    } catch {
      draftError = 'Could not read this UTF-8 Markdown file.';
    } finally {
      inspectingFile = false;
    }
  }

  function createInstructions(): NonNullable<AgentPromptPatch['operating_instructions']> {
    return Object.fromEntries(creationOrder.filter((key) => authored[key] !== '').map((key) => [key, authored[key]]));
  }

  function editPromptPatch(): AgentPromptPatch {
    const changed = creationOrder.filter((key) => authored[key] !==
      ((key === 'soul' ? initial?.soul : initial?.operating_instructions?.[key]) ?? ''));
    const patch: AgentPromptPatch = {};
    if (changed.length) patch.operating_instructions = Object.fromEntries(changed.map((key) => [key, authored[key]]));
    if (form.promptKind.trim() !== (initial?.prompt_kind ?? '')) patch.prompt_kind = form.promptKind.trim();
    if (form.systemPrompt !== (initial?.system_prompt ?? '')) {
      patch.system_prompt = form.systemPrompt;
      if (initial?.legacy_source_revision) patch.legacy_source_revision = initial.legacy_source_revision;
    }
    return patch;
  }

  function showInstruction(section: InstructionSection) {
    editPage = 'instructions';
    editSection = section;
    draftError = '';
    promptCopy = '';
  }

  async function openMemorySettings() {
    editPage = 'settings';
    editAdvanced = false;
    await tick();
    memorySwitch?.focus();
  }

  async function copyCompiledPrompt() {
    if (!previewCurrent || !prompt) return;
    try {
      const key = previewKey;
      await navigator.clipboard.writeText(prompt);
      if (key === previewKey) promptCopy = 'Prompt copied.';
    } catch {
      promptCopy = 'Select the prompt text to copy it.';
    }
  }

  function validateEdit() {
    const bytes = new TextEncoder();
    if (bytes.encode(form.description.trim()).length > 2048) {
      editPage = 'settings';
      return 'Purpose must be up to 2,048 bytes of text.';
    }
    if (bytes.encode(authored.goal).length > fields.goal.limit) {
      showInstruction('identity');
      return 'Goal must be up to 2,048 bytes of text.';
    }
    const oversized = instructionSections.find(({ key }) => key !== 'compiled' && key !== 'soul' && bytes.encode(authored[key]).length > 8192);
    if (oversized) {
      showInstruction(oversized.key);
      return `${oversized.label} must be up to 8,192 bytes of text.`;
    }
    return '';
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (saving || drafting || inspectingFile) return;
    if (isCreate && guided && step === 'identity') {
      if (!form.displayName.trim() || !highLevelGoal.trim()) { error = 'Enter a display name and high-level goal.'; return; }
      if (!validAgentName(draftName)) { error = 'Name must start with a letter and use lowercase letters, numbers or hyphens.'; nameOpen = true; return; }
      await go('ward');
      return;
    }
    if (isCreate && step === 'ward') {
      if (!/^[a-z][a-z0-9-]{1,63}$/.test(wardSlug)) {
        error = 'Use 2–64 lowercase letters, numbers or hyphens for the ward name. Start with a letter.';
        return;
      }
      if (wardMode === 'custom' && !wardPath.trim()) {
        error = 'Enter an absolute path for the new ward.';
        return;
      }
      error = '';
      if (!inspection) {
        saving = true;
        try {
          const key = locationKey;
          const result = await inspectAgentSetup(location);
          if (key !== locationKey) return;
          if (!result.ok) { error = result.error; return; }
          inspected = { key, result: result.data };
          action = result.data.actions.find((choice) => choice !== 'replace');
          confirmed = false;
          allowRemote = false;
          if (action !== 'create') return;
        } finally { saving = false; }
      }
      if (!action || (action === 'replace' && !confirmed)) return;
      if (guided) { await go('review'); }
      else { await go('identity'); displayField?.focus(); }
      return;
    }
    if (isCreate && (!inspection || !action)) { await go('ward'); return; }
    if (isCreate && step !== 'review') {
      error = '';
      if (step === 'identity' && (!form.displayName.trim() || !highLevelGoal.trim())) {
        error = 'Enter a display name and high-level goal.';
      } else if (step === 'identity' && !validAgentName(draftName)) {
        error = 'Name must start with a letter and use lowercase letters, numbers or hyphens.';
        nameOpen = true;
      } else if ((step === 'goal' || step === 'workflow' || step === 'guardrails') && !authored[step].trim()) {
        error = 'Write this section or use a generated draft.';
      }
      if (!error) await go(pages[pageIndex + 1].key);
      return;
    }
    if (isCreate) {
      if (guided && !previewCurrent) { error = 'Wait for the current instruction preview or retry compilation.'; return; }
      const missing = !form.displayName.trim() || !highLevelGoal.trim() || !validAgentName(draftName) ? 'identity' :
        (['goal', 'workflow', 'guardrails'] as const).find((key) => !authored[key].trim());
      if (missing) { await go(missing); error = 'Complete this step before creating the agent.'; return; }
    }
    const oversized = creationOrder.find((key) => new TextEncoder().encode(authored[key]).length > fields[key].limit);
    if (oversized) {
      if (isCreate) await go(oversized);
      else showInstruction(oversized === 'goal' ? 'identity' : oversized);
      error = `${fields[oversized].label} must be up to ${fields[oversized].limit.toLocaleString()} bytes of UTF-8 text.`;
      return;
    }
    if (!isCreate) {
      error = initial?.revision ? validateEdit() : 'Reopen the agent to get its current configuration revision.';
      if (error) return;
    }
    const built = builtDraft ?? buildAgentPayload(form, false);
    if (built.error) {
      error = built.error;
      if (isCreate && !validAgentName(draftName)) {
        nameOpen = true;
        await tick();
        nameField?.focus();
      } else if (isCreate) advanced = true;
      else {
        editPage = 'settings';
        editAdvanced = true;
      }
      return;
    }
    saving = true;
    error = '';
    try {
      const res = isCreate && inspection && action
        ? await saveSetup(built.create!, inspection, action)
        : await updateAgent(initial!.name, {
          ...built.update!,
          reasoning_effort: form.model.trim() === (initial?.model ?? '') && (form.reasoningEffort ?? '') === (initial?.reasoning_effort ?? '') ? undefined : built.update?.reasoning_effort,
          system_prompt: undefined,
          prompt_kind: undefined,
          revision: initial?.revision,
          ...(initial?.revision ? { prompt_patch: editPromptPatch() } : {}),
        });
      if (!res.ok) {
        error = res.error;
        if (isCreate && res.code === 'ward_location_conflict') {
          inspected = undefined;
          step = 'ward';
        } else if (isCreate && res.code === 'duplicate_name') {
          step = 'identity';
          error = `duplicate_name: ${error}`;
          nameOpen = true;
          await tick();
          nameField?.focus();
        }
        return;
      }
      leaving = true;
      await onsaved(res.data);
    } finally {
      saving = false;
    }
  }

  function saveSetup(agent: NonNullable<ReturnType<typeof buildAgentPayload>['create']>, state: AgentSetupInspection, choice: AgentSetupAction) {
    const payload = {
      location, fingerprint: state.fingerprint, action: choice,
      agent: {
        ...agent, ward_default: undefined, system_prompt: undefined, ward_prompt: false,
        description: authored.goal.trim(), operating_instructions: createInstructions(),
      },
      ...(choice === 'replace' ? { confirm_replace: confirmed } : {}),
      ...(allowRemote && (choice === 'recreate' || choice === 'replace') ? { allow_remote: true } : {}),
    };
    const key = JSON.stringify(payload);
    if (attempt?.key !== key) {
      const random = Array.from(crypto.getRandomValues(new Uint8Array(16)), byte => byte.toString(16).padStart(2, '0')).join('');
      const id = [random.slice(0, 8), random.slice(8, 12), random.slice(12, 16), random.slice(16, 20), random.slice(20)].join('-');
      attempt = { key, id };
    }
    return commitAgentSetup({ ...payload, operation_id: attempt.id });
  }
</script>

<svelte:window onbeforeunload={(event) => { if (hasDraft()) event.preventDefault(); }} />

{#snippet wardAssignment()}
  <label>
    <span class="field-label">Ward</span>
    <select bind:value={form.ward} disabled={initial?.ward_prompt} required>
      <option value="">Choose a ward</option>
      {#if form.ward && !wards.some((ward) => ward.name === form.ward)}<option value={form.ward}>{form.ward}</option>{/if}
      {#each wards as ward (ward.name)}<option value={ward.name}>{ward.name}</option>{/each}
    </select>
  </label>
  {#if wardsLoading}
    <p class="muted">Loading wards…</p>
  {:else if wardsFailed}
    <button type="button" class="studio-btn" onclick={() => void loadWards()}>Retry loading wards</button>
  {/if}
  {#if form.ward}
    <label class="radio"><input type="checkbox" bind:checked={form.wardDefault} /> Default agent for this ward</label>
  {/if}
{/snippet}

{#snippet promptField()}
  <label>
    <span class="field-label">Instructions</span>
    <textarea class="prompt-box" rows={4} bind:value={form.systemPrompt} placeholder="Describe how this agent should work."></textarea>
  </label>
{/snippet}

{#snippet additionalFields()}
  <button type="button" class="advanced-toggle" aria-expanded={advanced} aria-controls="agent-advanced" onclick={() => (advanced = !advanced)}>
    <ChevronRight size={16} class={advanced ? 'expanded' : ''} /> Advanced
  </button>
  <div class="advanced-fields" id="agent-advanced" hidden={!advanced}>
    {#if advancedError}<p class="form-err" role="alert">{error}</p>{/if}
    {@render advancedFields()}
  </div>
{/snippet}

{#snippet advancedFields()}
  <div class="grid-three">
    <label>
      <span class="field-label">Model pin (optional)</span>
      <input class="mono" type="text" bind:value={form.model} oninput={() => form.reasoningEffort = ""} placeholder="provider/model-id" />
    </label>
    {#if agentEfforts.length || form.reasoningEffort}
      <label>
        <span class="field-label">Reasoning effort</span>
        <select bind:value={form.reasoningEffort}>
          <option value="">Default</option>
          {#if form.reasoningEffort && !agentEfforts.includes(form.reasoningEffort)}
            <option value={form.reasoningEffort}>{form.reasoningEffort} (unavailable)</option>
          {/if}
          {#each agentEfforts as effort}
            <option value={effort}>{effort === 'xhigh' ? 'X-High' : effort.charAt(0).toUpperCase() + effort.slice(1)}</option>
          {/each}
        </select>
      </label>
    {/if}
    <label>
      <span class="field-label">Compaction</span>
      <select bind:value={form.compaction}>
        <option value="">Default</option>
        <option value="clear">Clear tool junk</option>
        <option value="input-guard">Input guard only</option>
        <option value="none">None</option>
      </select>
    </label>
    <label>
      <span class="field-label">Prompt kind (optional)</span>
      <input class="mono" type="text" bind:value={form.promptKind} placeholder="research" />
    </label>
  </div>

  <div class="grid-three">
    <label>
      <span class="field-label">Max steps (0–96)</span>
      <input class="tabular" type="number" min="0" max="96" bind:value={form.maxSteps} placeholder="32" />
    </label>
    <label>
      <span class="field-label">Max parallel subagents (0–16)</span>
      <input class="tabular" type="number" min="0" max="16" bind:value={form.maxParallel} placeholder="daemon default" />
    </label>
    <label>
      <span class="field-label">Memory recall limit (0–64)</span>
      <input class="tabular" type="number" min="0" max="64" bind:value={form.memoryRecallLimit} />
    </label>
  </div>

  <div class="grid-two">
    <fieldset class="fieldset">
      <legend class="studio-section-label">Tools</legend>
      <div class="radio-row">
        <label class="radio"><input type="radio" bind:group={form.toolsMode} value="all" /><span>All</span></label>
        <label class="radio"><input type="radio" bind:group={form.toolsMode} value="none" /><span>None</span></label>
        <label class="radio"><input type="radio" bind:group={form.toolsMode} value="custom" /><span>Allowlist</span></label>
      </div>
      {#if form.toolsMode === 'custom'}
        <input class="mono" type="text" bind:value={form.toolsCSV} placeholder="shell, memory_recall, read" aria-label="Tool allowlist" />
      {/if}
    </fieldset>

    <fieldset class="fieldset">
      <legend class="studio-section-label">MCP servers</legend>
      <div class="radio-row">
        <label class="radio"><input type="radio" bind:group={form.mcpsMode} value="all" /><span>All</span></label>
        <label class="radio"><input type="radio" bind:group={form.mcpsMode} value="none" /><span>None</span></label>
        <label class="radio"><input type="radio" bind:group={form.mcpsMode} value="custom" /><span>Allowlist</span></label>
      </div>
      {#if form.mcpsMode === 'custom'}
        <input class="mono" type="text" bind:value={form.mcpsCSV} placeholder="github, docs" aria-label="MCP allowlist" />
      {/if}
    </fieldset>
  </div>

  <div class="checks-row">
    <label class="check"><input type="checkbox" bind:checked={form.memoryRecall} /><span>Shared Alaya memory recall</span></label>
    <label class="check"><input type="checkbox" bind:checked={form.skills} /><span>Allow skill discovery</span></label>
  </div>

  <label>
    <span class="field-label">Allowed subagents (comma-separated, empty = all)</span>
    <input class="mono" type="text" bind:value={form.allowedSubagentsCSV} placeholder="reviewer-agent, research-agent" />
  </label>

{/snippet}

{#snippet authoringField(section: DraftSection, generate = false)}
  <div class="writing-field">
    <div class="field-head">
      <label class="field-label" for={'authoring-' + section}>{fields[section].label}</label>
      <div class="field-actions">
        {#if section === 'soul' || section === 'identity'}
          <input type="file" accept=".md,.markdown,text/markdown,text/plain" hidden onchange={(event) => void importMarkdown(section, event)} />
          <button class="studio-btn" type="button" disabled={saving || drafting || inspectingFile} onclick={(event) => event.currentTarget.parentElement?.querySelector<HTMLInputElement>('input[type=file]')?.click()}>Import {fields[section].label} Markdown</button>
        {/if}
        {#if generate}
          <button class="studio-btn" type="button" aria-busy={drafting} disabled={saving || drafting || inspectingFile || !defaultModel || !highLevelGoal.trim()}
            title={defaultModel ? undefined : 'Choose a default model in Quick Chat'} onclick={() => void generateDraft(section)}>
            {#if drafting}<LoaderCircle size={16} aria-hidden="true" />{:else}<Sparkles size={16} aria-hidden="true" />{/if}
            {section === 'soul' ? 'Draft Soul' : 'Generate draft'}
          </button>
        {/if}
      </div>
    </div>
    <textarea id={'authoring-' + section} class:mono={section === 'soul'} rows={section === 'soul' ? 10 : isCreate && guided ? 3 : 6}
      bind:value={authored[section]} maxlength={fields[section].limit} placeholder={fields[section].hint}></textarea>
    {#if section === 'soul'}<p class="muted caption">Paste or import Markdown. Leave it empty to inherit the default persona.</p>{/if}
  </div>
{/snippet}

{#snippet promptPreview(configure = false)}
  <section class="configure-prompt" class:expanded-prompt={configure && editSection === 'compiled'} aria-label="Compiled system prompt">
    <header><h3>Compiled system prompt</h3>
      <button type="button" class="studio-btn" disabled={!previewCurrent || !prompt} onclick={() => void copyCompiledPrompt()}>Copy</button>
    </header>
    {#if previewError}
      <p class="caption" role="status">{previewError}{#if prompt} Showing the last successful preview.{/if}</p>
      <p><button type="button" class="studio-btn" onclick={() => { compiled = { key: '', result: compiled?.result }; previewRetry++; }}>Retry preview</button></p>
    {:else if !previewCurrent && previewRequest}
      <p class="muted caption" role="status">{prompt ? 'Draft changed. Updating preview…' : 'Compiling preview…'}</p>
    {:else if !previewRequest}
      <p class="muted caption">Reopen the agent to load a current preview.</p>
    {/if}
    {#if previewCurrent && compiled?.result}
      <p class="muted caption">Soul · {soulLabels[compiled.result.soul_source]}{compiled.result.legacy_source === 'shared' ? ' · Shared ward instructions are added at run time.' : compiled.result.legacy_source === 'dedicated' ? ' · Includes dedicated legacy instructions.' : compiled.result.legacy_source === 'inline' ? ' · Includes existing inline instructions.' : ''}</p>
    {/if}
    <!-- svelte-ignore a11y_no_noninteractive_tabindex (The scrollable prompt needs keyboard access.) -->
    <pre class="mono" tabindex="0" role="region" aria-label={configure ? 'Read-only compiled prompt' : 'System prompt preview'}>{prompt || (previewCurrent ? 'This agent uses run-time guidance.' : '')}</pre>
    <p class="muted caption">Ward policy and session context are added at run time.</p>
    {#if promptCopy}<p class="caption" role="status">{promptCopy}</p>{/if}
  </section>
{/snippet}

{#snippet settings()}
  <section class="writing-field">
    <h3>Bash</h3>
    <p class="muted">The agent uses the {brand.name} CLI in Bash to access permitted MCP tools and skills.</p>
  </section>
  <section class="writing-field">
    <h3>Memory</h3>
    <label class="check"><input type="checkbox" bind:checked={form.alayaEnabled} /><span>Enable Alaya memory</span></label>
    <p class="muted caption">The ward’s MEMORY.md remains available in either mode.</p>
  </section>
  <section class="writing-field">
    <h3>Replies</h3>
    <label class="check"><input type="checkbox" bind:checked={form.generativeUI} /><span>Generative UI</span></label>
    <p class="muted caption">Allow generated result cards on eligible agent replies.</p>
  </section>
  {@render additionalFields()}
{/snippet}

{#if isCreate}
  <!-- svelte-ignore a11y_no_noninteractive_element_interactions (Escape follows the same draft confirmation as Cancel.) -->
  <form class="agent-form authoring-wizard" class:guided aria-label="Create agent" novalidate onsubmit={submit} oninput={() => { draftEpoch++; }}
    onkeydown={(event) => {
      if (event.key === 'Escape' && !confirmDiscard && !event.defaultPrevented) {
        event.preventDefault();
        leaveEditor();
      }
    }}>
    <header class="form-head">
      <div><h2>New agent</h2><p class="muted caption">Step {pageIndex + 1} of {pages.length}</p></div>
      <button type="button" class="studio-btn" disabled={saving || drafting || inspectingFile} onclick={() => void toggleAuthoring()}>{guided ? 'Detailed authoring' : 'Guided setup'}</button>
    </header>
    <div class="authoring-layout">
      <nav class="authoring-nav" aria-label="Agent setup steps">
        {#each pages as page, index (page.key)}
          <button class="studio-btn" type="button" aria-current={page.key === step ? 'step' : undefined}
            disabled={index > visited || saving || drafting || inspectingFile} onclick={() => { error = ''; void go(page.key); }}>
            {page.label}
          </button>
        {/each}
      </nav>
      <div class="authoring-body">
        <h3 bind:this={heading} tabindex="-1">{guided ? (step === 'identity' ? 'What should your agent do?' : step === 'ward' ? 'Where can it work?' : 'Review your agent') : pages[pageIndex].label}</h3>
        {#if error && (!invalidName || step !== 'identity')}<p class="form-err" role="alert">{error}</p>{/if}
        {#if step === 'ward'}
          {#if guided}<p class="muted">A workspace is a local folder for your agent's notes and saved work, called a ward in {brand.name}.</p>{/if}
          <fieldset class="location-options">
            <legend class="field-label">Ward location</legend>
            <label class="location-option">
              <input type="radio" name="ward-location" bind:group={wardMode} value="default" aria-labelledby="ward-location-default" aria-describedby={vaultRoot ? 'ward-location-root' : undefined} />
              <span id="ward-location-default">Default location</span>
              {#if vaultRoot}<code id="ward-location-root" class="muted">{vaultRoot}</code>{/if}
            </label>
            <label class="location-option">
              <input type="radio" name="ward-location" bind:group={wardMode} value="custom" />
              <span>Choose a location</span>
            </label>
          </fieldset>
          <label><span class="field-label">Ward name</span>
            <input bind:value={wardName} oninput={() => { manualWard = true; }} placeholder="project-notes" maxlength="64" />
          </label>
          {#if wardMode === 'custom'}
            <label><span class="field-label">New folder path</span>
              <input class="mono" bind:value={wardPath} placeholder={defaultPath || 'Enter an absolute path'} />
            </label>
            <p class="muted caption">Enter the full path for the new folder.</p>
          {/if}
          {#if wardMode === 'custom' ? customPath : defaultPath}
            <p class="muted caption destination">New folder <code>{wardMode === 'custom' ? customPath : defaultPath}</code></p>
          {:else if wardMode === 'default' && wardsFailed}
            <p class="muted caption">{brand.name} will create the folder in the configured ward location.</p>
            <button class="studio-btn" type="button" onclick={() => void loadWards()}>Retry loading location</button>
          {/if}
          {#if inspection && (inspection.actions[0] !== 'create' || inspection.actions.length > 1)}
            {#if inspection.message}<p role="status" class="muted caption">{inspection.message}</p>{/if}
            {#if inspection.registered_path && inspection.registered_path !== inspection.path}
              <button type="button" class="studio-btn" onclick={() => {
                wardMode = 'custom';
                wardPath = inspection?.registered_path ?? '';
              }}>Use registered location</button>
            {/if}
            {#if inspection.actions.length}
              <fieldset class="location-options">
                <legend class="field-label">Ward recovery</legend>
                {#each inspection.actions as choice (choice)}
                  <label class="location-option">
                    <input type="radio" name="ward-recovery" value={choice} bind:group={action} onchange={() => (confirmed = false)} />
                    <span>{actionLabels[choice]}</span>
                  </label>
                {/each}
              </fieldset>
            {/if}
            {#if action === 'replace'}
              <p class="form-err ward-context">This replaces all files in <code>{inspection.path}/.zbot/</code>, including instructions, memory, daily history, skills, and configuration. Your ward notes and conversations stay available.</p>
              <label class="check"><input type="checkbox" bind:checked={confirmed} /><span>Replace all ward runtime files</span></label>
            {:else if action === 'recreate'}
              <p class="muted caption">The folder is missing. Recreating it keeps the same ward identity and starts with fresh runtime files. If you moved it, choose its current location to relink it.</p>
            {:else if keepInstructions}
              <p class="muted caption">The agent will use the ward’s saved instructions.</p>
            {/if}
            {#if inspection.locality_unknown}
              <p class="muted caption">The previous model policy is unavailable. This ward will require local models unless you change that choice.</p>
              {#if inspection.registered_path && (action === 'recreate' || action === 'replace')}
                <label class="check"><input type="checkbox" bind:checked={allowRemote} /><span>Allow remote models after recovery</span></label>
              {/if}
            {/if}
          {/if}
          {#if guided}
            <section class="writing-field"><h3>AI model</h3><p>{form.model || defaultModel || 'Workspace default'}</p><p class="muted caption">{inspection?.local_only && !allowRemote ? 'This workspace requires a local model.' : 'Model access follows the workspace policy. Online models may receive task content.'}</p></section>
            <section class="writing-field guided-capabilities"><h3>Capabilities</h3>
              <label class="check"><input type="checkbox" bind:checked={form.alayaEnabled} /><span><strong>Remember useful information</strong><small class="muted">Use memory from earlier work. Workspace MEMORY.md remains available.</small></span></label>
              <label class="check"><input type="checkbox" bind:checked={form.generativeUI} /><span><strong>Rich responses</strong><small class="muted">Show tables and result cards when helpful.</small></span></label>
              <p class="muted caption">Manage skills and connections after creation.</p>
            </section>
            {@render additionalFields()}
          {/if}
        {:else if step === 'identity'}
          <div class="writing-field">
            <div class="field-head">
              <label class="field-label" for="agent-display-name">{guided ? 'Agent name' : 'Display name'}</label>
              {#if !guided}<button type="button" class="studio-btn" onclick={() => void generateDraft('name')} disabled={!defaultModel || !highLevelGoal.trim() || drafting || !inspection}>
                <Sparkles size={16} aria-hidden="true" /> Suggest name
              </button>{/if}
            </div>
            <input id="agent-display-name" bind:this={displayField!} oninput={updateDisplayName} bind:value={form.displayName} placeholder="Project Notes" maxlength="256" />
          </div>
          <details class="file-name" bind:open={nameOpen}>
            <summary><code>{draftName || 'agent-name'}.yaml</code> <span>Edit file name</span></summary>
            <label><span class="field-label">Name</span>
              <input class="mono" bind:this={nameField!} oninput={() => { manualName = true; }} bind:value={form.name} aria-invalid={invalidName || undefined} />
            </label>
            {#if invalidName}<p class="form-err" role="alert">{error}</p>{/if}
          </details>
          <label><span class="field-label">{guided ? 'Purpose' : 'High-level goal'}</span>
            <textarea rows="3" bind:value={highLevelGoal} placeholder="Describe what you want this agent to help with." maxlength="2048"></textarea>
          </label>
          {#if !guided}{@render authoringField('identity', true)}{:else}<p class="muted caption">Describe what a successful result should look like. Review the instructions before creating the agent.</p>{/if}
        {:else if step === 'tools_and_memory'}
          {@render authoringField('tools_and_memory', true)}
          {@render settings()}
        {:else if step === 'review'}
          {#if guided}
            <div class="guided-summary"><strong>{form.displayName}</strong><p>{highLevelGoal}</p><p class="muted caption">Workspace · {inspection?.path || defaultPath}</p><p class="muted caption">Model · {form.model || defaultModel || 'Workspace default'}</p><p class="muted caption">Memory {form.alayaEnabled ? 'enabled' : 'disabled'} · Rich responses {form.generativeUI ? 'enabled' : 'disabled'}</p></div>
            <p class="muted">Review and edit the suggested instructions. These fields are saved with the agent.</p>
            {@render authoringField('goal', true)}
            {@render authoringField('workflow', true)}
            {@render authoringField('guardrails', true)}
            <details class="editor-details" bind:open={guidedDetails}><summary>Detailed instructions and compiled prompt</summary>
              {#each (['identity', 'soul', 'procedure', 'verification', 'tools_and_memory'] as const) as section (section)}{@render authoringField(section, true)}{/each}
              {@render promptPreview()}
            </details>
            {#if !previewCurrent}<p role="status" class="muted caption">{previewError || 'Compiling the current instructions…'}</p>{#if previewError}<button type="button" class="studio-btn" onclick={() => { compiled = { key: '', result: compiled?.result }; previewRetry++; }}>Retry preview</button>{/if}{/if}
          {:else}
            <p class="muted">Ward <strong>{wardSlug}</strong> · Generative UI {form.generativeUI ? 'on' : 'off'} · Alaya {form.alayaEnabled ? 'on' : 'off'}</p>
            {@render promptPreview()}
          {/if}
        {:else}
          {@render authoringField(step, true)}
        {/if}
        {#if draftError}<p class="form-err" role="alert">{draftError}</p>{/if}
        {#if drafting}<p class="muted" role="status">Generating draft…</p>{/if}
        {#if candidate}
          <section class="suggested-draft" aria-label="Suggested draft">
            <h3>Suggested draft</h3>
            <pre>{candidate.text}</pre>
            <div class="field-actions">
              <button type="button" class="studio-btn" onclick={() => (candidate = undefined)}>Dismiss</button>
              <button type="button" class="studio-btn primary" onclick={acceptDraft}>Use draft</button>
            </div>
          </section>
        {/if}
      </div>
      {#if !guided}<aside class="authoring-context">
        <h3>Agent details</h3>
        <p>{form.displayName || 'Untitled agent'}</p>
        {#if wardSlug}<p class="muted">Ward · {wardSlug}</p>{/if}
        {#if pageIndex > 1 && step !== 'review'}
          <dl>
            {#if highLevelGoal}<dt>High-level goal</dt><dd>{highLevelGoal}</dd>{/if}
            {#each (['goal', 'workflow', 'guardrails'] as const) as section (section)}
              {#if pages.findIndex((page) => page.key === section) < pageIndex && authored[section]}<dt>{fields[section].label}</dt><dd>{authored[section]}</dd>{/if}
            {/each}
          </dl>
        {/if}
      </aside>{/if}
    </div>
    <footer class="authoring-footer">
      {#if pageIndex > 0}
        <button type="button" class="studio-btn wizard-back" disabled={saving || drafting || inspectingFile}
          onclick={() => { error = ''; void go(pages[pageIndex - 1].key); }}>Back</button>
      {/if}
      <button type="button" class="studio-btn" disabled={saving} onclick={leaveEditor}>Cancel</button>
      <button type="submit" class="studio-btn primary" disabled={saving || drafting || inspectingFile || (guided && step === 'review' && !previewCurrent) || (step === 'ward' && !!inspection && (!action || (action === 'replace' && !confirmed)))}>
        {saving ? 'Working…' : step === 'review' ? 'Create agent' : step === 'verification' && !authored.verification.trim() ? 'Skip verification' : 'Continue'}
      </button>
    </footer>
  </form>
{:else}
<form class="agent-form configure-agent" onsubmit={submit} novalidate aria-label={`Configure ${initial?.name}`}>
  <header class="configure-head">
    {#if fromChat}
      <button type="button" class="directory-back" disabled={saving} onclick={leaveEditor}><ChevronLeft size={16} aria-hidden="true" /> Back to chat</button>
    {:else}
      <p class="muted caption">Agents / Configure agent</p>
    {/if}
    <div class="configure-name">
      <span class="configure-avatar" aria-hidden="true">{displayedAgentName.slice(0, 1).toUpperCase()}</span>
      <div><h2>{displayedAgentName}</h2><code class="muted">{'$' + initial?.name}</code></div>
    </div>
    <div role="tablist" tabindex="-1" aria-label="Configure agent pages" onkeydown={selectTabFromKeyboard}>
      <button id="configure-settings-tab" role="tab" type="button" tabindex={editPage === 'settings' ? 0 : -1}
        aria-controls="configure-settings" aria-selected={editPage === 'settings'}
        disabled={saving} onclick={() => (editPage = 'settings')}>Agent settings</button>
      <button id="configure-instructions-tab" role="tab" type="button" tabindex={editPage === 'instructions' ? 0 : -1}
        aria-controls="configure-instructions" aria-selected={editPage === 'instructions'}
        disabled={saving} onclick={() => (editPage = 'instructions')}>Instructions</button>
    </div>
  </header>

  <div class="configure-body">
    {#if error}<p class="form-err" role="alert">{error}</p>{/if}
    <div class="configure-settings" role="tabpanel" id="configure-settings" aria-labelledby="configure-settings-tab" hidden={editPage !== 'settings'}>
      <fieldset class="edit-fields" disabled={saving}>
        <label>
          <span class="field-label">Agent name</span>
          <input type="text" bind:value={form.displayName} placeholder={initial?.name} maxlength={256} />
        </label>
        <label>
          <span class="field-label">Purpose</span>
          <textarea class="prompt-box" rows={3} bind:value={form.description} maxlength={2048} placeholder="What is this agent for?"></textarea>
        </label>
        <div class="configure-preferences">
          <div role="tablist" tabindex="-1" aria-label="Settings sections" onkeydown={selectTabFromKeyboard}>
            <button id="configure-general-tab" role="tab" type="button" tabindex={editAdvanced ? -1 : 0}
              aria-selected={!editAdvanced} aria-controls="configure-general" onclick={() => (editAdvanced = false)}>Settings</button>
            <button id="configure-advanced-tab" role="tab" type="button" tabindex={editAdvanced ? 0 : -1}
              aria-selected={editAdvanced} aria-controls="configure-advanced" onclick={() => (editAdvanced = true)}>Advanced settings</button>
          </div>
          <div role="tabpanel" id="configure-general" aria-labelledby="configure-general-tab" hidden={editAdvanced}>
            <label class="configure-switch-row">
              <span><strong>Alaya memory</strong><span class="muted caption">Recall and remember across sessions. Ward MEMORY.md is always available.</span></span>
              <input type="checkbox" role="switch" aria-label="Alaya memory" bind:this={memorySwitch} bind:checked={form.alayaEnabled} />
            </label>
            <label class="configure-switch-row">
              <span><strong>Generative UI</strong><span class="muted caption">Show cards, tables, and charts when useful in replies.</span></span>
              <input type="checkbox" role="switch" aria-label="Generative UI" bind:checked={form.generativeUI} />
            </label>
          </div>
          <div class="edit-fields advanced-fields" role="tabpanel" id="configure-advanced" aria-labelledby="configure-advanced-tab" hidden={!editAdvanced}>
            {@render wardAssignment()}
            {@render advancedFields()}
          </div>
        </div>
      </fieldset>
      <aside class="authoring-context">
        <h3>Agent details</h3>
        <dl>
          <dt>Ward</dt><dd>{form.ward || 'Unassigned'}</dd>
          {#if wardFolder}<dt>Ward folder</dt><dd>{wardFolder}</dd>{/if}
        </dl>
      </aside>
    </div>
    <div class="configure-instructions" role="tabpanel" id="configure-instructions" aria-labelledby="configure-instructions-tab" hidden={editPage !== 'instructions'}>
      <nav class="authoring-nav configure-index" aria-label="Instruction sections">
        {#each instructionSections as section (section.key)}
          <button type="button" class="studio-btn" aria-current={editSection === section.key ? 'true' : undefined}
            disabled={saving || inspectingFile} onclick={() => showInstruction(section.key)}>{section.label}</button>
        {/each}
      </nav>
      {#if editSection !== 'compiled'}
        <fieldset class="edit-fields instruction-writing" disabled={saving}>
          <h3>{selectedInstruction.label}</h3>
          {@render authoringField(editSection)}
          {#if draftError}<p class="form-err" role="alert">{draftError}</p>{/if}
          {#if editSection === 'identity'}
            {@render authoringField('goal')}
            <div><button type="button" class="studio-btn" disabled={!form.description.trim()}
              onclick={() => (authored.goal = form.description.trim())}>Use purpose as goal</button></div>
            {#if form.systemPrompt || initial?.system_prompt}
              <details class="editor-details">
                <summary>Existing instructions</summary>
                {#if initial?.legacy_source === 'shared'}
                  <p class="muted caption">These shared ward rules apply to every agent in this ward.</p>
                {:else if initial?.ward_prompt}
                  <p class="muted caption">These legacy instructions are stored in the ward.</p>
                {/if}
                {@render promptField()}
              </details>
            {/if}
          {/if}
          {#if editSection === 'tools_and_memory'}
            <p class="muted caption">Bash provides access to permitted MCP tools and skills through the {brand.name} CLI. Availability follows the agent’s settings.</p>
            <div><button type="button" class="studio-btn" onclick={() => void openMemorySettings()}>Change memory settings</button></div>
          {/if}
        </fieldset>
      {/if}
      {@render promptPreview(true)}
    </div>
  </div>
  <footer class="authoring-footer">
    <button type="button" class="studio-btn" disabled={saving} onclick={leaveEditor}>Cancel</button>
    <button type="submit" class="studio-btn primary" disabled={saving || inspectingFile}>{saving ? 'Saving…' : 'Save changes'}</button>
  </footer>
</form>
{/if}

{#if confirmDiscard}
  <Modal label="Discard unsaved changes?" kind="dialog" compact onclose={() => (confirmDiscard = false)}>
    <div class="workspace-dialog">
      <header class="workspace-dialog-head"><h2>Discard unsaved changes?</h2></header>
      <p class="workspace-dialog-content">Your agent edits will be lost.</p>
      <footer class="workspace-dialog-footer">
        <button type="button" class="studio-btn" onclick={() => (confirmDiscard = false)}>Keep editing</button>
        <button type="button" class="studio-btn danger" onclick={discardAndLeave}>Discard changes</button>
      </footer>
    </div>
  </Modal>
{/if}

<style>
  .agent-form.configure-agent { max-width: none; grid-template-rows: auto minmax(0, 1fr) auto; min-height: 0; }
  .configure-head { display: grid; gap: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .configure-head .directory-back { justify-self: start; }
  .configure-name { display: flex; align-items: center; gap: var(--ds-space-3); min-width: 0; overflow-wrap: anywhere; }
  .configure-name h2 { font-size: var(--ds-font-page); font-weight: 650; }
  .configure-avatar { flex: none; display: grid; place-items: center; inline-size: 2.75rem; block-size: 2.75rem; border-radius: var(--ds-radius-control); background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); font-weight: 650; }
  .configure-body { overflow: auto; min-width: 0; padding: var(--ds-space-1); }
  .configure-body > .form-err { margin-bottom: var(--ds-space-4); }
  .configure-settings:not([hidden]) { display: grid; grid-template-columns: minmax(0, 1fr) minmax(10rem, 27%); gap: var(--ds-space-6); align-items: start; }
  .configure-settings .field-label { font-size: var(--ds-font-nav); font-weight: 600; color: var(--ds-color-text); }
  .configure-preferences { border-top: 1px solid var(--ds-color-border-subtle); }
  .configure-preferences .advanced-fields:not([hidden]) { padding-top: var(--ds-space-3); }
  .configure-switch-row { display: flex; min-height: 3.75rem; align-items: center; justify-content: space-between; gap: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); cursor: pointer; }
  .configure-switch-row .caption { display: block; }
  .configure-switch-row input { appearance: none; display: grid; place-items: center start; flex: none; width: 2.25rem; height: 1.375rem; min-height: 0; padding: 0.15rem; margin: 0; border: 1px solid var(--ds-color-border-strong); border-radius: 2rem; background: var(--ds-color-field); color: var(--ds-color-muted); cursor: pointer; }
  .configure-switch-row input::before { content: ''; width: 0.875rem; height: 0.875rem; border-radius: 50%; background: currentColor; }
  .configure-switch-row input:checked { place-items: center end; background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); }
  .configure-instructions:not([hidden]) { display: grid; grid-template-columns: minmax(8rem, 17%) minmax(0, 1fr) minmax(12rem, 38%); gap: var(--ds-space-4); align-items: start; }
  .configure-index button:last-child { margin-top: var(--ds-space-2); }
  .instruction-writing { gap: var(--ds-space-3); }
  .configure-prompt { min-width: 0; border: 1px solid var(--ds-color-border-subtle); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); }
  .configure-prompt header { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--ds-space-2); padding: var(--ds-space-2) var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .configure-prompt pre { margin: 0; padding: var(--ds-space-3); max-block-size: 24rem; overflow: auto; white-space: pre-wrap; overflow-wrap: anywhere; background: var(--ds-color-field); font-size: var(--ds-font-caption); }
  .configure-prompt p { padding: var(--ds-space-2) var(--ds-space-3); }
  .expanded-prompt { grid-column: 2 / -1; }
  @media (max-width: 68rem) {
    .configure-instructions:not([hidden]) { grid-template-columns: 8rem minmax(0, 1fr); }
    .configure-instructions .configure-prompt { grid-column: 2; }
  }
  @media (max-width: 43rem) {
    .configure-settings:not([hidden]), .configure-instructions:not([hidden]) { grid-template-columns: minmax(0, 1fr); }
    .configure-index { flex-direction: row; flex-wrap: wrap; }
    .configure-index button:last-child { margin-top: 0; }
    .configure-prompt { grid-column: 1; }
  }
  .edit-fields { display: grid; gap: var(--ds-space-4); min-width: 0; padding: 0; border: 0; }
  .authoring-wizard { display: grid; grid-template-rows: auto minmax(0, 1fr) auto; gap: var(--ds-space-4); min-height: 0; }
  .authoring-wizard.guided { width: min(100%, 700px); margin-inline: auto; }
  .guided .authoring-layout { grid-template-columns: minmax(0, 1fr); align-content: start; }
  .guided .authoring-nav { flex-direction: row; border-bottom: 1px solid var(--ds-color-border-subtle); padding-bottom: var(--ds-space-3); }
  .guided .authoring-nav button { flex: 1; justify-content: center; }
  .guided .authoring-body { padding: var(--ds-space-4); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); }
  .guided-capabilities .check { align-items: flex-start; gap: var(--ds-space-3); padding-block: var(--ds-space-2); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .guided-capabilities .check span { display: grid; gap: var(--ds-space-1); }
  .guided-summary { display: grid; gap: var(--ds-space-1); padding-bottom: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); overflow-wrap: anywhere; }
  .authoring-wizard > .authoring-layout { overflow: auto; padding: var(--ds-space-1); align-items: start; }
  .authoring-layout { display: grid; grid-template-columns: 9.5rem minmax(0, 1fr) minmax(9rem, 14rem); gap: var(--ds-space-4); }
  .authoring-nav { display: flex; flex-direction: column; align-items: stretch; gap: var(--ds-space-1); align-self: start; }
  .authoring-nav button { justify-content: flex-start; text-align: start; }
  .authoring-nav [aria-current] { background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); font-weight: 600; }
  .authoring-body, .writing-field { display: grid; align-content: start; gap: var(--ds-space-3); min-width: 0; }
  .authoring-body > h3 { font-size: var(--ds-font-dialog); }
  .authoring-context { border-inline-start: 1px solid var(--ds-color-border-subtle); padding-inline-start: var(--ds-space-3); overflow-wrap: anywhere; }
  .authoring-context dl { display: grid; gap: var(--ds-space-1); margin-block-start: var(--ds-space-3); }
  .authoring-context dd { margin: 0; color: var(--ds-color-muted); display: -webkit-box; line-clamp: 3; -webkit-line-clamp: 3; -webkit-box-orient: vertical; overflow: hidden; }
  .authoring-footer, .field-head, .field-actions { display: flex; gap: var(--ds-space-2); flex-wrap: wrap; align-items: center; }
  .authoring-footer { justify-content: flex-end; padding-block-start: var(--ds-space-3); border-block-start: 1px solid var(--ds-color-border-subtle); }
  .field-head { justify-content: space-between; }
  .wizard-back { margin-inline-end: auto; }
  .ward-context { overflow-wrap: anywhere; }
  .suggested-draft { border: 1px solid var(--ds-color-border-subtle); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); background: var(--ds-color-surface); }
  .suggested-draft pre { white-space: pre-wrap; overflow-wrap: anywhere; }
  .editor-details[open] > :global(:not(summary)) { margin-block-start: var(--ds-space-3); }
  .editor-details { border-block-start: 1px solid var(--ds-color-border-subtle); padding-block-start: var(--ds-space-3); }
  @media (max-width: 62rem) {
    .authoring-layout { grid-template-columns: 8rem minmax(0, 1fr); }
    .authoring-context { grid-column: 2; }
  }
  @media (max-width: 42rem) {
    .authoring-layout { grid-template-columns: minmax(0, 1fr); }
    .authoring-nav { flex-direction: row; overflow: auto; padding: var(--ds-space-1); }
    .authoring-nav button { white-space: nowrap; flex: none; }
    .authoring-context { grid-column: 1; }
  }
  .agent-form { display: grid; gap: var(--ds-space-4); max-width: 48rem; }
  .form-head { display: flex; align-items: flex-start; justify-content: space-between; gap: var(--ds-space-4); padding-bottom: var(--ds-space-3); border-bottom: 1px solid var(--ds-color-border-subtle); }
  .form-head h2 { font-size: var(--ds-font-dialog); font-weight: 600; }
  .caption { font-size: var(--ds-font-caption); margin-top: 2px; }
  .form-err { padding: var(--ds-space-2) var(--ds-space-3); border-radius: var(--ds-radius-control); background: var(--ds-color-danger-soft); color: var(--ds-color-danger-text); font-size: var(--ds-font-nav); }
  .field-label { font-size: var(--ds-font-caption); font-weight: 500; color: var(--ds-color-muted); }
  .grid-two { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: var(--ds-space-3); }
  .grid-three { display: grid; grid-template-columns: repeat(auto-fit, minmax(11rem, 1fr)); gap: var(--ds-space-3); }
  .fieldset { border: 1px solid var(--ds-color-border); border-radius: 8px; padding: var(--ds-space-3); margin: 0; display: grid; gap: var(--ds-space-2); }
  .location-options { display: grid; gap: var(--ds-space-2); padding: 0; margin: 0; border: 0; min-inline-size: 0; }
  .location-options legend { margin-block-end: var(--ds-space-2); }
  .location-option { display: grid; grid-template-columns: auto minmax(0, 1fr); gap: var(--ds-space-1) var(--ds-space-3); align-items: center; padding: var(--ds-space-3); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); cursor: pointer; }
  .location-option:hover { background: var(--ds-color-hover); }
  .location-option:has(input:checked) { border-color: var(--ds-color-border-strong); background: var(--ds-color-accent-soft); font-weight: var(--ds-weight-semibold); }
  .location-option input { inline-size: auto; min-height: auto; padding: 0; margin: 0; }
  .location-option code { grid-column: 2; font-weight: normal; font-size: var(--ds-font-caption); overflow-wrap: anywhere; }
  .destination { display: grid; gap: var(--ds-space-1); border-block-start: 1px solid var(--ds-color-border); padding-block-start: var(--ds-space-2); }
  .destination code { color: var(--ds-color-text); overflow-wrap: anywhere; }
  .radio-row, .checks-row { display: flex; flex-wrap: wrap; gap: var(--ds-space-4); }
  .radio, .check { display: inline-flex; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-nav); cursor: pointer; }
  .radio input, .check input { width: auto; min-height: auto; padding: 0; margin: 0; }
  .prompt-box, .authoring-body textarea { border: 1px solid var(--ds-color-border-strong); border-radius: var(--ds-radius-control); padding: var(--ds-space-2) var(--ds-space-3); background: var(--ds-color-field); font-size: var(--ds-font-nav); line-height: 1.5; resize: vertical; width: 100%; }

  .authoring-body .field-label { font-size: var(--ds-font-nav); font-weight: 600; color: var(--ds-color-text); }
  .authoring-body input:not([type='checkbox'], [type='radio']) { background: var(--ds-color-field); }
  .authoring-body textarea::placeholder { color: var(--ds-color-muted); opacity: 1; }
  .advanced-fields:not([hidden]) { display: grid; gap: var(--ds-space-3); }
  .advanced-fields .grid-two, .advanced-fields .grid-three { grid-template-columns: minmax(0, 1fr); }
  .advanced-toggle { display: list-item; min-height: var(--ds-control-compact); padding-block: var(--ds-space-1); border-block-start: 1px solid var(--ds-color-border); color: var(--ds-color-muted); text-align: start; cursor: pointer; }
  .advanced-toggle { display: flex; align-items: center; gap: var(--ds-space-2); }
  .advanced-toggle :global(.expanded) { transform: rotate(90deg); }
  .file-name summary { color: var(--ds-color-muted); font-size: var(--ds-font-caption); cursor: pointer; }
  .file-name summary span { margin-inline-start: var(--ds-space-2); }
  .file-name label { margin-block: var(--ds-space-2); }
</style>
