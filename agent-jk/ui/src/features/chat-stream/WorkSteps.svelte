<script lang="ts">
  // The step tree view: friendly verb + object + outcome per step,
  // collapsed by default; a LIVE step opens while its turn runs and
  // tidies itself when the next step begins. Expansion shows the
  // individual calls (args), result excerpts, the plan narration and
  // the thinking (the brain) — never at the top level.
  import { BookOpen, Brain, ChevronDown, Wrench, Users } from '@lucide/svelte';
  import { buildSteps, describeCall, outcomeHint, parseRecallOutcome, skillCall, stepHint, isSkillStep, taskGist, type Step } from './steps';
  import RecallOutcome from './RecallOutcome.svelte';
  import { renderMarkdown } from '../../shared/markdown/render';
  import type { ChatMessage } from '../../shared/api/client';
  import { isDelegationLaunch, isDelegationTool, delegationTarget, RUN_DELEGATE_TOOL } from './delegation';
  import ContextMeter from './ContextMeter.svelte';
  import type { ContextUsage } from './context-meter';

  // `open` is the set of expanded step keys and `autoOpened` the live
  // steps already auto-opened once. Both bindable: the layout store owns
  // them when the Work tab is hosted by the right panel, so they survive
  // the panel's unmount (workspace-panels G1 F3) — a live step the user
  // collapsed stays collapsed after a remount.
  let {
    messages, liveTurnId = undefined,
    open = $bindable(new Set<string>()), autoOpened = $bindable(new Set<string>()),
    usage,
  }: { messages: ChatMessage[]; liveTurnId?: string; open?: Set<string>; autoOpened?: Set<string>; usage?: ReadonlyMap<string, ContextUsage> } = $props();

  const steps = $derived.by<Step[]>(() => buildSteps(messages, liveTurnId));

  // Auto-open the live step (first time it appears); never auto-close a
  // step the user opened themselves.
  $effect(() => {
    for (const s of steps) {
      if (s.live && !autoOpened.has(s.key)) {
        autoOpened = new Set([...autoOpened, s.key]);
        open = new Set([...open, s.key]);
      }
      // A live step that ENDED and was auto-opened: tidy it.
      if (!s.live && autoOpened.has(s.key) && open.has(s.key) && s.key === lastLiveKey) {
        const next = new Set(open);
        next.delete(s.key);
        open = next;
      }
    }
  });
  let lastLiveKey = '';

  function toggle(key: string) {
    const next = new Set(open);
    if (next.has(key)) next.delete(key);
    else next.add(key);
    open = next;
  }

  const OUT_CAP = 600;

  function clampOut(s: string): string {
    return s.length > OUT_CAP ? s.slice(0, OUT_CAP) + '\n…' : s;
  }

  /** A read of a markdown file (ward docs, wiki entries, reports)
   * renders as prose; tool output of any other kind — and every
   * error — stays raw evidence in a <pre>. */
  function isMarkdownRead(call: { name: string; args: Record<string, unknown> }, outcome: { isError: boolean }): boolean {
    if (outcome.isError) return false;
    if (call.name !== 'read' && call.name !== 'ward_read') return false;
    const path = String(call.args.path ?? call.args.file ?? '');
    return /\.md$/i.test(path);
  }

  /** Top-level label: verb + object, deduped across merged calls. */
  function label(s: Step): { verb: string; object: string } {
    // each call described WITH its own outcome — a connect's created endpoints (distill-relations P2-8)
    const described = s.calls.map((c) => describeCall(c, s.outcomes.find((o) => o.callId === c.id)));
    const objects = [...new Set(described.map((d) => d.object).filter(Boolean))];
    // The person's rows (U1) are named by what the row remembers.
    if (s.skill?.kind === 'pick') return { verb: 'Picked skill', object: s.skill.name ?? '' };
    if (s.skill?.kind === 'offer') return { verb: 'Suggested skills', object: (s.skill.names ?? []).join(', ') };
    // A skill command is named by its own command, never by the shell tool
    // that carried it; otherwise the verb comes from the STEP's own tool (the
    // first call's) — a merged group is one kind of action even if a stray
    // call differs.
    const verb = skillCall(s.calls[0]) ? described[0]?.verb ?? '' : describeCall({ id: '', name: s.tool, args: {} }).verb;
    if (isDelegationTool(s.tool)) {
      return { verb, object: described.map((d) => d.object).filter(Boolean).join('; ') };
    }
    if (objects.length === 0) return { verb, object: s.tool };
    if (objects.length === 1) return { verb, object: objects[0] };
    // Several distinct objects: list up to 3, then +N.
    const shown = objects.slice(0, 3).join(', ');
    return { verb, object: `${shown}${objects.length > 3 ? ` +${objects.length - 3}` : ''}` };
  }

  /** Calls per step for the count suffix ("2 calls"). */
  function count(s: Step): number {
    return s.calls.length;
  }
