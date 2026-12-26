<script lang="ts">
  import { MoonStar } from '@lucide/svelte';
  import CapabilityCard from './CapabilityCard.svelte';
  import { getDreamSettings, putDreamSettings, type DreamSettings } from '../../../shared/api/client';

  // WHEN the dream worker may start a dream: off, a quiet-time wait, a time
  // window. "Dream now" is elsewhere and ignores all of it — an explicit
  // request is the operator's. The worker reads the saved schedule on its
  // next pass, within five minutes.
  let open = $state(false);
  let connected = $state<boolean | null>(null);
  let loading = $state(false);
  let saving = $state(false);
  let error = $state('');
  let saved = $state(false);
  let dirty = $state(false);
  let enabled = $state(true);
  let idleMinutes = $state(15);
  let windowed = $state(false);
  let windowStart = $state('22:00');
  let windowEnd = $state('06:00');

  const scheduleLine = $derived(
    !enabled
      ? 'Off'
      : `On · after ${idleMinutes} quiet minute${idleMinutes === 1 ? '' : 's'} · ${windowed ? `${windowStart}–${windowEnd}` : 'any time'}`,
  );

  function apply(settings: DreamSettings) {
    enabled = settings.enabled;
    idleMinutes = settings.idle_minutes;
    windowed = settings.window != null;
    if (settings.window) {
      windowStart = settings.window.start;
      windowEnd = settings.window.end;
    }
    dirty = false;
  }

  async function load() {
    loading = true;
    connected = null;
    try {
      apply(await getDreamSettings());
      connected = true;
    } catch {
      connected = false;
    } finally {
      loading = false;
    }
  }

  async function save() {
    saving = true;
    error = '';
    saved = false;
    try {
      const window: DreamSettings['window'] = windowed ? { start: windowStart, end: windowEnd } : null;
      apply(await putDreamSettings({ enabled, idle_minutes: idleMinutes, window }));
      saved = true;
    } catch (e) {
      error = e instanceof Error ? e.message : 'Save failed';
    } finally {
      saving = false;
    }
  }

  const minutesValid = $derived(Number.isInteger(idleMinutes) && idleMinutes >= 0 && idleMinutes <= 1440);
  const timeValid = $derived((t: string) => /^([01]\d|2[0-3]):[0-5]\d$/.test(t));
  const windowValid = $derived(!windowed || (timeValid(windowStart) && timeValid(windowEnd) && windowStart !== windowEnd));

  $effect(() => { load(); });
</script>

<CapabilityCard
  icon={MoonStar}
  title="Dreams"
  description="When the memory system reflects on what it knows"
  badge={connected === false ? 'Daemon unreachable' : loading ? 'Loading…' : enabled ? 'Scheduled' : 'Off'}
  badgeTone={connected === false ? 'warn' : enabled ? 'ok' : ''}
  summary={connected === true ? scheduleLine : ''}
  bind:open
>
  {#if connected === false}
    <p class="muted" role="status">Daemon unreachable — start the daemon and reopen Settings.</p>
    <div class="actions"><button class="secondary" onclick={() => void load()}>Retry</button></div>
  {:else if loading}
    <p class="muted" role="status">Loading…</p>
  {:else}
    <div class="fields">
      <label class="check">
        <input type="checkbox" bind:checked={enabled} onchange={() => (dirty = true)} />
        Dream automatically
      </label>
      <label>Quiet time before a dream (minutes)
        <input type="number" min="0" max="1440" bind:value={idleMinutes} onchange={() => (dirty = true)} disabled={!enabled} />
      </label>
      <label class="check">
        <input type="checkbox" bind:checked={windowed} onchange={() => (dirty = true)} disabled={!enabled} />
        Only in a time window
      </label>
      {#if windowed}
        <div class="fields window">
          <label>From
            <input type="time" bind:value={windowStart} onchange={() => (dirty = true)} disabled={!enabled} />
          </label>
          <label>Until
            <input type="time" bind:value={windowEnd} onchange={() => (dirty = true)} disabled={!enabled} />
          </label>
        </div>
        <p class="muted">Local time. An end earlier than the start is an overnight window.</p>
      {/if}
    </div>
    <p class="muted" style="font-size:var(--ds-font-nav)">A dream waits while a run is in progress or a message was just written. “Dream now” (the API) ignores this schedule.</p>
    {#if !minutesValid}<p class="muted" role="alert" style="color:var(--ds-color-danger-text)">Quiet time is 0 to 1440 minutes.</p>{/if}
    {#if !windowValid}<p class="muted" role="alert" style="color:var(--ds-color-danger-text)">The window needs two times, HH:MM, and they must differ.</p>{/if}
    {#if error}<p class="muted" role="alert" style="color:var(--ds-color-danger-text)">{error}</p>{/if}
    {#if saved}<p class="muted" role="status" style="color:var(--ds-color-success-text)">Saved — the worker picks it up on its next pass, within five minutes. “Dream now” is unaffected.</p>{/if}
    <div class="actions">
      <button class="primary" onclick={() => void save()} disabled={saving || !minutesValid || !windowValid || (!dirty && !saved)}>Save changes</button>
      {#if dirty}<button class="secondary" onclick={() => void load()}>Discard</button>{/if}
    </div>
  {/if}
</CapabilityCard>

<style>
  .check { display: flex; align-items: center; gap: var(--ds-space-2); }
  .check input { width: auto; }
  .window { grid-template-columns: repeat(2, minmax(0, 1fr)); }
</style>
