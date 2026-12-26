<script lang="ts">
  import { CalendarPlus } from '@lucide/svelte';
  import { createSchedule, deleteSchedule, getModels, listSchedules, previewSchedule, updateSchedule, type Schedule, type ScheduleInput, type SchedulePreview } from '../../shared/api/client';
  import type { AgentRoster } from '../../entities/agent/agents.svelte';
  import Modal from '../../shared/ui/Modal.svelte';
  import { tick } from 'svelte';

  let { roster, onopenSession, initialTask, onreturn }: {
    roster: AgentRoster;
    initialTask?: { goal: string; agent: string; model?: string };
    onreturn?: () => void;
    onopenSession: (id: string) => Promise<'found' | 'missing' | 'unavailable' | 'cancelled'>;
  } = $props();

  const intervals = [['@hourly', 'Every hour'], ['@daily', 'Every day'], ['@weekly', 'Every week'], ['@monthly', 'Every month']] as const;
  const timeFormat = new Intl.DateTimeFormat(undefined, {
    month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit', timeZoneName: 'short',
  });
  const outcomes = {
    fired: 'Ran',
    skipped_overlapping: 'Skipped while a run was active',
    catch_up_fired: 'Ran after wake',
    agent_reassignment_required: 'Reassign agent',
    skipped_missed: 'Missed and skipped',
  };

  let schedules = $state<Schedule[]>([]);
  let listState = $state<'loading' | 'ready' | 'failed'>('loading');
  let openingHistory = $state(false);
  let historyMessage = $state('');
  let dialog = $state<'form' | 'delete'>();
  let editing = $state<Schedule>();
  let busy = $state(false);
  let error = $state('');
  let newSchedule = $state<HTMLButtonElement>();
  let models = $state<string[]>([]);
  let modelsUnavailable = $state(false);
  let modelRequest = 0;

  let name = $state('');
  let interval = $state('@daily');
  let expression = $state('');
  let goal = $state('');
  let agent = $state('');
  let model = $state('');
  let missedPolicy = $state<'skip' | 'catch_up'>('skip');
  let hour = $state('09:00');
  let day = $state('1');
  let preview = $state<SchedulePreview>();
  let previewError = $state('');
  let savedNotice = $state('');
  let initialOpened = false;
  const clock = $derived(hour.split(':'));
  const inlineForm = $derived(!!initialTask && dialog === 'form' && !editing && !savedNotice);
  const scheduleExpression = $derived(interval === 'daily_time' || interval === 'weekly_time' ? (hour ? `${Number(clock[1])} ${Number(clock[0])} * * ${interval === 'weekly_time' ? day : '*'}` : '') : interval === 'custom' ? expression.trim() : interval);
  $effect(() => {
    if (!initialTask) { if (initialOpened) { initialOpened = false; dialog = undefined; editing = undefined; savedNotice = ''; } return; }
    if (initialOpened) return;
    initialOpened = true;
    openForm();
    name = `${initialTask.agent}-repeat`.slice(0, 64).replace(/-$/, '');
    goal = initialTask.goal; agent = initialTask.agent; model = initialTask.model ?? '';
    interval = 'weekly_time';
  });
  $effect(() => {
    const value = scheduleExpression;
    preview = undefined; previewError = '';
    if (dialog !== 'form' || !value) return;
    const controller = new AbortController();
    const timer = setTimeout(() => void previewSchedule(value, controller.signal).then(result => {
      if (controller.signal.aborted) return;
      if (result.ok) preview = result.data;
      else previewError = result.error;
    }), 180);
    return () => { clearTimeout(timer); controller.abort(); };
  });

  async function refresh() {
    listState = 'loading';
    const result = await listSchedules();
    if (result.ok) schedules = result.data;
    listState = result.ok ? 'ready' : 'failed';
  }

  $effect(() => { void refresh(); });

  async function loadModels() {
    const request = ++modelRequest;
    try {
      const available = await getModels();
      if (request !== modelRequest) return;
      models = available.map((item) => `${item.provider}/${item.id}`);
      modelsUnavailable = false;
    } catch {
      if (request === modelRequest) modelsUnavailable = true;
    }
  }

  function openForm(schedule?: Schedule) {
    editing = schedule;
    name = schedule?.name ?? '';
    expression = schedule?.schedule ?? '@daily';
    interval = intervals.some(([value]) => value === expression) ? expression : 'custom';
    hour = '09:00'; day = '1';
    const simple = /^(\d{1,2}) (\d{1,2}) \* \* ([0-6]|\*)$/.exec(expression);
    if (simple && Number(simple[1]) < 60 && Number(simple[2]) < 24) {
      hour = `${simple[2].padStart(2, '0')}:${simple[1].padStart(2, '0')}`;
      interval = simple[3] === '*' ? 'daily_time' : 'weekly_time';
      day = simple[3] === '*' ? '1' : simple[3];
    }
    goal = schedule?.goal ?? '';
    agent = schedule?.agent ?? '';
    model = schedule?.model ?? '';
    missedPolicy = schedule?.missed_policy ?? 'skip';
    error = '';
    dialog = 'form';
    void roster.refresh();
    void loadModels();
  }

  function close() {
    if (busy) return;
    dialog = undefined;
    error = '';
  }

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (busy) return;
    const input: ScheduleInput = {
      name: name.trim(), schedule: scheduleExpression,
      goal: goal.trim(), missed_policy: missedPolicy,
    };
    if (agent) input.agent = agent;
    if (model) input.model = model;
    error = '';
    busy = true;
    const result = editing ? await updateSchedule(editing.name, input) : await createSchedule(input);
    busy = false;
    if (!result.ok) { error = result.error ?? 'Could not save this schedule.'; return; }
    dialog = undefined;
    savedNotice = editing ? 'Schedule updated.' : 'Schedule created.';
    await refresh();
  }

  async function remove() {
    if (!editing || busy) return;
    busy = true;
    error = '';
    const removed = await deleteSchedule(editing.name);
    busy = false;
    if (!removed) { error = 'Could not delete this schedule. Try again.'; return; }
    close();
    await refresh();
    await tick();
    newSchedule?.focus();
  }

  async function history(schedule: Schedule) {
    if (openingHistory) return;
    historyMessage = '';
    openingHistory = true;
    const result = await onopenSession(`sched-${schedule.name}`);
    openingHistory = false;
    if (result === 'missing') historyMessage = `${schedule.name} has no run history yet.`;
    if (result === 'unavailable') historyMessage = 'Could not load schedule history. Try again.';
  }

  function cadence(expr: string) {
    const simple = /^(\d{1,2}) (\d{1,2}) \* \* ([0-6]|\*)$/.exec(expr);
    if (simple) return `${simple[3] === '*' ? 'Every day' : `Every ${['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'][Number(simple[3])]}`} at ${simple[2].padStart(2, '0')}:${simple[1].padStart(2, '0')}`;
    return intervals.find(([value]) => value === expr)?.[1] ?? expr;
  }