</script>

<section class="steps" aria-label="Work steps">
  {#each steps as s (s.key)}
    {@const l = label(s)}
    {@const hint = stepHint(s)}
    {@const isMerge = count(s) > 1}
    {@const hasDetail = s.narration || s.reasoning || s.outcomes.length || s.calls.length > 1}
    <div class="step" class:live={s.live} class:delegation={isDelegationTool(s.tool)} class:nested={false}>
      <button
        type="button"
        class="step-row"
        class:expandable={hasDetail || s.children.length > 0}
        aria-expanded={open.has(s.key)}
        onclick={() => hasDetail || s.children.length > 0 ? toggle(s.key) : undefined}
        disabled={!hasDetail && s.children.length === 0}
      >
        <span class="step-icon" aria-hidden="true">
          {#if isDelegationTool(s.tool)}<Users size={13} />{:else if isSkillStep(s)}<BookOpen size={13} />{:else}<Wrench size={13} />{/if}
        </span>
        <span class="step-text">
          <span class="verb">{l.verb}</span>
          {#if l.object}<span class="object">{l.object}</span>{/if}
          {#if s.agent && s.agent !== 'root'}<span class="agent" title="The agent that took this step">· {s.agent}</span>{/if}
        </span>
        <span class="step-meta">
          {#if s.live}<span class="pulse" role="img" aria-label="working"></span>{:else if isMerge}<span class="count">{count(s)} calls</span>{/if}
          {#if hint && !s.live}<span class="hint" class:err={hint.includes('error')}>{hint}</span>{/if}
          {#if hasDetail || s.children.length > 0}<ChevronDown size={12} class={open.has(s.key) ? 'chev-open' : 'chev'} aria-hidden="true" />{/if}
        </span>
      </button>
      {#if usage && s.live && usage.get(s.executionId)}
        <div class="step-meter"><ContextMeter usage={usage.get(s.executionId)} label={s.agent && s.agent !== 'root' ? s.agent : 'orchestrator'} live={s.live} /></div>
      {/if}
      {#if open.has(s.key)}
        <div class="step-detail">
          {#if s.narration}
            <p class="narration"><span class="narration-label">Plan</span> {s.narration}</p>
          {/if}
          {#if s.reasoning}
            <details class="thinking">
              <summary><Brain size={12} aria-hidden="true" /> Thinking</summary>
              <p class="muted">{s.reasoning}</p>
            </details>
          {/if}
          {#each s.calls as c, i (c.id)}
            {@const d = describeCall(c, s.outcomes.find((o) => o.callId === c.id))}
            {@const outs = s.outcomes.filter((o) => o.callId === c.id)}
            <div class="call">
              <div class="call-head">
                <code class="raw">{c.name}</code>
                <span class="call-args">
                  {#if isDelegationLaunch(c.name) && delegationTarget(c.name, c.args)}{delegationTarget(c.name, c.args)}{#if c.args.task} — {taskGist(String(c.args.task), 80)}{/if}{:else}{JSON.stringify(c.args).slice(0, 160)}{JSON.stringify(c.args).length > 160 ? '…' : ''}{/if}
                </span>
              </div>
              {#each outs as o (o.callId + i)}
                {#if isDelegationLaunch(c.name) && c.name !== RUN_DELEGATE_TOOL && !o.isError}
                  <!-- The child's report is already the thread's report card;
                       the tool result is the same text (stored twice by
                       design) — a reference, not a second copy. The seam's
                       `delegate_run` result is only the launch's
                       acknowledgement (40) — shown as it is. -->
                  <p class="result ref">Report returned — open the agent's delegation pill in the thread to read it.</p>
                {:else if c.name === 'memory_recall' && !o.isError && parseRecallOutcome(o.output)}
                  <!-- Memories returned by recall (memory-browse): what the call returned — never "used". -->
                  <RecallOutcome hits={parseRecallOutcome(o.output)!.hits} />
                {:else if isMarkdownRead(c, o)}
                  <!-- A ward doc / wiki entry / report read back: prose,
                       rendered; still the sanitizer's output. -->
                  <div class="result md">{@html renderMarkdown(clampOut(o.output))}</div>
                {:else}
                  <pre class="result" class:err={o.isError}>{clampOut(o.output)}</pre>
                {/if}
              {/each}
            </div>
          {/each}
          {#if s.children.length}
            <div class="children">
              {#each s.children as child (child.key)}
                {@const cl = label(child)}
                {@const ch = outcomeHint(child.tool, child.outcomes)}
                <div class="step child">
                  <span class="step-icon" aria-hidden="true"><Wrench size={12} /></span>
                  <span class="step-text"><span class="verb">{cl.verb}</span> {#if cl.object}<span class="object">{cl.object}</span>{/if}{#if child.agent && child.agent !== 'root'}<span class="agent">· {child.agent}</span>{/if}</span>
                  {#if count(child) > 1}<span class="count">{count(child)} calls</span>{/if}
                  {#if ch}<span class="hint" class:err={ch.includes('error')}>{ch}</span>{/if}
                </div>
                {#if usage && child.live && usage.get(child.executionId)}
                  <div class="step-meter"><ContextMeter usage={usage.get(child.executionId)} label={child.agent || 'subagent'} live={child.live} /></div>
                {/if}
                {#each child.calls as cc (cc.id)}
                  <!-- A delegated recall renders per ACTUAL call (a mixed child is named by its
                       majority tool), like a root one's (memory-browse G2 P1-8, G2b P1-5). -->
                  {#if cc.name === 'memory_recall'}
                    {#each child.outcomes.filter((o) => o.callId === cc.id) as o, oi (o.callId + ':' + oi)}
                      {#if !o.isError && parseRecallOutcome(o.output)}<RecallOutcome hits={parseRecallOutcome(o.output)!.hits} />{/if}
                    {/each}
                  {/if}
                {/each}
              {/each}
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/each}
</section>

<style>
  /* The context meter gets its own line under a step row — root and child
     alike — aligned to the row's text column so the eye reads down one
     axis. Full width: the bar's PROPORTION is the information. */
  .step-meter {
    margin: 0.1rem 0.2rem 0.3rem 1.4rem; /* the row's text column (as .step-detail) */
  }

  /* Fit the panel: cap at the panel's own width (a 90% floor of 48rem
     could never fit a narrow docked panel), and let long rows shrink. */
  .steps { display: grid; gap: 2px; max-width: min(48rem, 100%); min-width: 0; }
  .step { border-radius: 8px; min-width: 0; } /* a grid item defaults to min-width:auto, so its content widened the implicit column past the panel */
  .step.live .step-row { border-color: color-mix(in oklch, var(--accent, var(--ds-color-accent)) 45%, transparent); }
  .step-row { display: flex; align-items: center; gap: .5rem; width: 100%; min-width: 0; text-align: left; padding: .3rem .5rem; border: 1px solid transparent; border-radius: 8px; background: transparent; color: var(--ds-color-text); font-size: .78rem; cursor: default; }
  .step-row.expandable { cursor: pointer; }
  .step-row.expandable:hover { background: var(--ds-color-hover); }
  .step-row:disabled { cursor: default; }
  .step-icon { display: grid; place-items: center; width: 1.3rem; color: var(--ds-color-muted); flex-shrink: 0; }
  .step.delegation .step-icon { color: var(--ds-color-success); }
  .step-text { flex: 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .verb { font-weight: 500; }
  .object { color: var(--ds-color-muted); }
  .object::before { content: ' '; }
  :global(.chev) { transition: transform .15s; }
  :global(.chev-open) { transform: rotate(180deg); }
  .step-meta { display: inline-flex; align-items: center; gap: .45rem; flex-shrink: 0; color: var(--ds-color-muted); font-size: .68rem; }
  .hint { padding: .05rem .4rem; border-radius: 999px; background: var(--ds-color-hover); }
  /* Error hint: the danger color as a BORDER on a neutral pill — red text
     on a red tint failed AA in the light theme. */
  .hint.err { color: var(--ds-color-text); border: 1px solid var(--ds-color-danger); background: var(--ds-color-hover); }
  /* A live step's marker is STATIC (WCAG 2.2.2): the step row's "working" label carries the status. */
  .pulse { width: 7px; height: 7px; border-radius: 50%; background: var(--accent, var(--ds-color-accent)); flex-shrink: 0; }
  /* min-width: 0 lets a wide <pre> scroll INSIDE the detail instead of
     widening the grid track past the panel (a grid child defaults to
     min-width: auto, i.e. its content's width). */
  .step-detail { margin: .1rem 0 .35rem 1.4rem; padding: .35rem .6rem; border-left: 1px solid var(--ds-color-border); display: grid; gap: .35rem; min-width: 0; }
  .narration { margin: 0; font-size: .74rem; color: var(--ds-color-muted); }
  .step-text .agent { font-size: .68rem; color: var(--ds-color-accent-text); margin-left: .3rem; white-space: nowrap; }
  .result.ref { color: var(--ds-color-muted); font-size: .74rem; }
  .narration-label { font-size: .62rem; text-transform: uppercase; letter-spacing: .05em; color: var(--ds-color-muted); border: 1px solid var(--ds-color-border); border-radius: 999px; padding: 0 .4rem; margin-right: .2rem; }
  .thinking summary { cursor: pointer; display: inline-flex; gap: .3rem; align-items: center; list-style: none; font-size: .74rem; color: var(--ds-color-muted); }
  .thinking p { margin: .2rem 0 0; padding: .3rem .5rem; border-left: 2px solid var(--ds-color-border); border-radius: 4px; background: var(--ds-color-field); font-size: .72rem; max-height: 10rem; overflow: auto; }
  .call { display: grid; gap: .2rem; min-width: 0; }
  .call-head { display: flex; gap: .5rem; align-items: baseline; min-width: 0; }
  .raw { font-family: ui-monospace, monospace; font-size: .68rem; color: var(--ds-color-text); }
  .call-args { font-family: ui-monospace, monospace; font-size: .66rem; color: var(--ds-color-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .result { margin: 0; max-height: 8rem; overflow: auto; padding: .3rem .5rem; border-radius: 4px; background: var(--ds-color-field); font-size: .68rem; white-space: pre-wrap; color: var(--ds-color-muted); }
  /* A rendered markdown read: prose typography, compact */
  .result.md { white-space: normal; line-height: 1.5; font-size: .72rem; color: var(--ds-color-text); }
  .result.md :global(> :first-child) { margin-top: 0; }
  .result.md :global(> :last-child) { margin-bottom: 0; }
  .result.md :global(p) { margin: .3rem 0; }
  .result.md :global(h1), .result.md :global(h2), .result.md :global(h3) { margin: .5rem 0 .2rem; font-size: .8rem; font-weight: 600; }
  .result.md :global(ul), .result.md :global(ol) { margin: .3rem 0; padding-left: 1.1rem; }
  .result.md :global(code) { font-family: ui-monospace, monospace; font-size: .9em; padding: 0 .2rem; border-radius: 3px; background: var(--ds-color-hover); }
  .result.md :global(pre) { padding: .3rem .5rem; border-radius: 4px; }
  .result.md :global(a) { color: var(--ds-color-accent-text); }
  .result.err { color: var(--ds-color-text); border-left: 2px solid var(--ds-color-danger); }
  .children { display: grid; gap: 2px; margin-top: .2rem; padding-left: .6rem; border-left: 1px solid var(--ds-color-border); }
  .step.child { display: flex; align-items: center; gap: .4rem; padding: .15rem .2rem; font-size: .74rem; }
  .step.child .step-text { flex: 1; min-width: 0; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; }
  .muted { color: var(--ds-color-muted); }
</style>
