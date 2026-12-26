<script lang="ts">
  import { getSharedSkillSource, putSharedSkillSource, type SharedSkillSource } from '../../shared/api/shared-skills';
  let source = $state<SharedSkillSource>();
  let pending = $state(false);
  let error = $state('');
  async function load() {
    error = '';
    try { source = await getSharedSkillSource(); }
    catch (cause) { error = cause instanceof Error ? cause.message : 'Could not load skill settings.'; }
  }
  $effect(() => { void load(); });
  async function setEnabled(target: HTMLInputElement) {
    const enabled = target.checked;
    pending = true; error = '';
    try { source = await putSharedSkillSource(enabled); window.dispatchEvent(new Event('karta:skills-refreshed')); }
    catch (cause) { target.checked = source?.enabled ?? false; error = cause instanceof Error ? cause.message : 'Could not change shared skills.'; }
    finally { pending = false; }
  }
</script>
{#if source}
  <div class="studio-card source-card">
    <label>
      <span><strong>Use shared Agent Skills</strong><small>Discover skills from your existing Agent Skills library. Botworks reads them in place.</small></span>
      <input type="checkbox" checked={source.enabled} disabled={pending || !source.operator} onchange={event=>void setEnabled(event.currentTarget)}/>
    </label>
    <code>{source.directory}</code>
    <p class="muted" role="status">{source.enabled ? source.count+' shared skills available' : 'Shared skill discovery disabled'}</p>
    <p class="muted">Shared skills are read-only in Botworks. Instructions may be included in your selected model’s context when used.</p>
    {#if !source.operator}<p class="muted">Change this setting from the host computer.</p>{/if}
  </div>
{:else if !error}
  <p role="status">Loading shared skill settings…</p>
{/if}
{#if error}<p role="alert">{error}</p>{#if !source}<button class="studio-btn" onclick={()=>void load()}>Retry</button>{/if}{/if}
<style>
  .source-card{display:grid;gap:var(--ds-space-3);padding:var(--ds-space-4);}
  label{display:flex;align-items:center;justify-content:space-between;gap:var(--ds-space-4);}
  label span{display:grid;gap:var(--ds-space-1);}
  label small{color:var(--ds-color-muted);}
  input[type=checkbox]{width:20px;height:20px;min-height:0;padding:0;flex:none;accent-color:var(--ds-color-accent);}
  code{overflow-wrap:anywhere;font-size:var(--ds-font-caption);}
</style>