</script>

{#if !inlineForm}<section class="workspace-page" aria-label="Schedules">
  <header class="workspace-page-head">
<h1>Schedules</h1>
    <button class="studio-btn primary" bind:this={newSchedule} onclick={() => openForm()}><CalendarPlus size={16} aria-hidden="true" /> New schedule</button>
  </header>
  {#if savedNotice}<p role="status" class="muted">{savedNotice}</p>{/if}
  {#if listState === 'failed'}
    <div class="workspace-inline-status"><p role="alert">Could not load schedules.</p><button class="studio-btn" onclick={() => void refresh()}>Retry</button></div>
  {:else if listState === 'loading'}
    <p class="muted" role="status">Loading schedules…</p>
  {:else if schedules.length === 0}
    <div class="empty">
      <h2>No schedules</h2>
      <p class="muted">Schedule a goal for an agent to run on a recurring basis.</p>
    </div>
  {/if}
  {#if historyMessage}<p role="status">{historyMessage}</p>{/if}
  {#if schedules.length}
    <ul class="schedules" aria-label="Schedules">
      {#each schedules as schedule (schedule.name)}
        <li class="schedule">
          <div class="identity">
            <h2>{schedule.name}</h2>
            <p class="muted">{schedule.goal}</p>
            <p class="muted caption">{cadence(schedule.schedule)}{#if schedule.agent} · {roster.byName(schedule.agent)?.display_name || schedule.agent}{/if}{#if schedule.model} · {schedule.model}{/if}</p>
            {#if schedule.agent && roster.loaded && !roster.wardAgents.some((agent) => agent.name === schedule.agent)}
              <p class="muted caption">This schedule needs a ward agent. Edit it to reassign.</p>
            {/if}
          </div>
          <dl class="timing">
            <div>
              <dt>Next run</dt>
              <dd>{#if schedule.next_fire}<time datetime={schedule.next_fire}>{timeFormat.format(new Date(schedule.next_fire))}</time>{:else}Unavailable{/if}</dd>
            </div>
            <div>
              <dt>Last outcome</dt>
              <dd data-outcome={schedule.last_outcome}>{schedule.last_outcome ? (outcomes[schedule.last_outcome] ?? 'Outcome unavailable') : 'No runs yet'}</dd>
            </div>
          </dl>
          <div class="actions">
            <button class="studio-btn" aria-label={`History for ${schedule.name}`} disabled={openingHistory} onclick={() => void history(schedule)}>History</button>
            <button class="studio-btn" aria-label={`Edit ${schedule.name}`} onclick={() => openForm(schedule)}>Edit</button>
            <button class="studio-btn danger" aria-label={`Delete ${schedule.name}`} onclick={() => { editing = schedule; error = ''; dialog = 'delete'; }}>Delete</button>
          </div>
        </li>
      {/each}
    </ul>
  {/if}
</section>{/if}

{#if dialog === 'form'}
  {#if inlineForm}
    <div class="schedule-task-page">{@render scheduleForm()}</div>
  {:else}<Modal label={editing ? 'Edit schedule' : 'New schedule'} kind="dialog" compact onclose={close}>{@render scheduleForm()}</Modal>{/if}
{:else if dialog === 'delete' && editing}
  <Modal label="Delete schedule" kind="dialog" compact onclose={close}>
    <div class="schedule-form">
      <header><h2>Delete {editing.name}?</h2></header>
      <div class="fields"><p>Future runs of this schedule will stop.</p>
        {#if error}<p role="alert" class="error">{error}</p>{/if}
      </div>
      <footer class="actions">
        <button class="studio-btn" disabled={busy} onclick={close}>Cancel</button>
        <button class="studio-btn danger" disabled={busy} onclick={() => void remove()}>Delete schedule</button>
      </footer>
    </div>
  </Modal>
{/if}

{#snippet scheduleForm()}
    <form class="schedule-form" aria-label={initialTask ? 'Schedule this task' : 'Schedule details'} onsubmit={submit}>
      <header><h2>{editing ? 'Edit schedule' : initialTask && !savedNotice ? 'Schedule this task' : 'New schedule'}</h2></header>
      <div class="fields">
        {#if error}<p role="alert" class="error">{error}</p>{/if}
        <label>Name<input bind:value={name} placeholder="morning-digest" required pattern="[a-z0-9][a-z0-9-]*" /></label>
        <label>Goal<textarea bind:value={goal} rows="3" placeholder="Summarize yesterday’s work and list today’s priorities." required></textarea></label>
        <label>Repeat
          <select bind:value={interval}>
            {#each intervals as [value, label] (value)}<option {value}>{label}</option>{/each}
            <option value="daily_time">Every day at a time</option>
            <option value="weekly_time">Every week at a time</option>
            <option value="custom">Custom cron</option>
          </select>
        </label>
        {#if interval === 'daily_time' || interval === 'weekly_time'}
          <div class="schedule-when">
          {#if interval === 'weekly_time'}<label>Day<select bind:value={day}>{#each ['Sunday', 'Monday', 'Tuesday', 'Wednesday', 'Thursday', 'Friday', 'Saturday'] as weekday, i (weekday)}<option value={String(i)}>{weekday}</option>{/each}</select></label>{/if}
          <label>Time<input type="time" bind:value={hour} required /></label>
          </div>
        {/if}
        {#if interval === 'custom'}
          <label>Schedule (cron)<input bind:value={expression} required aria-describedby="expr-help" /></label>
          <p id="expr-help" class="muted caption">Enter a five-field cron expression or a supported descriptor.</p>
        {/if}
        <label>Agent (optional)
          <select bind:value={agent}>
            <option value="">Default agent</option>
            {#if agent && !roster.wardAgents.some((item) => item.name === agent)}<option value={agent}>{agent} (choose a ward agent)</option>{/if}
            {#each roster.wardAgents as item (item.name)}<option value={item.name}>{item.display_name || item.name}</option>{/each}
          </select>
        </label>
        {#if roster.unavailable}<p class="muted caption">Could not load agents. <button class="retry-link" type="button" onclick={() => void roster.refresh()}>Retry</button></p>{/if}
        <label>Model (optional)
          <select bind:value={model}>
            <option value="">Default model</option>
            {#if model && !models.includes(model)}<option value={model}>{model} (saved)</option>{/if}
            {#each models as item (item)}<option value={item}>{item}</option>{/each}
          </select>
        </label>
        {#if modelsUnavailable}<p class="muted caption">Could not load models. <button class="retry-link" type="button" onclick={() => void loadModels()}>Retry</button></p>{/if}
        <div class="next-preview" aria-live="polite"><strong>Next run</strong>{#if preview}<p><time datetime={preview.next_fire}>{preview.local_time}</time> · {preview.timezone}</p>{:else if previewError}<p class="muted caption">{previewError}</p>{:else}<p class="muted caption">Calculating next run…</p>{/if}</div>
        <details>
          <summary>Advanced</summary>
          <label>Missed runs
            <select bind:value={missedPolicy}><option value="skip">Skip missed runs</option><option value="catch_up">Run once on wake</option></select>
          </label>
        </details>
      </div>
      <footer class="actions">
        <button type="button" class="studio-btn" disabled={busy} onclick={() => { close(); if (initialTask && !editing && !savedNotice) onreturn?.(); }}>Cancel</button>
        <button type="submit" class="studio-btn primary" disabled={busy || (inlineForm && !preview)}>{busy ? 'Saving…' : editing ? 'Save changes' : inlineForm ? 'Create schedule' : 'Create'}</button>
      </footer>
    </form>
{/snippet}

<style>
  .schedule-task-page { height: 100%; background: var(--ds-color-background); overflow: auto; padding: var(--ds-space-6); }
  .schedule-task-page .schedule-form { width: min(100%, 700px); margin-inline: auto; max-height: none; }
  .schedule-task-page .fields { background: var(--ds-color-surface); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); overflow: visible; }
  .schedule-when { display: grid; grid-template-columns: repeat(auto-fit, minmax(8rem, 1fr)); gap: var(--ds-space-3); }
  .next-preview { border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); padding: var(--ds-space-3); font-size: var(--ds-font-nav); }
  .schedules { list-style: none; padding: 0; margin: 0; border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); container-type: inline-size; }
  .schedule { display: grid; grid-template-columns: minmax(0, 1fr) minmax(15rem, 38%) auto; align-items: center; gap: var(--ds-space-4); padding: var(--ds-space-3) var(--ds-space-4); }
  .schedule + .schedule { border-block-start: 1px solid var(--ds-color-border); }
  .identity { min-width: 0; overflow-wrap: anywhere; display: grid; gap: var(--ds-space-1); }
  .identity h2, .empty h2 { font-size: var(--ds-font-control); }
  .caption, .timing { font-size: var(--ds-font-caption); }
  .timing { display: grid; grid-template-columns: minmax(0, 1.25fr) minmax(0, 1fr); gap: var(--ds-space-3); margin: 0; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
  .timing dt { color: var(--ds-color-muted); margin-block-end: var(--ds-space-1); }
  .timing dd { margin: 0; font-size: var(--ds-font-nav); }
  .timing dd[data-outcome='agent_reassignment_required'], .timing dd[data-outcome='skipped_missed'] { color: var(--ds-color-warning-text); }
  .actions { display: flex; gap: var(--ds-space-2); flex-wrap: wrap; }
  .schedule-form { display: flex; flex-direction: column; max-height: calc(100dvh - var(--ds-space-6)); }
  .schedule-form header, .schedule-form footer { padding: var(--ds-space-3) var(--ds-space-6); flex: none; }
  .schedule-form h2 { font-size: var(--ds-font-dialog); overflow-wrap: anywhere; }
  .fields { display: grid; gap: var(--ds-space-3); padding: var(--ds-space-3) var(--ds-space-6); overflow: auto; min-height: 0; }
  .fields input, .fields textarea, .fields select { background: var(--ds-color-field); }
  .fields textarea { padding: var(--ds-space-2) var(--ds-space-3); border: 1px solid var(--ds-color-border-strong); border-radius: var(--ds-radius-control); }
  .fields summary, .retry-link { cursor: pointer; }
  .retry-link { text-decoration: underline; }
  .schedule-form footer { justify-content: flex-end; border-block-start: 1px solid var(--ds-color-border); }
  .error { color: var(--ds-color-danger-text); overflow-wrap: anywhere; }
  @container (max-width: 53rem) {
    .schedule { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
    .actions { grid-column: 1 / -1; }
  }
  @container (max-width: 36rem) {
    .schedule { grid-template-columns: minmax(0, 1fr); }
  }
</style>
