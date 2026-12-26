<script module lang="ts">
  import { brand } from '../../shared/brand.generated';
  import { draftText, restoreTextDraft, rememberTextDraft, flushTextDraft, onDraftStatus, resolveDraft } from './text-drafts';
  const draftListeners = new Set<(session: string, text: string) => void>();
</script>

<script lang="ts">
 import {artifactCatalog} from '../../entities/artifact/catalog.svelte';
 import ArtifactCard from '../../entities/artifact/ArtifactCard.svelte';
  import { onDestroy, tick, untrack, type Snippet } from 'svelte';
  import type { WorkspaceMode } from '../../shared/platform/desktop';
  import { SendHorizontal, Brain, Microscope, RefreshCw, Info, X, Users, ChevronRight, Paperclip, CheckCircle2, Bot, BookOpen, MessageSquare } from '@lucide/svelte';
  import { sendChatMessage, streamChatMessage, continueSession, steerSession, chatAttachmentDownload, getAttachmentSubmission, type AgentEntry } from '../../shared/api/client';
  import type { AgentRoster } from '../../entities/agent/agents.svelte';
  import { matchDollarPrefix, applyDollarChoice, parseLeadingDollarAgent } from './dollar-autocomplete';
  import { skillRowCount } from './steps';
  import { companionAgents, allowsCompanions, delegationPrompt, skillCommandQuery, matchingSkills, type Suggestion } from './composer-commands';
  import { applySkillPick, pickedSendBlock, pickRequest, type PickedSkill } from './composer-pick';
  import PickedSkillChip from './PickedSkillChip.svelte';
  import ComposerSuggestions from './ComposerSuggestions.svelte';
  import { codeCopy } from '../../shared/markdown/code-copy';
  import { fmtTokens } from '../../shared/ui/format';
  import DelegationSlideout from './DelegationSlideout.svelte';
  import { conversationTurns, type ConversationTurn } from './conversation-turns';
  import { delegationGroups, type DelegationGroup } from './delegation-groups';
  import { renderMarkdown } from '../../shared/markdown/render';
  import type { Sessions } from '../../entities/session/session.svelte';
  import type { ChatMessage } from '../../shared/api/client';
  import { withPendingTurn, awaitingRow, PENDING_TURN_KEY } from './pending-turn';
  import { listSkills, getAgent, withdrawSteering, lookupSessionState, cancelSession, type Skill } from '../../shared/api/client';
  import { steeringDelivered } from '../../shared/sse/steering-status';
  import StopRun from './StopRun.svelte';
  import ContextWindow from './ContextWindow.svelte';
  import ComposerRunBorder from './ComposerRunBorder.svelte';
  import ComposerRunStatus from './ComposerRunStatus.svelte';
  import { createComposerActivity } from './composer-activity.svelte';
  import CopyMessage from './CopyMessage.svelte';
  import ReadAloud from './ReadAloud.svelte';
  import GoalChecklist from './GoalChecklist.svelte';
  import ResultActions from '../../shared/ui/surface/ResultActions.svelte';
  import AttachmentPills from './AttachmentPills.svelte';
  import { addDraftFiles, attachmentDraft, clearAttachmentDraft, currentAttachmentLimits, reconcileAttachmentDraft,
    refreshAttachmentLimits, rememberAttachmentDraft, removeDraftFile, restoreAttachmentDraft, restoreSteeredFiles,
    sizeLabel, stageAttachmentDraft, stopAttachmentUpload } from './attachment-drafts.svelte';
  import LiveNarration from './LiveNarration.svelte';
  import AgentMark from '../../shared/ui/AgentMark.svelte';
  import { deriveLive } from './live-activity';
  let { sessions, mode = 'workbench', onmode, roster, onstartCommandAgent, activeAgent = null, modelOverride, fallbackModel, effortFor, modelPreferenceStatus = 'ready', composerAnimation = true, onconfigureAgent, oncreateAgent, onscheduleTask, onmanageAgents, onretrychat, onopenQuickChat, onresearch, onviewwork, modelStatus = 'loading', onmodelsetup, onspeechsettings, composerModel, starterWelcome=false, composerVisible = true }: {
    sessions: Sessions;
    mode?: WorkspaceMode;
    onmode?: (mode: WorkspaceMode) => void;
    roster?: AgentRoster;
    onstartCommandAgent?: (agent:AgentEntry,prompt:string)=>Promise<string|undefined>;
    activeAgent?: AgentEntry | null;
    /** The agent whose pin the person overrode by choosing a chat model. */
    modelOverride?: string;
    fallbackModel?: string;
    effortFor?: (model: string) => string | undefined;
    modelPreferenceStatus?: "loading" | "ready" | "unavailable";
    composerAnimation?: boolean;
    onopenQuickChat?: () => void;
    onconfigureAgent?: (name: string) => void;
    oncreateAgent?: (purpose: string) => void;
    onmanageAgents?: () => void;
    onscheduleTask?: (goal: string, agent: string, model?: string) => void;
    onretrychat?: () => Promise<void>;
    onresearch?: () => void;
    onviewwork?: (key: string, trigger: HTMLButtonElement) => void;
    modelStatus?: 'loading' | 'failed' | 'empty' | 'ready';
    onmodelsetup?: () => void;
    onspeechsettings?: () => void;
    composerModel?: Snippet;
    composerVisible?: boolean;
    starterWelcome?: boolean;
  } = $props();
  let draft = $state('');
  let skillMenu = $state(false);
  let skillOptions = $state<Skill[]>([]);
  let skillError = $state('');
  let skillLoading = $state(false);
  let skillGeneration = 0;
  async function loadCommandSkills() {
    const generation = ++skillGeneration;
    skillLoading = true;
    skillError = '';
    skillOptions = [];
    try {
      const result = await listSkills();
      if(generation===skillGeneration)skillOptions=result.skills;
    } catch {
      if(generation===skillGeneration)skillError='Could not load skills.';
    } finally {
      if(generation===skillGeneration)skillLoading=false;
    }
  }
  function openSkills() {
    if(queueAction || recoveringSend)return;
    skillMenu=!skillMenu;
    pendingCompanion=undefined;
    commandDismissed=false;
    commandIndex=0;
    composerEl?.focus();
  }
  function chooseAgent() {
    if(queueAction || recoveringSend)return;
    if(!draft.trim()) {draft='$';skillMenu=false;commandDismissed=false;composerEl?.focus();}
    else composerEl?.focus();
  }
  let attachmentPicker: HTMLInputElement;
  let fileDragDepth = $state(0);
  const recovering = new Set<string>();
  const uploads = $derived(attachmentDraft(sessions.activeId));
  const fileLimits = $derived(currentAttachmentLimits());
  const attachmentBusy = $derived(!!uploads && uploads.phase !== 'idle');
  let draftSession = '';
  let alive = true;
  let draftWarning = $state('');
  // A skill the person picked for the next message (S2b) — Quick Chat only:
  // the send carries it with the hash the menu showed; the daemon loads it
  // or refuses the send before anything is stored.
  let pickedSkill = $state<PickedSkill | null>(null);
  let pickBlock = $state('');
  let editRevision = 0; // every keystroke in the composer, back to empty included
  let activation = 0; // advances on every session change: a late result of a previous stay is not this one's
  let provisionalClear = false; // the draft cleared for a send not yet disposed of: never autosaved as empty
  const offDraftStatus = onDraftStatus((session, warning) => {
    if (sessions.activeId === session) draftWarning = warning;
  });
  async function settleDraft(keepLocal: boolean) {
    if (queueAction || recoveringSend) return;
    const session = sessions.activeId;
    const text = await resolveDraft(session, keepLocal);
    if (text !== undefined && alive && session === sessions.activeId) draft = text;
  }
  const acknowledgeDraft = (session: string, text: string) => {
    if (sessions.activeId === session && draft.trim() === text) draft = '';
  };
  draftListeners.add(acknowledgeDraft);
  onDestroy(() => {
    alive = false;
    draftListeners.delete(acknowledgeDraft);
    offDraftStatus();
    if (draftSession && !recoveringSend && queueRecoverySession !== draftSession) { rememberTextDraft(draftSession, draft); void flushTextDraft(draftSession); }
  });
  $effect(() => {
    const next = sessions.activeId ?? '';
    untrack(() => {
      if (next === draftSession) return;
      activation++;
      pickedSkill = null; // a pick belongs to the chat it was made in
      pickBlock = '';
      if (draftSession && !recoveringSend && queueRecoverySession !== draftSession) { rememberTextDraft(draftSession, draft); void flushTextDraft(draftSession); }
      const attachmentEntry = restoreAttachmentDraft(next);
      draft = draftText(next) ?? attachmentEntry.text;
      fileDragDepth = 0;
      draftSession = next;
      draftWarning = '';
      const initial = draft;
      void restoreTextDraft(next).then(text => {
        if (alive && sessions.activeId === next && draft === initial && !attachmentEntry.files.length) draft = text;
      });
    });
  });
  $effect(() => {
    const session = sessions.activeId;
    const text = draft;
    if (draftSession !== session || !uploads?.files.length || uploads.text === text || uploads.attempted) return;
    untrack(() => {
      const current = restoreAttachmentDraft(session);
      if (current.admittedRecovery) {
        current.submission = undefined;
        current.admittedRecovery = false;
      }
      current.text = text;
      rememberAttachmentDraft(session);
    });
  });
  $effect(() => {
    const session = sessions.activeId;
    const text = draft;
    if (draftSession === session && !(recoveringSend && !text) && !provisionalClear) untrack(() => rememberTextDraft(session, text));
  });
  let recoveringSend = $state(false);
  let sending = $state(false);
  let queueAction = $state('');
  let queueRecoverySession = '';
  let queueNotice = $state('');
  const withdrawnLocally = $state<string[]>([]);
  async function removeQueued(instruction: { id: string; text: string }, immediate = false) {
    if (queueAction) return;
    const session = sessions.activeId;
    queueAction = instruction.id;
    queueNotice = '';
    const request = new AbortController();
    const deadline = setTimeout(() => request.abort(), 20000);
    try {
      let runId: string | undefined;
      if (immediate) {
        const state = await lookupSessionState(session, request.signal);
        if (state.status !== 'found' || !state.state.cancellable_run_id) {
          queueNotice = 'The run is no longer cancellable. Review the instruction.';
          return;
        }
        runId = state.state.cancellable_run_id;
      }
      if (immediate) {
        queueRecoverySession = session;
        const recovery = [instruction.text, draftText(session)].filter(Boolean).join('\n\n');
        rememberTextDraft(session, recovery);
        if (alive && sessions.activeId === session) draft = recovery;
        if (!await flushTextDraft(session) || draftText(session) !== recovery) {
          queueNotice = 'Could not save the follow-up draft. The instruction is still queued.';
          return;
        }
      }
      if (immediate && (!alive || sessions.activeId !== session)) return;
      if (!await withdrawSteering(session, instruction.id)) {
        if (immediate && alive && sessions.activeId === session) draft = draftText(session) || draft;
        queueNotice = 'The instruction has already left the queue. Check its delivery status before resending.';
        return;
      }
      withdrawnLocally.push(instruction.id);
      if (pendingSteer === instruction.text) pendingSteer = '';
      if (!immediate || !runId) return;
      const nextText = draftText(session) || instruction.text;
      if (!alive || sessions.activeId !== session) return;
      draft = nextText;
      if (!await cancelSession(session, runId, request.signal)) {
        queueNotice = 'The instruction was moved to your draft. Review it before sending.';
        return;
      }
      queueNotice = 'Up next · waiting for the run to stop.';
      while (!request.signal.aborted && alive && sessions.activeId === session) {
        const state = await lookupSessionState(session, request.signal);
        if (state.status === 'found' && state.state.run_busy !== true && !state.state.cancellable_run_id &&
            !state.state.executions?.some(execution => execution.role === 'root' && execution.status === 'running') && !sending) {
          await sessions.loadRoster();
          const confirmed = await lookupSessionState(session, request.signal);
          if (confirmed.status !== 'found' || confirmed.state.run_busy === true || confirmed.state.cancellable_run_id) continue;
          if (!alive || sessions.activeId !== session || draft.trim() !== instruction.text.trim() || uploads?.files.length) break;
          queueAction = '';
          queueNotice = '';
          runControl = {id:session, stopping:false, verified:true, settling:false};
          composerActivity.observe(session,{finishing:false,terminalAt:Date.now()});
          await send(true);
          return;
        }
        await new Promise(resolve => setTimeout(resolve, 250));
      }
      if (alive && sessions.activeId === session) queueNotice = 'Your instruction is in the draft. Send it when ready.';
    } catch {
      if (alive && sessions.activeId === session) {
        if (immediate) draft = draftText(session) || draft;
        queueNotice = 'Could not confirm the queue action. Review the conversation before retrying.';
      }
    } finally {
      clearTimeout(deadline);
      queueAction = '';
      queueRecoverySession = '';
    }
  }
  let transcriptEl: HTMLElement;
  let composerEl: HTMLTextAreaElement;
  const composerActivity = createComposerActivity();
  let pausedLap = $state<number>();
  const motionLap = $derived(composerAnimation ? composerActivity.lap : 0);
  const animationPaused = $derived(!!motionLap && pausedLap === motionLap);
  function toggleComposerAnimation() {
    pausedLap = animationPaused ? undefined : motionLap;
  }
  function focusComposer() {
    if (mode === 'monitor') composerEl?.form?.querySelector<HTMLButtonElement>('.monitor-expand')?.focus();
    else composerEl?.focus();
  }
  $effect(() => {
    if (!composerAnimation && composerActivity.lap) composerActivity.suppressMotion(composerActivity.lap);
  });
  $effect(() => {
    const id = sessions.activeId;
    untrack(() => composerActivity.select(id));
  });
  function syncComposerVisibility() {
    composerActivity.setVisible(composerVisible && !document.hidden && mode !== "pocket");
  }
  $effect(syncComposerVisibility);
  $effect.pre(() => {
    if (composerActivity.active && motionLap) return;
    const focused = document.activeElement;
    if (focused?.matches('[data-composer-motion-toggle]') && composerEl?.closest('.composer-region')?.contains(focused)) {
      focusComposer();
    }
  });
  const queuedSteering = $derived(Object.values(sessions.timeline.steering).filter(item => runLive && item.status === 'queued' && !withdrawnLocally.includes(item.id)));
  const steeringToReview = $derived(Object.values(sessions.timeline.steering).filter((item) => (item.status !== 'queued' || !runLive) && item.status !== 'withdrawn' && !steeringDelivered(item.status)));
  function addSteeringToDraft(text: string) {
    draft = draft ? `${draft}\n\n${text}` : text;
    composerEl?.focus();
  }
  // Live stream state (volatile view; the transcript stays the truth).
  let reasoning = $state('');
  let content = $state('');
  let streaming = $state(false);
  let thinkingOpen = $state(true);
  let announced = $state('');
  let commandDismissed=$state(false);
  let commandIndex=$state(0);
  let pendingCompanion=$state<{agent:AgentEntry;task:string}>();
  let commandError=$state('');
  let commandWorking=$state(false);
  let commandGeneration = 0;
  const canDelegateHere=$derived(sessions.isResearch&&!!sessions.active?.ward&&(!activeAgent||allowsCompanions(activeAgent)));
  const wardChoices=$derived(roster?.wardAgents??[]);
  const companions=$derived(companionAgents(roster?.list??[]));
  const dollarCandidates=$derived([
    ...(!activeAgent||allowsCompanions(activeAgent)?companions:[]),
    ...(activeAgent?[activeAgent]:wardChoices),
  ]);
  const dollarMatch=$derived(!commandDismissed&&!skillMenu?matchDollarPrefix(draft,dollarCandidates):null);
  const skillQuery=$derived(!commandDismissed?skillCommandQuery(draft):null);
  const skillOpen=$derived(!commandDismissed&&(skillMenu||skillQuery!==null));
  $effect(()=>{if(skillOpen)untrack(()=>void loadCommandSkills());});
  const commandKind=$derived(pendingCompanion?'owner':skillOpen?'skill':dollarMatch?'agent':null);
  const commandTitle=$derived(commandKind==='owner'?'Choose a ward agent':commandKind==='skill'?'Skills':'Agent commands');
  const commandNote=$derived(pendingCompanion?`Delegate to $${pendingCompanion.agent.name} through a ward agent.`:'');
  const matchingAgents=$derived(commandKind==='owner'?wardChoices.filter(allowsCompanions):dollarMatch?.items??[]);
  const matchingSkillRows=$derived(matchingSkills(skillQuery??'',skillOptions));
  const commandItems=$derived<Suggestion[]>(commandKind==='skill'
    ? matchingSkillRows.map(skill=>({key:skill.name,name:'/'+skill.name,secondary:skill.shared?'Shared':undefined,description:skill.description,kind:'skill'}))
    : matchingAgents.map(agent=>({key:agent.name,name:'$'+agent.name,secondary:agent.type==='companion'?'Subagent · delegated work':agent.ward?'Ward · '+agent.ward:'Ward agent',description:agent.display_name&&agent.display_name!==agent.name?agent.display_name+(agent.description?' · '+agent.description:''):agent.description,kind:'agent'})));
  const commandStatus=$derived(commandWorking?'Checking agent…':commandError||(commandKind==='skill'?(skillLoading?'Loading skills…':skillError||(!commandItems.length?'No matching skills.':'')):!commandItems.length?(roster?.loading?'Loading agents…':'No matching agents.'):''));
  const commandOpen=$derived(!!commandKind && !commandDismissed);
  let commandArmedFor='';
  $effect(()=>{
    if(commandArmedFor!==draft){
      commandArmedFor=draft;
      commandGeneration++;
      commandDismissed=false;
      commandIndex=0;
      pendingCompanion=undefined;
      commandError='';
    }
  });
  $effect(()=>{sessions.activeId;untrack(()=>{commandGeneration++;skillMenu=false;pendingCompanion=undefined;commandDismissed=true;commandError='';});});
  $effect(()=>{if(commandIndex>=commandItems.length)commandIndex=0;});
  // removePick takes the picked skill off the next message; the draft stays.
  function removePick(){
    if(queueAction||recoveringSend)return;
    const name=pickedSkill?.name??'';
    pickedSkill=null;pickBlock='';
    announced=name?`${name} removed.`:'Picked skill removed.';
    composerEl?.focus();
  }
  function dismissCommands(){
    commandGeneration++;
    commandDismissed=true;
    skillMenu=false;
    pendingCompanion=undefined;
    commandError='';
  }
  async function checkCompanion(owner:AgentEntry, companion:AgentEntry):Promise<boolean>{
    if(!allowsCompanions(owner)){commandError='This ward agent cannot delegate.';return false;}
    const result=await getAgent(owner.name);
    if(!result.ok){commandError='Could not check the ward agent. Try again.';return false;}
    if(result.data.type !== 'ward' || !allowsCompanions(result.data)){commandError='This ward agent cannot delegate.';return false;}
    const allowed=result.data.allowed_subagents;
    if(allowed?.length&&!allowed.includes(companion.name)){commandError=`$${companion.name} is not allowed by this ward agent.`;return false;}
    return true;
  }
  async function launchCommandAgent(owner:AgentEntry,prompt:string){
    if(!onstartCommandAgent)return;
    if(uploads?.files.length){commandError='Choose a ward agent before attaching files. Your draft is retained.';return;}
    const origin = sessions.activeId, original = draft;
    const started = await onstartCommandAgent(owner, prompt);
    if (started && draftText(origin) === original) {
      rememberTextDraft(origin, '');
      void flushTextDraft(origin);
    } else if (!started && sessions.activeId === origin && draft === original) {
      commandError = 'Could not open the ward chat.';
    }
  }
  async function pickCommand(key:string){
    if(commandWorking||queueAction||recoveringSend)return;
    if(commandKind==='skill'){
      const skill=matchingSkillRows.find(item=>item.name===key);
      if(!skill)return;
      const action=applySkillPick({isResearch, query:skillQuery, draft, skill});
      dismissCommands();
      if(action.kind==='pick'){pickedSkill=action.pick;draft=action.draft;pickBlock='';announced=action.announcement;}
      else if(action.kind==='type'){draft=action.draft;}
      else {pickBlock=action.reason;announced=action.reason;}
      composerEl?.focus();
      return;
    }
    const agent=matchingAgents.find(item=>item.name===key);
    if(!agent)return;
    const origin=sessions.activeId, original=draft, generation=commandGeneration;
    commandWorking=true;
    commandError='';
    try{
      if(pendingCompanion){
        const chosen=pendingCompanion;
        if(!await checkCompanion(agent,chosen.agent)||sessions.activeId!==origin||draft!==original||generation!==commandGeneration)return;
        await launchCommandAgent(agent,delegationPrompt(chosen.agent.name,chosen.task));
      }else if(agent.type==='companion'){
        if(!canDelegateHere){pendingCompanion={agent,task:''};commandIndex=0;return;}
        if(activeAgent&&!await checkCompanion(activeAgent,agent))return;
        if(sessions.activeId!==origin||draft!==original||generation!==commandGeneration)return;
        draft=delegationPrompt(agent.name);
        dismissCommands();
        composerEl?.focus();
      }else if(isResearch&&sessions.active?.ward===agent.ward&&(!activeAgent||activeAgent.name===agent.name)){
        draft=applyDollarChoice(agent.name);
        dismissCommands();
        composerEl?.focus();
      }else {
        await launchCommandAgent(agent,'');
      }
    }finally{commandWorking=false;}
  }
  function requirementStatus(status: string): string {
    return status === 'evidence_attached' ? 'Evidence attached' : status.replaceAll('_', ' ');
  }
  function modelSelection(source?: string): string {
    return ({ user: 'Selected by you', ward: 'Workspace setting', agent_pin: 'Agent setting', intent: 'Task assignment', inherited: 'Inherited from parent', fallback: 'Fallback' } as Record<string, string>)[source ?? ''] ?? 'Unknown';
  }
  // Continue bar (research sessions near budget).
  let budgetRemaining = $state<number | null>(null);
  let activeDollarAgent = $state('');
  // Which agent chat the person last chose a header model for (an explicit
  // override of that agent's pin; "" = no override in the current chat).

  // The session a send originated in: volatile output and the pending
  // bubble render ONLY while that session is active (switching away
  // mid-send must not leak the live exchange into another transcript).
  let sendSessionId = $state('');
  // The message of the in-flight send, shown as its own optimistic turn
  // until the durable user row lands (research writes it after intent
  // analysis — a 3s+ hole in which the thread used to show nothing).
  let pendingText = $state('');
  // Newest transcript seq when the send began: the row is "landed" only
  // past it (content alone would misread a re-sent identical message).
  let pendingAfterSeq = $state(0);
  // The live work stream (research runs): the session's Timeline SSE —
  // steps, tool calls, delegations, the analysis the moment it lands.
  // ONE stream per active session, owned by the session entity and
  // shared with the right panel (workspace-panels G1 F4): this view only
  // reads it.
  const timeline = $derived(sessions.timeline);
  const rootTelemetry = $derived.by(() => {
    const root = sessions.executions.find((execution) => execution.role === 'root');
    const id = sessions.goalPlan?.execution_id ?? root?.id;
    return (id ? timeline.executionTelemetry[id] : undefined) ?? root?.telemetry;
  });
  async function scrollToLatest() {
    await tick();
    transcriptEl?.scrollTo({ top: transcriptEl.scrollHeight });
  }
  // Switching sessions starts with the most recent message.
  $effect(() => {
    sessions.activeId;
    follow = true;
    void scrollToLatest();
  });
  // The live reply: follow it while it grows — but only while the reader is
  // at the bottom (scrolled up to read, the thread never yanks them back).
  // Keying on `sessions.messages` missed the streaming bubble (local state)
  // and ran before layout: in WebKitGTK, once the page was full, a new reply
  // stayed below the fold under the composer and the Thinking block with it.
  // Watching the transcript's own content, after a frame, is engine-proof.
  let follow = true;
  const atBottom = () => {
    const el = transcriptEl;
    return !!el && el.scrollHeight - el.scrollTop - el.clientHeight < 32;
  };
  const followLatest = () => {
    if (!follow || !transcriptEl) return;
    transcriptEl.scrollTop = transcriptEl.scrollHeight;
  };
  $effect(() => {
    const el = transcriptEl;
    if (!el) return;
    const onScroll = () => { follow = atBottom(); };
    el.addEventListener('scroll', onScroll, { passive: true });
    const afterFrame = () => requestAnimationFrame(() => requestAnimationFrame(followLatest));
    const mutations = new MutationObserver(afterFrame);
    mutations.observe(el, { childList: true, subtree: true, characterData: true, attributes: true, attributeFilter: ['open'] });
    const sizes = new ResizeObserver(afterFrame);
    sizes.observe(el);
    for (const child of el.children) sizes.observe(child);
    return () => {
      el.removeEventListener('scroll', onScroll);
      mutations.disconnect();
      sizes.disconnect();
    };
  });
  // The run's latest narration (agent_step text) — the main thread's
  // live narration while the work itself fills the sidebar. Labelled
  // narration, not thought: Thinking is the model's reasoning.
  // The thread's live card reads the same Timeline frames the Work panel
  // does (one derivation, one truth): the agent's narration and tool calls
  // AS THEY HAPPEN, under the user's message — where the reader is looking.
  // Before this the thread showed a static "Running the full pipeline…"
  // while every sign of life sat in a side panel (2026-12-02).
  const liveActivity = $derived(deriveLive(sessions.isResearch ? timeline.events : []));
  const livePlan = $derived.by(() => {
    const plan = sessions.goalPlan;
    if (!plan?.steps.length) return undefined;
    const root = [...sessions.executions].reverse().find(execution => execution.role === 'root' && execution.status === 'running');
    const fresh = timeline.events.some(event => event.goalPlan?.plan.execution_id === plan.execution_id && !event.replayed &&
      (sessions.runSince === null || event.receivedAt >= sessions.runSince));
    return fresh || (sessions.runSince === null && root?.id === plan.execution_id) ? plan : undefined;
  });
  // The live execution's agent, for the card's label (newest attributed frame).
  const liveAgentLabel = $derived.by<string | undefined>(() => {
    const exec = liveActivity.executionId;
    if (!exec) return undefined;
    for (let i = timeline.events.length - 1; i >= 0; i--) {
      const e = timeline.events[i];
      if (e.executionId === exec && e.agent && e.agent !== 'root') return e.agent;
    }
    return undefined;
  });
  // Unassigned research sessions open Work on wide screens.
  // Agent chats keep the panel at the user's chosen setting. The callback is UNTRACKED: the
  // effect never re-runs because the layout the callback reads changed
  // (closing the panel while a research session is active stays closed).
  $effect(() => {
    sessions.activeId; // every research session activation, not just the type flip
    if (sessions.isResearch && !sessions.active?.agent) untrack(() => onresearch?.());
  });
  // A session switch drops the previous session's stream (the entity
  // reconnects for the new one) — nothing of ours is pending at open.
  const unavailableAgent = $derived(sessions.active?.agent && !activeAgent ? sessions.active.agent : '');
  function modelFor(text: string) {
    const target = parseLeadingDollarAgent(text)?.name ?? activeAgent?.name;
    return modelOverride ?? ((target ? roster?.byName(target)?.model : undefined) || fallbackModel || '');
  }
  let runControl = $state<{id: string; runId?: string; stopping: boolean; verified: boolean; settling: boolean}>();
  let updating = $state(false);
  const currentControl = $derived(runControl?.id === sessions.activeId ? runControl : undefined);
  const confirmedRun = $derived(currentControl?.runId);
  const needsModel = $derived(!confirmedRun && !modelFor(draft));
  const draftReady = $derived((draft.trim() !== '' || !!uploads?.files.length) && !updating && !queueAction && !attachmentBusy && !commandOpen && !commandWorking && !recoveringSend && !/^\s*[$/]$/.test(draft) &&
    !unavailableAgent && (uploads?.files.every(file => file.source || file.staged) ?? true));
  const canUpdate = $derived(!!confirmedRun && !currentControl?.stopping && draftReady && (!sending || !uploads?.files.length));
  const canSend = $derived(modelPreferenceStatus !== "loading" && draftReady && !sending && !!currentControl?.verified && !confirmedRun && !currentControl.stopping && !currentControl.settling && !composerActivity.active && !needsModel);
  // The message most recently handed to a live run, shown until its row lands.
  $effect(() => {
    if (recoveringSend && pendingText && sendSessionId === sessions.activeId &&
        sessions.messages.some(m => m.role === 'user' && (m.seq ?? 0) > pendingAfterSeq && (m.content === pendingText || m.content.endsWith(' ' + pendingText)))) {
      recoveringSend = false;
      if (draftText(sendSessionId)?.trim() === pendingText.trim()) rememberTextDraft(sendSessionId, '');
    }
  });
  let pendingSteer = $state('');
  $effect(() => {
    if (pendingSteer && (sessions.messages.some((m) => m.role === 'user' && m.content === pendingSteer) || Object.values(sessions.timeline.steering).some(item => item.text === pendingSteer && item.status === 'withdrawn'))) pendingSteer = '';
  });
  const isResearch = $derived(sessions.isResearch);
  // Turns: the transcript split at USER rows — each turn carries the
  // rows that follow (tool intents + results → steps; final assistant
  // content → answers). Children's injected user rows (delegation
  // context) are absorbed into the preceding turn so the step tree
  // nests them instead of breaking the view.
  // The root's tool-free rows are conversation replies. Delegated reports
  // stay with the steps and surface through the delegation slideout.
  type Turn = ConversationTurn & { groups: DelegationGroup[] };
  const pendingSend = $derived.by(() => {
    if (!sending || sessions.activeId !== sendSessionId) return null;
    // Agent commands can persist the prompt without the routing prefix.
    const prompt = parseLeadingDollarAgent(pendingText)?.prompt;
    const stripped = prompt && sessions.messages.some(row =>
      row.role === 'user' && row.seq > pendingAfterSeq && row.content.trim() === prompt);
    return { text: stripped ? prompt : pendingText, afterSeq: pendingAfterSeq };
  });
  const turns = $derived.by<Turn[]>(() => {
    const out = conversationTurns(sessions.messages, sessions.executions, sessions.activeId, sessions.active?.agent)
      .map((turn) => ({ ...turn, groups: delegationGroups(turn.rows) }));
    // A send in flight is LIVE only as its own (optimistic or just-landed)
    // turn — never by marking the previous turn, whose narration would then
    // replay as if it answered the new message.
    return withPendingTurn(out, pendingSend);
  });
  const pendingRow = $derived(awaitingRow(turns, pendingSend));
  // A run is LIVE for the active session when this client's send is in
  // flight (Enter → the engine's terminal) OR the engine reports a live run
  // (started from another tab, a schedule, the API). The live card is
  // gated on THIS — the whole run — not on the user row's arrival: the row
  // lands seconds before the first frame, and a card that vanished there
  // left the thread blank while the agent worked (2026-12-02).
  let engineActivity = $state<{ id: string; active: boolean | undefined }>();
  const runLive = $derived(
    (sending && sessions.activeId === sendSessionId) || sessions.isRunning(sessions.activeId)
      || (engineActivity?.id === sessions.activeId && engineActivity.active),
  );
  const preview = $derived.by(() => {
    const answer = sessions.timeline.answer;
    const turn = turns.at(-1);
    if (!answer || !runLive || turn?.answers.length || turn?.user?.id !== answer.goal_message_id) return '';
    return answer.content;
  });
  const agentChat = $derived(isResearch && !!sessions.active?.agent);
  const agentNeedsSetup = $derived(agentChat && !!activeAgent && (modelStatus === 'empty' || (!modelFor(draft) && modelStatus === 'failed')));
  const agentWelcome = $derived(
    agentChat && !!activeAgent && !roster?.unavailable && !sessions.loading && !sessions.sendError
      && engineActivity?.id === sessions.activeId && engineActivity.active === false
      && sessions.messages.length === 0 && !pendingRow && !runLive
      && rootTelemetry?.phase !== 'partial' && !rootTelemetry?.termination_reason
      && !agentNeedsSetup,
  );
  const chatModelOverride = $derived(!!modelOverride);
  const chatModelPreference = $derived(activeAgent && !roster?.unavailable ? (modelOverride || activeAgent.model) : undefined);
  // Delegation pills: one per delegate_agent call in a turn; the
  // slideout shows the chosen one. The pill keeps the focus for return.
  let openDelegation = $state<{ turn: string; callId: string } | null>(null);
  let pillTrigger = $state<HTMLButtonElement | null>(null);
  const openGroup = $derived.by<DelegationGroup | null>(() => {
    if (!openDelegation) return null;
    const want = openDelegation;
    const turn = turns.find((t) => t.key === want.turn);
    return turn ? turn.groups.find((g) => g.callId === want.callId) ?? null : null;
  });
  function showDelegation(turnKey: string, g: DelegationGroup, el: HTMLButtonElement) {
    pillTrigger = el;
    openDelegation = { turn: turnKey, callId: g.callId };
  }
  function closeDelegation() {
    openDelegation = null;
    pillTrigger?.focus();
  }
  // The run-details popover (the (i) chip): open state + the
  // trigger ref for focus return on close.
  let analysisOpen = $state(false);
  let analysisTrigger = $state<HTMLButtonElement | null>(null);
  $effect(() => {
    sessions.activeId;
    analysisOpen = false;
  });
  // The goal plan, provisional progress and the original purpose are run
  // telemetry: they live in the run-details dialog, never in the main
  // content area.
  const hasRunTelemetry = $derived(
    isResearch && !agentChat
      && (sessions.originalResearchIntent !== undefined
        || (rootTelemetry?.model ?? '') !== ''
        || (sessions.goalPlan?.steps.length ?? 0) > 0
        || (sessions.goalProgress?.findings.length ?? 0) > 0
        || (sessions.goalProgress?.unresolved.length ?? 0) > 0),
  );
  $effect(() => {
    if (analysisOpen) void tick().then(() => document.getElementById('analysis-popover')?.focus());
  });
  async function closeAnalysis() {
    analysisOpen = false;
    await tick();
    analysisTrigger?.focus();
  }

  // Steering: a research run that is already live takes the message INTO
  // the run — the engine injects it as a user turn before the next model
  // call — instead of starting a second, concurrent turn. The transcript
  // shows it like any user turn; the live rail picks it up as a frame.
  // A message typed while a run is LIVE goes INTO the run (steered: read
  // at its next model call). The roster's "running" is only the HINT for
  // the placeholder — the ENGINE is the truth: if it reports no live run
  // (409) the message falls through to a normal send, so a stale roster
  // can never misroute a turn (2026-12-01).
  async function steer(sessionId: string, text: string, runId: string): Promise<boolean> {
    sessions.sendError = '';
    const request = new AbortController();
    const deadline = setTimeout(() => request.abort(), 20000);
    try {
      await steerSession(sessionId, text, {signal: request.signal, runId});
      if (draftText(sessionId)?.trim() === text) {
        rememberTextDraft(sessionId, '');
      }
      for (const listener of draftListeners) listener(sessionId, text);
      if (alive && sessions.activeId === sessionId) pendingSteer = text;
      // Visible confirmation: the injected row lands at the run's next
      // model call; until then show the user their message was taken.
      return true;
    } catch (e) {
      const status = (e as { status?: number }).status;
      if (status === 409) {
        if (!alive || sessions.activeId !== sessionId) return true;
        if (draft.trim() !== text) {
          sessions.sendError = 'The run ended before your instruction was sent. Review your message and send it again.';
          return true;
        }
        return false;
      }
      if (alive && sessions.activeId === sessionId) sessions.sendError = e instanceof Error ? e.message : String(e);
      return true; // a real failure: keep the draft, don't double-send
    } finally {
      clearTimeout(deadline);
    }
  }

  function observeQuickAgent(session: string, active: () => boolean) {
    let timer: ReturnType<typeof setTimeout> | undefined;
    const attach = (attempt: number) => {
      if (!active() || sessions.activeId !== session || attempt > 12) return;
      sessions.timeline.connect(session);
      timer = setTimeout(() => {
        if (!sessions.timeline.connected) attach(attempt + 1);
      }, Math.min(250 * (attempt + 1), 1000));
    };
    attach(0);
    return () => {
      clearTimeout(timer);
      if (sessions.activeId === session && !sessions.recovering(session)) sessions.timeline.close();
    };
  }

  async function send(forceNewTurn = false) {
    let rawText = draft.trim();
    const updateRun = !forceNewTurn && canUpdate ? confirmedRun : undefined;
    if (!canSend && !updateRun) return;
    if (!forceNewTurn && (currentControl?.stopping || (composerActivity.active && !confirmedRun))) return;
    const origin = sessions.activeId, original = draft;
    const command = parseLeadingDollarAgent(rawText);
    const target = command && roster?.byName(command.name);
    // A picked skill rides a plain Quick Chat message (S2b): any other route
    // would drop it, so nothing is sent and the reason is shown.
    const blocked=pickedSendBlock({pick:pickedSkill,isResearch,text:draft,files:uploads?.files.length??0,updating:!!updateRun,dollarCommand:!!(command&&target),forced:forceNewTurn});
    if(blocked){pickBlock=blocked;announced=blocked;return;}
    pickBlock='';
    if (command && target && companions.some(agent => agent.name === target.name)) {
      if (!canDelegateHere) {
        pendingCompanion = { agent: target, task: command.prompt };
        commandDismissed = false;
        commandIndex = 0;
        return;
      }
      commandWorking = true;
      try {
        if (activeAgent && !await checkCompanion(activeAgent, target)) {
          if (sessions.activeId === origin) sessions.sendError = commandError;
          return;
        }
        if (sessions.activeId !== origin || draft !== original) return;
        rawText = delegationPrompt(target.name, command.prompt);
      } finally {
        commandWorking = false;
      }
    } else if (command && target?.type === 'ward' &&
        (!isResearch || sessions.active?.ward !== target.ward || (activeAgent && activeAgent.name !== target.name))) {
      commandWorking = true;
      try {
        await launchCommandAgent(target, command.prompt);
      } finally {
        commandWorking = false;
      }
      return;
    }
    if (mode==='pocket') onmode?.('monitor');
    const sessionId = sessions.activeId;
    if (updateRun) {
      if (sessionId !== origin || confirmedRun !== updateRun || currentControl?.stopping) {
        sessions.sendError = 'The run changed before your update was sent. Review your message and send again.';
        return;
      }
      updating = true;
      try {
        if (uploads?.files.length) {
          await sendWithFiles(sessionId, rawText, modelFor(rawText), isResearch, updateRun);
        } else if (!await steer(sessionId, rawText, updateRun)) {
          if (alive && sessions.activeId === sessionId) sessions.sendError = 'The run ended before your update was sent. Send again to start a new message.';
        }
      } finally {
        updating = false;
      }
      return;
    }
    if (!currentControl?.verified || confirmedRun || currentControl.stopping || currentControl.settling || composerActivity.active) {
      sessions.sendError = 'The run state changed before sending. Review your message and send again.';
      return;
    }
    if (uploads?.files.length) {
      await sendWithFiles(sessionId, rawText, modelFor(rawText), isResearch);
      return;
    }
    if (sessions.activeId !== sessionId) return;
    // In an explicit Agent Chat, automatically prefix `$<agent>` unless already specified.
    const parsedDollar = parseLeadingDollarAgent(rawText);
    const wireText = activeAgent && !parsedDollar ? `$${activeAgent.name} ${rawText}` : rawText;
    const dollarTarget = parsedDollar?.name ?? activeAgent?.name ?? '';
    const sendModel = modelFor(rawText);
    const effort = effortFor?.(sendModel);
    if (!sendModel) return;

    recoveringSend = forceNewTurn;
    sending = true;
    streaming = true;
    reasoning = '';
    content = '';
    thinkingOpen = false;
    announced = '';
    budgetRemaining = null;
    activeDollarAgent = dollarTarget;
    sessions.sendError = '';
    sendSessionId = sessionId;
    sessions.beginRun();
    // what a refused pick gives back (S2b): the draft as typed, the pick, and
    // whether the person has touched either since
    const snapshot=pickedSkill?{draft,pick:pickedSkill,session:sessionId,revision:editRevision,activation}:null;
    const pickInput=pickRequest(pickedSkill);
    provisionalClear=!!snapshot;
    draft = '';
    pendingText = rawText;
    pendingAfterSeq = sessions.messages.reduce((m, x) => Math.max(m, x.seq ?? 0), 0);
    const finishComposerRun = composerActivity.dispatched(sessionId);
    // Lazily attach timeline SSE during active `$<agent>` runs in Quick Chat
    // (idle EventSource stays 0). A FRESH home has no `default` row until the
    // send creates it, so the events route answers 404 and EventSource gives
    // up for good — retry with a bounded backoff while the send is in flight,
    // and only while the person is still on this chat.
    const closeAgentStream = !isResearch && dollarTarget ? observeQuickAgent(sessionId, () => sending) : undefined;
    try {
      let result: Awaited<ReturnType<typeof sendChatMessage>>;
      if (isResearch) {
        const rosterTick = setInterval(() => void sessions.loadRoster(), 4000);
        try {
          result = await sendChatMessage(wireText, sendModel, sessionId, undefined, effort);
        } finally {
          clearInterval(rosterTick);
        }
      } else {
        result = await streamChatMessage(wireText, sendModel, (d) => {
          if (!alive || sessions.activeId !== sessionId || sendSessionId !== sessionId) return;
          if (d.kind === 'reasoning') reasoning += d.text;
          else content += d.text;
        }, sessionId, undefined, effort, pickInput);
      }
      finishComposerRun();
      const interrupted = result.errorReason === 'stream_interrupted';
      const synced = await sessions.reconcile(sessionId, interrupted ? pendingAfterSeq : undefined, result.endCursor);
      if (!alive || sessions.activeId !== sessionId) return;
      if (!synced && result.ok) {
        sessions.sendError = 'The reply finished. Refresh the transcript to see it.';
      }
      provisionalClear = false;
      if (result.errorReason === 'skill_refused' && snapshot) {
        // refused before anything was stored: the message and the pick come
        // back — unless the person has moved on, typed, switched chat or
        // removed the pick since; their newer edits always win
        const untouched=alive&&sessions.activeId===snapshot.session&&snapshot.activation===activation&&editRevision===snapshot.revision&&draft===''&&pickedSkill===snapshot.pick;
        if(untouched)draft=snapshot.draft;else pickedSkill=null;
        sessions.sendError=result.errorMessage??'The picked skill could not be loaded.';
        announced=untouched?'The picked skill was refused. Your message is back in the composer.':'The picked skill was refused.';
      } else if (!result.ok) {
        if (snapshot && alive && sessions.activeId === sessionId && pickedSkill === snapshot.pick) pickedSkill = null; // committed, then failed: the pick was spent
        if (forceNewTurn && alive && sessions.activeId === sessionId && !draft.trim()) draft = rawText;
        sessions.sendError = result.errorMessage ?? 'send failed';
        announced = interrupted ? 'Delivery unconfirmed.' : 'Reply failed.';
      } else {
        if (snapshot && alive && sessions.activeId === sessionId && pickedSkill === snapshot.pick) pickedSkill = null;
        if (forceNewTurn && draftText(sessionId)?.trim() === rawText) { rememberTextDraft(sessionId, ''); void flushTextDraft(sessionId); }
        announced = 'Reply complete.';
      }
    } catch (error) {
      if (forceNewTurn && alive && sessions.activeId === sessionId && !draft.trim()) draft = rawText;
      if (alive && sessions.activeId === sessionId) sessions.sendError = error instanceof Error ? error.message : 'Could not confirm the send.';
    } finally {
      finishComposerRun();
      closeAgentStream?.();
      provisionalClear = false;
      recoveringSend = false;
      sending = false;
      streaming = false;
      pendingText = '';
      activeDollarAgent = '';
    }
  }
  async function sendWithFiles(session: string, text: string, model: string, research: boolean, updateRun?: string) {
    const effort = effortFor?.(model);
    const current = restoreAttachmentDraft(session);
    const after = sessions.cursor;
    current.phase = 'uploading';
    current.error = '';
    current.text = text;
    rememberAttachmentDraft(session);
    let closeAgentStream: (() => void) | undefined;
    let finishComposerRun: (() => void) | undefined;
    const finishDraft = () => {
      clearAttachmentDraft(session);
      rememberTextDraft(session, '');
      for (const listener of draftListeners) listener(session, text);
    };
    try {
      if (current.attempted) {
        const existing = await reconcileAttachmentDraft(session);
        if (existing && existing.status !== 'undelivered') {
          finishDraft();
          await sessions.reconcile(session);
          return;
        }
      }
      const files = await stageAttachmentDraft(session);
      current.phase = 'sending';
      if (updateRun) {
        try {
          await steerSession(session, text, { attachments: files, runId:updateRun });
          finishDraft();
          return;
        } catch (error) {
          if ((error as { code?: string }).code !== 'no_live_run') throw error;
          throw new Error('The run ended before your update was sent. Send again to start a new message.');
        }
      }
      if (!model) throw new Error('Choose a model before sending.');
      if (alive && sessions.activeId === session) {
        sessions.sendError = '';
        sendSessionId = session;
        reasoning = '';
        content = '';
        announced = '';
        streaming = !research;
      }
      if (!research && parseLeadingDollarAgent(text)?.name) {
        closeAgentStream = observeQuickAgent(session, () => current.phase === 'sending');
      }
      if (alive && sessions.activeId === session) finishComposerRun = composerActivity.dispatched(session);
      const result = research
        ? await sendChatMessage(text, model, session, files, effort)
        : await streamChatMessage(text, model, (delta) => {
          if (!alive || sessions.activeId !== session || sendSessionId !== session) return;
          if (delta.kind === 'reasoning') reasoning += delta.text;
          else content += delta.text;
        }, session, files, effort);
      finishComposerRun?.();
      const committed = result.messages.some((row) => row.submission_id === files.submission_id);
      if (committed || result.ok) {
        finishDraft();
        if (!result.ok && alive && sessions.activeId === session) sessions.sendError = result.errorMessage ?? 'The reply failed.';
      } else {
        if (result.errorReason?.startsWith('attachment_') && result.errorReason !== 'attachment_conflict') {
          current.attempted = false;
          if (result.errorReason === 'attachment_unavailable') {
            for (const file of current.files) file.staged = undefined;
          }
          if (result.errorReason === 'attachment_limit') await refreshAttachmentLimits().catch(() => undefined);
          rememberAttachmentDraft(session);
        }
        current.error = result.errorMessage ?? 'Could not confirm the send. Retry to check its status.';
      }
      const interrupted = result.errorReason === 'stream_interrupted';
      await sessions.reconcile(session, interrupted ? after : undefined, result.endCursor);
    } catch (error) {
      current.error = error instanceof Error ? error.message : 'Could not send the attachments.';
      if ((error as { code?: string }).code === 'attachment_limit') await refreshAttachmentLimits().catch(() => undefined);
    } finally {
      finishComposerRun?.();
      closeAgentStream?.();
      current.phase = 'idle';
      if (sendSessionId === session && !sending) streaming = false;
    }
  }

  function addFiles(files: File[], rejectedFolder = false) {
    const session = sessions.activeId;
    const current = restoreAttachmentDraft(session);
    if (!current.attempted) current.text = draft;
    void addDraftFiles(session, files, rejectedFolder);
  }

  function dragHasFiles(event: DragEvent) {
    return event.dataTransfer?.types.includes('Files');
  }

  function dropFiles(event: DragEvent) {
    fileDragDepth = 0;
    const transfer = event.dataTransfer;
    if (!transfer || !dragHasFiles(event)) return;
    event.preventDefault();
    if (attachmentBusy || uploads?.attempted) return;
    const items = [...transfer.items].filter((item) => item.kind === 'file');
    let rejectedFolder = false;
    const files = items.length ? items.flatMap((item) => {
      if (item.webkitGetAsEntry?.()?.isDirectory) {
        rejectedFolder = true;
        return [];
      }
      const file = item.getAsFile();
      return file ? [file] : [];
    }) : [...transfer.files];
    addFiles(files, rejectedFolder);
  }

  async function recoverSteering(instruction: { id: string; text: string; hasAttachments?: boolean }) {
    if (!instruction.hasAttachments) {
      addSteeringToDraft(instruction.text);
      return;
    }
    const session = sessions.activeId;
    const current = restoreAttachmentDraft(session);
    if (current.phase !== 'idle' || current.attempted || recovering.has(session)) return;
    recovering.add(session);
    try {
      const submission = await getAttachmentSubmission(session, instruction.id);
      if (!alive || sessions.activeId !== session || current.phase !== 'idle' || current.attempted) return;
      if (!submission) throw new Error('These attachments are no longer available.');
      if (submission.status !== 'undelivered') {
        current.error = submission.status === 'accepted' ? 'This message is already in the transcript.' : 'Delivery is still unconfirmed.';
        return;
      }
      if (submission.attachments.some((file) => current.files.some((draftFile) => draftFile.staged?.id === file.id))) {
        current.error = 'These files are already in the draft.';
        return;
      }
      const reuse = !submission.saved_message && draft.trim() === '' && current.files.length === 0;
      if (instruction.text) addSteeringToDraft(instruction.text);
      restoreSteeredFiles(session, submission.attachments, reuse ? submission.id : undefined, draft);
    } catch (error) {
      current.error = error instanceof Error ? error.message : 'Could not recover the files.';
    } finally {
      recovering.delete(session);
    }
  }
  function onkeydown(event: KeyboardEvent) {
    if (event.isComposing) return;
    if (commandOpen) {
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        if(commandItems.length)commandIndex=(commandIndex+(event.key==='ArrowDown'?1:-1)+commandItems.length)%commandItems.length;
        return;
      }
      if (event.key === 'Enter' || (event.key === 'Tab' && !event.shiftKey && commandItems.length)) {
        event.preventDefault();
        const chosen=commandItems[commandIndex]??commandItems[0];
        if(chosen)void pickCommand(chosen.key);
        return;
      }
      if (event.key === 'Escape') {
        event.preventDefault();
        dismissCommands();
        return;
      }
    }
    if (event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      void send();
    }
  }
  async function extend() {
    const res = await continueSession(sessions.activeId, 25);
    if (res.ok) {
      budgetRemaining = (budgetRemaining ?? 0) + res.granted;
      announced = `Extended by ${res.granted} iterations.`;
    }
  }
  // The composer's acknowledgment. The roster's running flag lags a send
  // by up to its 4s refresh, so right after Enter the placeholder used to
  // fall from "Steer…" back to "Research question" — the "it heard me"
  // signal vanished for the whole intent-analysis window. `sending` is the
  // engine's truth for THIS client's run; while the row has not landed the
  // placeholder says so outright.
  const sessionPlaceholder = $derived.by<string>(() => {
    if (confirmedRun) return 'Steer the running research — read at its next step…';
    if (!isResearch) return `Message ${brand.name}`;
    if (sending && sessions.activeId === sendSessionId) return 'Sending your message…';
    return 'Ask a question or give the agent a task…';
  });
</script>

<svelte:document onvisibilitychange={syncComposerVisibility} />
<svelte:window onpagehide={() => { if (draftSession) void flushTextDraft(draftSession, true); }} onoffline={composerActivity.disconnect} ononline={composerActivity.connect} />

<div class="chat-region" data-chat-mode={mode} role="region" aria-label="Chat" class:research={isResearch} class:named-chat={!!sessions.active?.agent}
  data-karta-native-drop={attachmentBusy || uploads?.attempted || sending || unavailableAgent ? undefined : ''}
  ondragenter={(event) => { if (dragHasFiles(event)) { event.preventDefault(); fileDragDepth++; } }}
  ondragover={(event) => { if (dragHasFiles(event)) { event.preventDefault(); if (event.dataTransfer) event.dataTransfer.dropEffect = attachmentBusy || uploads?.attempted ? 'none' : 'copy'; } }}
  ondragleave={() => { fileDragDepth = Math.max(0, fileDragDepth - 1); }}
  ondrop={dropFiles}>
  {#if fileDragDepth && !attachmentBusy && !uploads?.attempted}<div class="file-drop-hint">Drop files to attach</div>{/if}
  {#if sessions.sendError || pendingSteer || onretrychat}
    <div class="chat-notices">
    {#if onretrychat}
      <div class="chat-banner" role="status">
        Could not refresh this chat. <button type="button" class="studio-btn" onclick={() => void onretrychat?.()}>Retry</button>
      </div>
    {/if}
    {#if sessions.sendError === 'daemon'}
      <div class="chat-banner" role="alert">
        <strong>Daemon unreachable.</strong> Start it with <code>task dev:all</code>; your transcript is safe locally.
      </div>
    {:else if sessions.sendError}
      <div class="chat-banner" role="alert">{sessions.sendError}</div>
    {/if}
    <!-- Steer confirmation: the user handed a message to the live run; it
         is read at the run's next model call. Shown until that row lands. -->
    {#if pendingSteer}
      <div class="chat-banner steer-banner" role="status">
        <strong>↑ Sent into the running research.</strong> It is read at the agent's next step — <em>{pendingSteer}</em>
      </div>
    {/if}
    </div>
  {/if}
  <span class="sr-only" aria-live="polite">{announced}</span>
  <div class="transcript" class:centered-empty={agentWelcome} class:quick-welcome={!isResearch && sessions.messages.length === 0} bind:this={transcriptEl} role="region" aria-label="Conversation transcript">
    {#if rootTelemetry?.termination_reason === 'deadline_exceeded'}
      <p class="chat-banner" role="status">Time limit reached. Completed work remains available, but this research may be incomplete.</p>
    {:else if rootTelemetry?.termination_reason === 'model_timeout'}
      <p class="chat-banner" role="status">A model took too long to respond. Completed work remains available; this research may be incomplete. {#if onmodelsetup}<button type="button" class="link-btn" onclick={onmodelsetup}>Review model</button>{/if}</p>
    {:else if rootTelemetry?.termination_reason === 'model_call_limit'}
      <p class="chat-banner" role="status">Model call limit reached. Completed work remains available, but this research may be incomplete.</p>
    {:else if rootTelemetry?.termination_reason === 'plan_incomplete'}
      <p class="chat-banner" role="status">The plan has unfinished steps. This result is partial; review the plan for details.</p>
    {:else if rootTelemetry?.phase === 'partial'}
      <p class="chat-banner" role="status">Some work reached a limit. The result is partial and may have missing evidence.</p>
    {/if}
    {#if unavailableAgent && roster?.loaded}
      <p class="chat-banner" role="status">
        {#if roster.byName(unavailableAgent)?.type === 'companion'}
          This conversation is read-only. Start a ward chat or use <button type="button" class="link-btn" onclick={onopenQuickChat}>Quick Chat</button> for new work.
        {:else}
          Agent ${unavailableAgent} is unavailable. You can still read this conversation. {#if onmanageAgents}<button type="button" class="link-btn" onclick={onmanageAgents}>View agents</button>{/if}
        {/if}
      </p>
    {/if}
    {#if isResearch && !agentChat}
      <!-- Run details: an (i) button opening the popover with the
           session's run telemetry — the goal plan, progress and the
           original purpose. (The pre-run analyst's chip left in 38c.) -->
      <div class="analysis-chip-row">
        <span class="analysis-chip">
          <Microscope size={13} aria-hidden="true" />
          <span class="chip-intent">Run details</span>
          <button
            type="button"
            class="info-btn"
            bind:this={analysisTrigger}
            aria-label="Run details"
            aria-expanded={analysisOpen}
            aria-controls="analysis-popover"
            disabled={!hasRunTelemetry}
            onclick={() => (analysisOpen = !analysisOpen)}
          ><Info size={14} aria-hidden="true" /></button>
        </span>
      </div>
    {/if}
    {#if analysisOpen && hasRunTelemetry}
      <!-- svelte-ignore a11y_no_noninteractive_element_interactions -->
      <div class="analysis-popover-wrap" role="presentation">
        <div id="analysis-popover" class="analysis-popover" role="dialog" aria-label="Run details" tabindex="-1" onkeydown={(e) => { if (e.key === 'Escape') void closeAnalysis(); }}>
          <header class="analysis-head">
            <Microscope size={16} aria-hidden="true" />
            <h2>Run details</h2>
            <button type="button" class="icon-button pop-close" aria-label="Close run details" onclick={() => void closeAnalysis()}><X size={16} /></button>
          </header>
          {#if rootTelemetry?.model}
            <dl class="analysis-facts">
              <div><dt>Model</dt><dd>{rootTelemetry.model} ({modelSelection(rootTelemetry.model_source)})</dd></div>
              {#if rootTelemetry.model_reason}<div><dt>Selection reason</dt><dd>{rootTelemetry.model_reason}</dd></div>{/if}
            </dl>
          {/if}
          {#if sessions.originalResearchIntent}
            <section class="analysis-section" aria-label="Original research purpose">
              <h3>Original research purpose</h3>
              <p class="analysis-prose">{sessions.originalResearchIntent.goal}</p>
              {#if sessions.originalResearchIntent.analysis_availability === 'available'}
                <p class="muted small">Original analysis: recorded before the pre-run analyst was retired.</p>
              {:else if sessions.originalResearchIntent.analysis_availability === 'ambiguous'}
                <p class="muted small">Original analysis could not be reliably attributed.</p>
              {:else}
                <p class="muted small">Original analysis is unavailable.</p>
              {/if}
            </section>
          {/if}
          {#if sessions.goalPlan && sessions.goalPlan.steps.length}
            <section class="analysis-section" aria-label="Goal plan">
              <h3>Goal plan</h3>
              <p class="muted small">Steps show work status; evidence is assessed separately.</p>
              <ol class="analysis-list">
                {#each sessions.goalPlan.steps as step (step.id)}
                  <li>
                    <strong>{step.task}</strong> <span class="muted">{step.status}</span>
                    {#if step.agent}<span> · {step.agent}</span>{/if}
                    {#if step.depends_on.length}<p class="muted small">Depends on: {step.depends_on.join(', ')}</p>{/if}
                    {#if step.acceptance_criteria.length}
                      <ul>{#each step.acceptance_criteria as criterion}<li>{criterion}</li>{/each}</ul>
                    {/if}
                  </li>
                {/each}
              </ol>
            </section>
          {/if}
          {#if sessions.goalProgress && (sessions.goalProgress.findings.length || sessions.goalProgress.unresolved.length)}
            <section class="analysis-section" aria-label="Provisional progress">
              <h3>Provisional progress</h3>
              <p class="muted small">These summaries and requirements are not factually verified.</p>
              {#if sessions.goalProgress.findings.length}
                <ul class="analysis-list">
                  {#each sessions.goalProgress.findings as finding}
                    <li><strong>{finding.agent}</strong> · {finding.status}: {finding.summary}</li>
                  {/each}
                </ul>
              {/if}
              {#if sessions.goalProgress.unresolved.length}
                <ul class="analysis-list">
                  {#each sessions.goalProgress.unresolved as requirement}
                    <li>{requirement.criterion} · {requirementStatus(requirement.status)}{#if requirement.evidence_refs?.length}{' '}({requirement.evidence_refs.length} source reference{requirement.evidence_refs.length === 1 ? '' : 's'}){/if}</li>
                  {/each}
                </ul>
              {/if}
              {#if sessions.goalProgress.truncated}<p class="muted small">Some earlier progress is omitted from this view.</p>{/if}
            </section>
          {/if}
        </div>
      </div>
    {/if}
    {#if sessions.loading}
      <div class="chat-empty"><p class="muted">Loading the conversation…</p></div>
    {:else if sessions.messages.length === 0 && !pendingRow && !runLive}
      <!-- Never while a run is live: a session with a message in flight is
           not empty — the welcome banner used to cover the sent message. -->
      <div class="chat-empty">

        {#if agentWelcome && activeAgent}
          {#if starterWelcome}
            <span class="welcome-mark"><AgentMark label={activeAgent.display_name || activeAgent.name}/></span>
            <h3>I’m {activeAgent.display_name || activeAgent.name}. What shall we work on?</h3>
            <p class="muted">Choose a first task or ask your own question.</p>
            <div class="welcome-examples" aria-label="Starter tasks">
              {#each [{label:'Summarize a meeting',prompt:'Summarize these sample meeting notes: Alex will send the draft on Friday. Priya will review the budget by Monday. The team agreed to test the pilot with five users. Extract decisions and action items.'},{label:'Create a presentation',prompt:'Create a five-slide editable PowerPoint deck explaining a new product idea. Use a simple example and publish the deck.'},{label:'Plan a product idea',prompt:'Help me turn a product idea into a practical product plan.'},{label:'Prototype an idea',prompt:'Make and publish a clickable HTML prototype for a personal dashboard.'},{label:'Research a question',prompt:'Help me research a question and give me a concise answer with sources.'}] as example (example.label)}
                <button type="button" onclick={()=>{draft=example.prompt;composerEl?.focus();}}><strong>{example.label}</strong></button>
              {/each}
            </div>
          {:else}<h3>Start a chat with {activeAgent.display_name || activeAgent.name}</h3>{/if}
        {:else if isResearch && !agentChat}
          <h3>A research session</h3>
          <p class="muted">Ask a question or give the agent a task.</p>
        {:else if !agentChat}
          <span class="welcome-mark"><MessageSquare size={23} aria-hidden="true" /></span><h3>What are you working on?</h3>
          <p class="muted">Ask a question, think through a decision or plan your next task.</p>
          <div class="welcome-examples" aria-label="Example prompts">
            {#each [{ label: 'Plan a task', prompt: 'Help me plan a community project.' }, { label: 'Compare options', prompt: 'Help me compare options and decide which one fits my needs.' }, { label: 'Summarize something', prompt: 'Help me summarize the key points of a document.' }] as example (example.label)}
              <button type="button" onclick={() => { draft = example.prompt; composerEl?.focus(); }}><strong>{example.label}</strong><span>{example.prompt}</span></button>
            {/each}
          </div>
        {/if}
      </div>
    {:else}
      {#each turns as turn (turn.key)}
        {#if turn.user}
          <!-- The optimistic turn (key PENDING_TURN_KEY) carries only the
               text until the durable row lands; it is still the user's
               message and must be on screen the moment Enter is pressed. -->
          <article data-message-id={turn.user.id} tabindex="-1" class="bubble user" class:pending-turn={turn.key === PENDING_TURN_KEY} aria-label={turn.key === PENDING_TURN_KEY ? 'Your message, sending' : 'Your message'}>
            {#if turn.user.content?.trim()}
              <div class="user-message-line">
                <span class="user-text">{turn.user.content}</span>
                {#if turn.key !== PENDING_TURN_KEY}<CopyMessage text={turn.user.content} />{/if}
              </div>
            {/if}
            {#if turn.user.attachments?.length}
              <AttachmentPills label="Message attachments" items={turn.user.attachments.map((file) => ({
                key: file.id, name: file.name, href: chatAttachmentDownload(sessions.activeId, file.id),
              }))} />
            {/if}
          </article>
        {/if}
        {#if turn.key === PENDING_TURN_KEY}
          <!-- Nothing else to render for it yet: the live bubble below is its answer-in-progress. -->
        {:else}
        {#if turn.groups.length}
          <!-- One pill per delegation (from the root's delegate_agent
               intents — legacy sessions too); the slideout shows the
               agent's calls and report. -->
          <div class="delegation-pills" aria-label="Delegations">
            {#each turn.groups as g (g.callId)}
              <button
                type="button"
                class="delegation-pill"
                title={g.task || `Delegated to ${g.agent}`}
                aria-haspopup="dialog"
                aria-expanded={openDelegation?.callId === g.callId}
                onclick={(e) => showDelegation(turn.key, g, e.currentTarget)}
              ><Users size={13} aria-hidden="true" /> {g.agent}{#if timeline.queuedDelegations[g.callId]} <span>Queued</span>{:else if !g.done}<span class="pill-live" aria-label="working"></span>{/if}</button>
            {/each}
          </div>
        {/if}
        {#each turn.answers as m, ai (m.id)}
          {@const isFinal = isResearch && !sessions.active?.agent && ai === turn.answers.length - 1}
          {@const isPartial = rootTelemetry?.phase === 'partial' && turn.key === turns[turns.length - 1]?.key}
          <article data-message-id={m.id} tabindex="-1" class="bubble assistant" class:agent-reply={!!sessions.active?.agent} class:final-answer={isFinal} aria-label={isFinal ? (isPartial ? 'Partial answer' : 'Final answer') : 'Assistant message'}>
            {#if sessions.active?.agent}
              {@const speaker = m.agent && m.agent !== 'root' ? m.agent : sessions.active.agent}
              {@const label = roster?.byName(speaker)?.display_name || speaker}
              <div class="reply-mark"><AgentMark {label} /><strong>{label}</strong>{#if !runLive && sessions.active?.status==='completed'}<span class="reply-completed"><CheckCircle2 size={13}/> Completed</span>{/if}</div>
            {/if}
            {#if isPartial}<p class="answer-meta">Partial answer</p>{/if}
            {#if m.reasoning}
              <details class="thinking" class:answer-thinking={isFinal}>
                <!-- The count is what the provider reported as thinking tokens; absent when it does not say. -->
                <summary><Brain size={13} aria-hidden="true" /> Thinking{#if m.reasoning_tokens}&nbsp;· {fmtTokens(m.reasoning_tokens)} tokens{/if}</summary>
                <p class="muted">{m.reasoning}</p>
              </details>
            {/if}
            <div class="prose" use:codeCopy>{@html renderMarkdown(m.content ?? '')}</div>
            {#if m.surface}
              {@const reviewer = turn.groups.find((group) => group.executionId === m.surface?.review_execution_id)}
              {#await import('../../shared/ui/surface/ResultCard.svelte') then { default: ResultCard }}
                <div class="result-frame"><ResultCard surface={m.surface} hideSources onreview={reviewer ? (target) => showDelegation(turn.key, reviewer, target) : undefined} />
                <ResultActions surface={m.surface} sessionId={sessions.activeId} messageId={m.id} ward={sessions.active?.ward} /></div>
              {:catch}
                <p class="muted">The result card could not be displayed.</p>
              {/await}
            {/if}
            {#if artifactCatalog.enabled}
              {#each artifactCatalog.items.filter(a=>a.session_id===sessions.activeId&&a.published&&m.content?.includes('/a/'+a.id)) as artifact(artifact.id)}<ArtifactCard {artifact} compact/>{/each}
            {/if}
            {#if m.content?.trim()}
              <div class="reply-actions"><CopyMessage text={m.content} /><ReadAloud sessionId={sessions.activeId} messageId={m.id} onsettings={onspeechsettings} /></div>
            {/if}
          </article>
        {/each}
        {#if oncreateAgent && !isResearch && !runLive && turn === turns.at(-1) && turn.answers.length && turn.user?.content?.trim()}
          {@const purpose = turn.user.content.trim()}
          <div class="reuse-task"><Bot size={17} aria-hidden="true" /><div><strong>Do this kind of work often?</strong><p class="muted caption">Create a reusable agent with instructions and a workspace.</p></div><button class="studio-btn" type="button" onclick={() => oncreateAgent?.(purpose)}>Create an agent</button></div>
        {/if}
        {#if (onviewwork && (turn.groups.length || turn.rows.some(row => row.role === 'tool' || row.tool_calls) || skillRowCount(turn.user))) || (onscheduleTask && activeAgent && agentChat && !runLive && sessions.active?.status === 'completed' && turn === turns.at(-1) && turn.answers.length && turn.user?.content?.trim())}
        <div class="turn-footer">
        {#if onviewwork && (turn.groups.length || turn.rows.some((row) => row.role === 'tool' || row.tool_calls) || skillRowCount(turn.user))}
          <button class="view-work" type="button" aria-label="View log" onclick={(event) => onviewwork?.(turn.key, event.currentTarget)}><CheckCircle2 size={13} aria-hidden="true" /> {turn.rows.filter(row => row.role === 'tool').length + skillRowCount(turn.user)}{runLive ? ' tool steps' : ' steps completed'}{turn.groups.length ? ` · ${turn.groups.length} delegations` : ''} <span class="sr-only">View log</span> <ChevronRight size={14} aria-hidden="true" /></button>
        {/if}
        {#if onscheduleTask && activeAgent && agentChat && !runLive && sessions.active?.status === 'completed' && turn === turns.at(-1) && turn.answers.length && turn.user?.content?.trim()}
          {@const goal = turn.user.content.trim()}
          <button class="schedule-reuse" type="button" onclick={() => onscheduleTask?.(goal, activeAgent!.name, rootTelemetry?.model || chatModelPreference)}><RefreshCw size={13} /> Schedule this task</button>
        {/if}
        </div>
        {/if}
        {/if}
      {/each}
    {/if}
      {#if preview || (streaming && sessions.activeId === sendSessionId && (reasoning !== '' || content !== ''))}
        <article class="bubble assistant streaming" aria-label="Assistant is responding" aria-busy="true">
          {#if !preview && reasoning !== ''}
            <details class="thinking" bind:open={thinkingOpen}>
              <summary><Brain size={13} aria-hidden="true" /> Thinking</summary>
              <p class="muted">{reasoning}</p>
            </details>
          {/if}
          {#if preview || content !== ''}
            <div class="stream-text">{@html renderMarkdown(preview || content)}</div>
          {:else}
            <span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
          {/if}
        </article>
      {:else if isResearch && runLive}
        <!-- The thread is the stage. ONE live card under the user's message:
             the agent's narration and tool calls as they happen (the same
             frames the Work panel shows), with a single breathing dot as
             the heartbeat. No spinner in the header, no dots here too:
             one calm signal, where the reader is looking. Before the first
             frame lands the card says what is happening right now. -->
        <article class="bubble assistant working" class:planned={!!livePlan} aria-label="Assistant is working">
          {#if livePlan}<GoalChecklist plan={livePlan} />{/if}
          {#if liveActivity.lines.length || liveActivity.tools.length}
            <!-- Narration or tool calls: show them (execution id or not —
                 older streams carry none; the lines are still the work). -->
            <LiveNarration activity={liveActivity} agentLabel={liveAgentLabel} compact />
          {:else if liveActivity.executionId}
            <!-- Frames are flowing (the engine's own lines) but nothing
                 narrated yet: a long first model call. Say the truth. -->
            <div class="working-line">
              <span class="pulse" aria-hidden="true"></span>
              <span>Thinking…</span>
            </div>
          {:else}
            <div class="working-line">
              <span class="pulse" aria-hidden="true"></span>
              <span>Reading your question — planning the research…</span>
            </div>
          {/if}
          <span class="sr-only" role="status">Working on your message…</span>
        </article>
      {:else if !isResearch && sending && sessions.activeId === sendSessionId}
        <article class="bubble assistant working" aria-label="Assistant is working" aria-busy="true">
          {#if activeDollarAgent && (liveActivity.lines.length || liveActivity.tools.length)}
            <LiveNarration activity={liveActivity} agentLabel={`$${activeDollarAgent}`} compact />
          {:else if activeDollarAgent}
            <div class="working-line">
              <span class="pulse" aria-hidden="true"></span>
              <span>Running ${activeDollarAgent}…</span>
            </div>
          {:else}
            <span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
          {/if}
          <span class="sr-only" role="status">Working on your message…</span>
        </article>
      {/if}
  </div>
  {#if openGroup}
    <DelegationSlideout group={openGroup} executions={sessions.executions} telemetry={openGroup.executionId ? timeline.executionTelemetry[openGroup.executionId] : undefined} onclose={closeDelegation} />
  {/if}
  <div class="composer-region" onfocusout={event => { if(commandOpen && event.relatedTarget instanceof Node && !event.currentTarget.contains(event.relatedTarget)) dismissCommands(); }}>
    {#if queuedSteering.length}
      <section class="queued-instructions" aria-label="Queued instructions">
        {#each queuedSteering as instruction (instruction.id)}
          <div class="queued-instruction"><div><strong>Queued instruction</strong><p>{instruction.text || 'Attached files'}</p></div>
            {#if !instruction.hasAttachments}<div class="queue-actions"><button type="button" disabled={!!queueAction} onclick={() => void removeQueued(instruction)}>Remove</button><button type="button" class="studio-btn" disabled={!!queueAction || !!draft.trim() || !!uploads?.files.length} onclick={() => void removeQueued(instruction, true)}>Send now</button></div>{:else}<small>Waiting for the next model call</small>{/if}
          </div>
        {/each}
      </section>
    {/if}
    {#if draftWarning}<div class="draft-warning" role="status"><span>{draftWarning}</span><button type="button" class="studio-btn" disabled={!!queueAction || recoveringSend} onclick={() => void settleDraft(true)}>Keep my draft</button><button type="button" class="studio-btn" disabled={!!queueAction || recoveringSend} onclick={() => void settleDraft(false)}>Use saved draft</button></div>{/if}
    {#if queueNotice}<p class="muted small" role="status">{queueNotice}</p>{/if}
    {#if steeringToReview.length}
      <details class="steering-recovery">
        <summary>Review {steeringToReview.length} instruction{steeringToReview.length === 1 ? '' : 's'} with unconfirmed delivery</summary>
        <!-- svelte-ignore a11y_no_noninteractive_tabindex: the scroll region needs keyboard scrolling -->
        <div class="steering-list" role="region" aria-label="Instructions with unconfirmed delivery" tabindex="0">
        <ul>
          {#each steeringToReview as instruction (instruction.id)}
            <li>
              <strong>{instruction.status === 'undelivered' ? 'Not delivered' : 'Delivery not confirmed'}</strong>
              <p>{instruction.text || 'Attached files'}</p>
              {#if instruction.hasAttachments && instruction.status !== 'undelivered'}
                <button type="button" onclick={() => void recoverSteering(instruction)}>Check delivery</button>
              {:else}
                <button type="button" onclick={() => void recoverSteering(instruction)}>Add to message</button>
              {/if}
            </li>
          {/each}
        </ul>
        </div>
      </details>
    {/if}
    <!-- Continue bar (research sessions near budget) -->
    {#if isResearch && budgetRemaining !== null && budgetRemaining <= 2}
      <div class="continue-bar" role="alert">
        <span>Budget: {budgetRemaining} steps remaining</span>
        <button type="button" class="continue-btn" onclick={() => void extend()}>
          <RefreshCw size={13} aria-hidden="true" /> Continue +25
        </button>
      </div>
    {/if}
    {#if commandOpen}
      <ComposerSuggestions id="composer-commands" title={commandTitle} items={commandItems} selected={commandIndex} onpick={key=>void pickCommand(key)} status={commandStatus} note={commandNote} onclose={dismissCommands}/>
    {:else if commandError}
      <div class="chat-banner" role="alert">{commandError}</div>
    {/if}
    {#if (needsModel || agentNeedsSetup) && onmodelsetup}
      <div class="model-setup">
        {#if modelStatus === 'loading'}
          <span role="status">Loading models…</span>
        {:else if modelStatus === 'failed'}
          <span role="status">Could not load models.</span>
          <button class="studio-btn" type="button" onclick={onmodelsetup}>Retry</button>
        {:else if modelStatus === 'empty'}
          <span role="status">Connect an AI model to start chatting.</span>
          <button class="studio-btn primary" type="button" onclick={onmodelsetup}>Connect model</button>
        {:else}
          <button class="studio-btn" type="button" onclick={onmodelsetup}>Choose a model</button>
        {/if}
      </div>
    {/if}
    {#if modelPreferenceStatus !== 'ready' && draft.trim() && !needsModel && !sessions.isRunning(sessions.activeId)}
      <div class="model-setup" role="status">{modelPreferenceStatus === 'loading' ? 'Loading saved model preferences…' : 'Saved model preferences unavailable.'}</div>
    {/if}
    {#if uploads?.files.length}
      <div class="draft-files">
        <AttachmentPills label="Draft attachments" items={uploads.files.map((file) => ({
          key: file.key, name: file.name, failed: !!file.error || (!file.source && !file.staged),
          detail: file.error || (file.uploading ? 'Uploading…' : !file.source && !file.staged ? 'Select again' : undefined),
        }))} remove={attachmentBusy || uploads.attempted ? undefined : (key) => removeDraftFile(sessions.activeId, key)} />
        {#if uploads.phase === 'uploading'}<button class="studio-btn" type="button" onclick={() => stopAttachmentUpload(sessions.activeId)}>Cancel upload</button>{/if}
      </div>
    {/if}
    {#if uploads?.error}<p class="attachment-error" role="status">{uploads.error}</p>{/if}
    {#if (composerActivity.active || currentControl?.settling) && mode !== 'monitor' && mode !== 'pocket'}
      <ComposerRunStatus lap={motionLap} paused={animationPaused} ontoggle={toggleComposerAnimation} />
    {/if}
    <form class="composer" onsubmit={(e) => { e.preventDefault(); void send(); }}>
      {#if mode==='pocket'}<img class="pocket-mark" src="/icon-192.png" alt="" />{/if}
      {#if mode==='monitor'}
        <section class="monitor-card" aria-label="Run monitor">
          <div class="monitor-agent"><AgentMark label={activeAgent?.display_name || activeAgent?.name || brand.name} /><div><strong>{activeAgent?.display_name || activeAgent?.name || brand.name}</strong>{#if composerActivity.active || currentControl?.settling}<ComposerRunStatus lap={motionLap} paused={animationPaused} ontoggle={toggleComposerAnimation} below />{:else}<small>{runLive ? 'Working in the background' : sessions.active?.status === 'completed' ? 'Completed · result ready' : sessions.active?.status || 'Ready'}</small>{/if}</div></div>
          <div class="monitor-progress"><span>{livePlan?.steps.find(step=>step.status==='running')?.task || (runLive ? liveActivity.lines.at(-1)?.text || 'Working on your message' : 'Open conversation')}</span>{#if runLive && livePlan}<span>{Math.round(livePlan.steps.filter(step=>step.status==='completed').length/livePlan.steps.length*100)}%</span>{/if}</div>
          {#if runLive && livePlan}<progress value={livePlan.steps.filter(step=>step.status==='completed').length} max={livePlan.steps.length} aria-label="Plan completion"></progress>{:else if runLive}<progress aria-label="Run in progress"></progress>{/if}
        </section>
      {/if}
      <input type="file" multiple hidden bind:this={attachmentPicker} onchange={(event) => {
        addFiles([...(event.currentTarget.files ?? [])]);
        event.currentTarget.value = '';
      }} />
      <button class="icon-button attach-files" type="button" aria-label="Attach files"
        title={fileLimits ? `Attach files · ${sizeLabel(fileLimits.max_file_bytes)} per file · ${sizeLabel(fileLimits.max_message_bytes)} total` : 'Attach files'}
        disabled={sending || !!queueAction || recoveringSend || attachmentBusy || uploads?.attempted}
        onclick={() => { void refreshAttachmentLimits().catch(() => undefined); attachmentPicker.click(); }}>
        <Paperclip size={18} aria-hidden="true" /><span class="attach-label">Attach</span>
      </button>
      {#if pickedSkill}<PickedSkillChip skill={pickedSkill} onRemove={removePick} />{/if}
      {#if pickBlock}<div class="draft-warning" role="status"><span>{pickBlock}</span></div>{/if}
      <label class="sr-only" for="composer-input">{activeAgent ? `Message $${activeAgent.name}` : isResearch ? 'Research question' : `Message ${brand.name}`}</label>
      <!-- The ARIA combobox is the textarea itself (WAI-ARIA 1.2: role=combobox
           on the input permits aria-expanded/controls/activedescendant), so
           the Send and Stop buttons stay OUTSIDE the widget and the widget
           keeps its accessible name. Only present while the listbox is open:
           a plain textbox otherwise. -->
      <textarea
        id="composer-input"
        bind:this={composerEl}
        bind:value={draft}
        oninput={() => { editRevision++; if (pickBlock) pickBlock = ''; }}
        readonly={attachmentBusy || uploads?.attempted || !!queueAction || recoveringSend}
        onkeydown={onkeydown}
        placeholder={confirmedRun ? sessionPlaceholder : mode==='pocket' ? `Ask ${brand.name} anything…` : sessions.messages.length ? 'Ask a follow-up…' : activeAgent ? `Message $${activeAgent.name}…` : sessionPlaceholder}
        role={commandOpen ? 'combobox' : undefined}
        aria-autocomplete={commandOpen ? 'list' : undefined}
        aria-expanded={commandOpen ? 'true' : undefined}
        aria-controls={commandOpen ? 'composer-commands' : undefined}
        aria-haspopup={commandOpen ? 'listbox' : undefined}
        aria-activedescendant={commandOpen && commandItems[commandIndex] ? `composer-commands-${commandItems[commandIndex].key}` : undefined}
        aria-label={activeAgent ? `Message $${activeAgent.name}` : isResearch ? 'Research question' : `Message ${brand.name}`}
        autocomplete="off"
        rows="1"></textarea>
      {#if composerVisible}
        <div class="composer-tools">
          {#if !draft.trim() && roster?.list.length}<button class="composer-tool" type="button" disabled={!!queueAction || recoveringSend} aria-label="Agent" onclick={chooseAgent}><Bot size={14} /><span class="tool-label">Agent</span></button>{/if}
          <button class="composer-tool" type="button" disabled={!!queueAction || recoveringSend} aria-label="Skill" aria-expanded={skillOpen} onclick={openSkills}><BookOpen size={14} /><span class="tool-label">Skill</span></button>

        </div>
      {/if}
      {#if composerVisible && composerModel}
        <div class="composer-model">{@render composerModel()}</div>
        {#key sessions.activeId}<ContextWindow {sessions} active={sending || sessions.isRunning(sessions.activeId)} selectedModel={modelOverride ?? (activeAgent?.model || fallbackModel || "")} />{/key}
      {/if}
      {#if composerActivity.active || currentControl?.settling}
        {#key composerActivity.lap}
          <ComposerRunBorder lap={motionLap} paused={animationPaused} onmotionsuppressed={composerActivity.suppressMotion} />
        {/key}
      {/if}
      {#snippet sendAction(update: boolean)}
        <button type="submit" class="send" class:update disabled={update ? !canUpdate : !canSend}
          aria-label={update ? 'Send update' : 'Send message'} title={update ? 'Send update' : 'Send message'}><SendHorizontal size={18} aria-hidden="true" /></button>
      {/snippet}
      {#key sessions.activeId}
        <StopRun sessionId={sessions.activeId} timeline={sessions.timeline}
          starting={composerActivity.active} {canUpdate} {sendAction}
          oncontrol={(id, runId, stopping, verified, settling) => runControl = {id, runId, stopping, verified, settling}}
          sending={(sending && sessions.activeId === sendSessionId) || uploads?.phase === 'sending'}
          onactivity={(id, active) => engineActivity = { id, active }}
          onsnapshot={composerActivity.observe}
          onnotice={(message) => announced = message}
          onstopfocus={focusComposer} />
      {/key}
      {#if mode==='pocket'}<button type="button" class="pocket-expand" aria-label="Open Focus" onclick={()=>onmode?.('focus')}><ChevronRight size={18}/></button>{/if}
      {#if mode==='monitor'}<button type="button" class="monitor-expand" onclick={()=>onmode?.('workbench')}>Open workspace <ChevronRight size={14}/></button>{/if}
    </form>
  </div>

</div>
<style>
  .steer-banner { background: var(--ds-color-accent-soft); }
  .steer-banner em { color: var(--ds-color-muted); font-style: normal; }
  .chat-region { position: relative; background: var(--ds-color-background); display: grid; grid-template-columns: minmax(0, 1fr); grid-template-rows: auto minmax(0, 1fr) auto auto; min-height: 0; height: 100%; }
  .file-drop-hint { position: absolute; inset: var(--ds-space-2); z-index: 4; display: grid; place-items: center; pointer-events: none; border: 2px dashed var(--ds-color-accent); border-radius: var(--ds-radius-control); background: var(--ds-color-accent-soft); color: var(--ds-color-text); }
  .draft-files { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-2); }
  .attach-files { align-self: flex-end; color: var(--ds-color-muted); }
  .attachment-error { color: var(--ds-color-danger-text); overflow-wrap: anywhere; }
  .chat-region.research { --accent: var(--ds-color-accent); }
  /* min-height: 0 lets the 1fr transcript row shrink below its content so IT
     scrolls (not the page): the composer region no longer clips its overflow
     (the $ popover must escape it), so the row must constrain itself. */
  .chat-notices { grid-row: 1; overflow-wrap: anywhere; }
  .transcript { grid-row: 2; min-height: 0; overflow-y: auto; overflow-wrap: anywhere; padding-block: var(--ds-space-6); padding-inline: var(--chat-leading-inset) var(--chat-trailing-inset); display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--ds-space-4); align-content: start; }
  .transcript.centered-empty {
    display: flex; flex-direction: column; padding-inline: var(--ds-space-4);
  }
  .centered-empty .chat-empty { margin: auto; min-height: 0; }
  .quick-welcome { align-content: center; }
  .quick-welcome h3 { font-size: var(--ds-font-page); font-weight: var(--ds-weight-heading); }
  .welcome-mark { display: grid; place-items: center; width: 52px; height: 52px; border-radius: var(--ds-radius-control); background: var(--ds-color-accent-soft); color: var(--ds-color-accent-text); margin-bottom: var(--ds-space-2); }
  .centered-empty h3 { max-inline-size: 36ch; text-wrap: balance; }
  .chat-empty { display: grid; gap: .5rem; justify-items: center; align-content: center; min-height: 50%; text-align: center; }
  .chat-empty h3 { margin: 0; }
  .reuse-task { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-3); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); padding: var(--ds-space-3); font-size: var(--ds-font-nav); }
  .reuse-task > div { flex: 1; min-width: 0; }
  .welcome-examples { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--ds-space-2); width: min(100%, var(--ds-measure-chat)); margin-top: var(--ds-space-3); }
  .welcome-examples button { display: grid; align-content: start; text-align: start; gap: var(--ds-space-1); padding: var(--ds-space-3); border: 1px solid var(--ds-color-border); border-radius: var(--ds-radius-control); background: var(--ds-color-surface); font-size: var(--ds-font-nav); }
  .welcome-examples button:hover { border-color: var(--ds-color-accent-text); }
  .welcome-examples span { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  @media (max-width: 600px) { .welcome-examples { grid-template-columns: 1fr; } }

  .chat-banner { margin: .5rem 1rem; padding: .6rem 1rem; border-radius: 8px; border: 1px solid var(--ds-color-danger); background: var(--ds-color-danger-soft); }
  .bubble { max-width: min(var(--ds-measure-chat), 92%); padding: .65rem .95rem; border-radius: 10px; font-size: var(--ds-font-chat); line-height: var(--ds-line-chat); overflow-wrap: break-word; }
  .prose :global(.code-copy-btn) { position: absolute; top: 6px; right: 6px; font-size: var(--ds-font-caption); padding: 2px 8px; border-radius: 4px; border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); color: var(--ds-color-muted); cursor: pointer; }
  .prose :global(.code-copy-btn:hover) { color: var(--ds-color-text); background: var(--ds-color-hover); }
  .bubble.user { display: grid; gap: var(--ds-space-2); }
  .user-message-line { display: flex; align-items: start; gap: var(--ds-space-2); }
  .user-text { min-inline-size: 0; white-space: pre-wrap; }
  .reply-actions { display: flex; margin-block-start: var(--ds-space-1); }
  /* The optimistic user turn: the real bubble, slightly settled, until the
     durable row replaces it (no motion of its own — the pending answer
     bubble below carries the live signal). */
  .bubble.user.pending-turn { opacity: 0.85; }
  /* The live card: the agent's activity under the user's message. Quiet
     chrome (the answer bubble's border, no fill) so the content — the
     narration and the tool calls — is what moves. */
  .bubble.assistant.working {
    /* A reply in progress, not a panel: shrink to its content like the
       answer bubble beside it, and stay narrower than the thread. */
    max-width: min(40rem, 100%);
    width: fit-content; align-self: flex-start;
  }
  .bubble.assistant.working.planned { width: 100%; max-width: 100%; }
  .working-line { display: flex; align-items: center; gap: .5rem; color: var(--ds-color-muted); font-size: var(--ds-font-control); }
  /* Static running marker (WCAG 2.2.2): no infinite breathe animation. */
  .pulse { width: .45rem; height: .45rem; border-radius: 50%; background: var(--ds-color-success); flex: none; }
  /* Rendered markdown inside assistant bubbles */
  /* Delegation pills: one per delegation, clickable, opening the slideout. */
  .delegation-pills { display: flex; flex-wrap: wrap; gap: .4rem; align-self: flex-start; }
  .delegation-pill { display: inline-flex; align-items: center; gap: .35rem; padding: .2rem .65rem .2rem .5rem; border-radius: 999px; border: 1px solid color-mix(in oklab, var(--ds-color-accent) 55%, transparent); background: color-mix(in oklab, var(--ds-color-accent) 10%, var(--ds-color-surface)); color: var(--ds-color-text); font-size: var(--ds-font-nav); font-weight: 600; cursor: pointer; }
  .delegation-pill:hover { background: color-mix(in oklab, var(--ds-color-accent) 22%, var(--ds-color-surface)); }
  .delegation-pill[aria-expanded='true'] { border-color: var(--ds-color-accent); }
  .delegation-pill .pill-live { width: 6px; height: 6px; border-radius: 50%; background: var(--ds-color-success); }
  .answer-meta { font-size: var(--ds-font-caption); color: var(--ds-color-muted); font-weight: 600; }
  .view-work { justify-self: start; display: inline-flex; gap: var(--ds-space-1); align-items: center; padding: var(--ds-space-1) 0; color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  .view-work:hover { color: var(--ds-color-text); text-decoration: underline; }
  .bubble.assistant :global(> :first-child), .bubble.assistant .stream-text :global(> :first-child) { margin-top: 0; }
  .bubble.assistant :global(> :last-child), .bubble.assistant .stream-text :global(> :last-child) { margin-bottom: 0; }
  .bubble.assistant .prose :global(p), .bubble.assistant .stream-text :global(p) { margin: .45rem 0; }
  .bubble.assistant .prose :global(h1), .bubble.assistant .prose :global(h2), .bubble.assistant .prose :global(h3), .bubble.assistant .prose :global(h4) { margin: .9rem 0 .35rem; font-weight: 600; line-height: 1.3; }
  .bubble.assistant .prose :global(h1) { font-size: 1.15rem; }
  .bubble.assistant .prose :global(h2) { font-size: 1.05rem; }
  .bubble.assistant .prose :global(h3), .bubble.assistant .prose :global(h4) { font-size: .95rem; }
  .bubble.assistant :global(ul), .bubble.assistant :global(ol) { margin: .4rem 0; padding-left: 1.3rem; }
  .bubble.assistant :global(ul) { list-style: disc; }
  .bubble.assistant :global(ol) { list-style: decimal; }
  .bubble.assistant :global(li) { margin: .15rem 0; }
  .bubble.assistant :global(li > p) { margin: .1rem 0; }
  .bubble.assistant :global(blockquote) { margin: .5rem 0; padding: .2rem .8rem; border-left: 3px solid var(--ds-color-border); color: var(--ds-color-muted); }
  /* Code: inline spans and fenced blocks, both from the token (one <pre> rule).
     The Copy button (code-copy.ts) is positioned against the block. */
  .bubble.assistant :global(code) { font-family: var(--ds-font-mono); font-size: .82em; padding: .1rem .3rem; border-radius: 4px; background: var(--ds-color-field); }
  .bubble.assistant :global(pre) { position: relative; margin: .5rem 0; padding: .75rem 1rem; border-radius: 8px; background: var(--ds-color-field); border: 1px solid var(--ds-color-border-subtle); overflow-x: auto; font-family: var(--ds-font-mono); font-size: var(--ds-font-nav); }
  .bubble.assistant :global(pre code) { padding: 0; background: none; font-size: var(--ds-font-nav); }
  .bubble.assistant :global(a) { color: var(--ds-color-accent-text); text-decoration: underline; text-underline-offset: 2px; }
  .bubble.assistant :global(a[href^="http"])::after { content: ' ↗'; font-size: .75em; text-decoration: none; }
  .bubble.assistant .prose :global(table) { border-collapse: collapse; margin: .5rem 0; font-size: .86em; display: block; overflow-x: auto; }
  .bubble.assistant .prose :global(th), .bubble.assistant .prose :global(td) { border: 1px solid var(--ds-color-border); padding: .25rem .55rem; text-align: left; }
  .bubble.assistant .prose :global(th) { background: var(--ds-color-hover); font-weight: 600; }
  .bubble.assistant :global(hr) { border: none; border-top: 1px solid var(--ds-color-border); margin: .8rem 0; }
  .stream-text { white-space: normal; }
  .bubble.user { justify-self: end; background: var(--ds-color-hover); color: var(--ds-color-text); border-radius: var(--ds-radius-control); }
  .bubble.assistant { justify-self: stretch; max-width: none; padding: var(--ds-space-1) 0; background: transparent; border: 0; }
  .reply-mark { display: flex; align-items: center; gap: var(--ds-space-2); margin-block-end: var(--ds-space-2); font-size: var(--ds-font-nav); }
  .reply-mark :global(.agent-mark) { width: 24px; height: 24px; font-size: var(--ds-font-caption); }
  .bubble.streaming { min-height: 2.5rem; display: grid; align-content: center; }
  .thinking { margin-bottom: .5rem; font-size: var(--ds-font-nav); color: var(--ds-color-muted); }
  .thinking summary { cursor: pointer; display: inline-flex; gap: .35rem; align-items: center; list-style: none; }
  /* anywhere, not the bubble's break-word: in WebKitGTK an unbroken run in the
     reasoning (a URL, a hash) made the right-aligned user bubbles fly 5000px
     right and the transcript scroll sideways; anywhere counts the run in
     the intrinsic width. */
  .thinking p { margin: .3rem 0 0; padding: .4rem .6rem; border-left: 2px solid var(--ds-color-border); font-size: var(--ds-font-nav); overflow-wrap: anywhere; min-width: 0; }
  .stream-text { white-space: pre-wrap; }
  /* The working dots are STATIC (WCAG 2.2.2, workspace-panels): a run can
   * last minutes; the status is announced by the live regions instead. */
  .dots { display: inline-flex; gap: 4px; }
  .dots i { width: 6px; height: 6px; border-radius: 50%; background: var(--ds-color-muted); }
  .thinking summary { cursor: pointer; display: inline-flex; gap: .35rem; align-items: center; list-style: none; }

  /* Run details: compact chip + (i) popover (fed by session state) */
  .analysis-chip-row { display: flex; justify-self: start; max-width: min(48rem, 90%); }
  .analysis-chip { position: relative; display: inline-flex; align-items: center; gap: .4rem; padding: .3rem .4rem .3rem .65rem; border-radius: 999px; color: var(--ds-color-muted); font-size: var(--ds-font-caption); }

  .analysis-chip .chip-intent { max-width: 22rem; overflow: hidden; white-space: nowrap; text-overflow: ellipsis; font-weight: 500; }

  .analysis-chip .info-btn { display: grid; place-items: center; width: 1.5rem; height: 1.5rem; border-radius: 50%; border: 1px solid currentColor; background: transparent; color: inherit; cursor: pointer; }
  .analysis-chip .info-btn:disabled { opacity: .4; cursor: not-allowed; }
  .analysis-chip .info-btn:hover:not(:disabled), .analysis-chip .info-btn[aria-expanded="true"] { background: var(--ds-color-accent); color: var(--ds-color-on-accent); }
  .analysis-popover-wrap { position: relative; display: flex; justify-self: start; width: min(48rem, 90%); }
  .analysis-popover { width: 100%; max-height: min(70vh, 40rem); overflow: auto; border: 1px solid var(--accent, var(--ds-color-accent)); border-radius: 12px; padding: .7rem 1rem; display: grid; gap: .5rem; background: var(--ds-color-surface); box-shadow: var(--ds-shadow-popover); outline: none; }
  .analysis-popover .analysis-section { display: grid; gap: .25rem; }
  .analysis-popover .analysis-section h3 { margin: 0; font-size: var(--ds-font-caption); text-transform: uppercase; letter-spacing: .04em; color: var(--ds-color-muted); }
  .analysis-popover .analysis-list { margin: 0; padding-left: 1.1rem; font-size: var(--ds-font-nav); display: grid; gap: .15rem; }
  .analysis-popover .analysis-prose { margin: 0; font-size: var(--ds-font-nav); line-height: 1.45; }

  .analysis-head h2 { font: inherit; font-weight: 700; margin: 0; }
  .analysis-popover .pop-close { margin-left: auto; }
  .analysis-popover .analysis-facts { display: grid; grid-template-columns: max-content 1fr; gap: .25rem 1rem; margin: 0; font-size: var(--ds-font-nav); }
  .analysis-popover .analysis-facts div { display: contents; }
  .analysis-popover .analysis-facts dt { color: var(--ds-color-muted); font-size: var(--ds-font-caption); text-transform: uppercase; letter-spacing: .04em; }
  .analysis-popover .analysis-facts dd { margin: 0; }

  /* Delegation tree */
  /* The live work stream */
  .composer-region { grid-row: 3; position: relative; padding-block: var(--ds-space-2) var(--ds-space-4); padding-inline: var(--chat-leading-inset) var(--chat-trailing-inset); display: grid; gap: .4rem; min-width: 0; max-width: 100%; overflow: visible; }
  .steering-recovery { color: var(--ds-color-text); font-size: .875rem; min-width: 0; }
  .steering-recovery summary { cursor: pointer; padding-block: .3rem; }
  .steering-list { max-height: min(25vh, 15rem); overflow-y: auto; overscroll-behavior: contain; }
  .steering-recovery ul { padding-inline-start: 1.25rem; }
  .steering-recovery li { margin-block: .6rem; }
  .steering-recovery p { white-space: pre-wrap; overflow-wrap: anywhere; margin-block: .3rem; }
  .steering-recovery button { min-height: 2.25rem; padding: .3rem .65rem; border: 1px solid var(--ds-color-border); border-radius: .4rem; background: var(--ds-color-field); color: var(--ds-color-text); cursor: pointer; }
  .continue-bar { display: flex; align-items: center; justify-content: space-between; padding: .4rem .7rem; border-radius: 8px; border: 1px solid var(--ds-color-danger); font-size: var(--ds-font-nav); }
  .draft-warning { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-caption); color: var(--ds-color-warning-text); }
  .queued-instructions { border: 1px solid var(--ds-color-border); border-bottom: 0; border-radius: var(--ds-radius-control) var(--ds-radius-control) 0 0; background: var(--ds-color-work-surface); padding: var(--ds-space-2) var(--ds-space-3); }
  .queued-instruction { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: var(--ds-space-1); font-size: var(--ds-font-nav); }
  .queued-instruction > div:first-child { min-width: 0; flex: 1; }
  .queue-actions { display: flex; align-items: center; gap: var(--ds-space-2); font-size: var(--ds-font-caption); }
  .queue-actions button { min-height: var(--ds-control-compact); }
  .queued-instruction strong { color: var(--ds-color-accent-text); font-size: var(--ds-font-caption); }
  .queued-instruction p { margin: 0; overflow-wrap: anywhere; }
  .queued-instruction small { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  .composer-tools { position: relative; flex: 1; min-width: 0; display: flex; align-items: center; gap: var(--ds-space-1); }
  .composer-tool { display: inline-flex; align-items: center; gap: var(--ds-space-1); color: var(--ds-color-muted); font-size: var(--ds-font-caption); min-height: var(--ds-control-compact); padding-inline: var(--ds-space-2); border-radius: var(--ds-radius-control); }
  .composer-model { flex: 0 1 auto; min-width: 0; max-width: 40%; }
  .composer-tool:hover { background: var(--ds-color-hover); }
  .continue-btn { display: inline-flex; align-items: center; gap: .3rem; padding: .25rem .7rem; border-radius: 6px; border: 1px solid var(--ds-color-border); background: var(--ds-color-surface); color: inherit; font-size: var(--ds-font-nav); cursor: pointer; }
  .continue-btn:hover { background: var(--ds-color-hover); }
  .composer { position: relative; display: flex; flex-wrap: wrap; align-items: center; gap: .5rem; padding: .5rem; border-radius: var(--ds-radius-control); min-height: 56px; border: 1px solid var(--ds-color-composer-border); background: var(--ds-color-field); min-width: 0; max-width: 100%; box-sizing: border-box; }
  .composer:has(textarea:focus-visible) { outline: var(--ds-focus-width) solid var(--ds-color-focus); outline-offset: 1px; }
  .composer textarea { order: -1; flex: 1 0 100%; min-width: 0; resize: none; border: none; background: transparent; color: inherit; font: inherit; padding: .3rem 0; outline: none; max-height: 10rem; }
  .attach-files { width: auto; gap: var(--ds-space-1); padding-inline: var(--ds-space-1); }
  .attach-label { font-size: var(--ds-font-caption); color: var(--ds-color-muted); }
  @media (max-width: 450px) { .attach-label { display: none; } .composer-tool { padding-inline: var(--ds-space-1); } .composer { gap: var(--ds-space-1); } .composer-model { max-width: 36%; } }
  .composer textarea::placeholder { color: var(--ds-color-muted); }
  .send { display: grid; place-items: center; width: 2.2rem; height: 2.2rem; border-radius: 10px; border: none; background: var(--ds-color-accent); color: var(--ds-color-on-accent); cursor: pointer; }
  .send:disabled { opacity: .4; cursor: not-allowed; }
  .model-setup { display: flex; align-items: center; flex-wrap: wrap; gap: var(--ds-space-2); font-size: var(--ds-font-nav); color: var(--ds-color-muted); }
  .transcript { padding-block:22px;gap:14px; }
  .bubble.user { max-width:88%;padding:12px 15px;border-radius:12px 12px 3px 12px;background:var(--ds-color-bubble);font-size:calc(13px * var(--ds-type-scale));line-height:1.5; }
  .bubble.assistant { padding:0;font-size:calc(14px * var(--ds-type-scale));line-height:1.65; }
  .reply-mark { gap:8px;margin-block-end:14px;font-size:calc(12px * var(--ds-type-scale)); }
  .reply-mark :global(.agent-mark){width:29px;height:29px;border-radius:8px;}
  .reply-completed{margin-left:auto;display:flex;gap:5px;align-items:center;color:var(--ds-color-success-text);font-size:calc(11px * var(--ds-type-scale));}
  .bubble.assistant .prose{max-width:65ch}
  .composer-region { padding:10px 20px 18px;gap:4px; }
  .composer { padding:10px 11px 8px;gap:5px;border-radius:12px;min-height:106px; }
  .composer textarea { padding:2px 0;min-height:45px;font-size:calc(13px * var(--ds-type-scale));line-height:1.5; }
  .composer-tools{gap:5px}
  .composer-tool{font-size:calc(11px * var(--ds-type-scale));min-height:29px;padding:4px 6px}
  .attach-label{display:none}
  .send { width:34px;height:34px;border-radius:7px;background:var(--ds-color-brand-action);color:var(--ds-color-on-brand-action); }
  .send:enabled:hover{background:var(--ds-color-brand-action-hover)}
  .send.update{background:var(--ds-color-accent-soft);color:var(--ds-color-accent-text);border:1px solid var(--ds-color-border);}
  .send.update:enabled:hover{background:var(--ds-color-hover);}
  .send:disabled{opacity:.65}
  .chat-region[data-chat-mode='focus'] .transcript{padding-block:18px}
  .chat-region[data-chat-mode='pocket'],.chat-region[data-chat-mode='monitor']{display:flex;flex-direction:column;height:100%}
  .chat-region:is([data-chat-mode='pocket'],[data-chat-mode='monitor']) .transcript,.chat-region:is([data-chat-mode='pocket'],[data-chat-mode='monitor']) .chat-notices,.chat-region:is([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer-region>:not(.composer),.chat-region:is([data-chat-mode='pocket'],[data-chat-mode='monitor']) :global(.agent-chat-status){display:none}
  .chat-region[data-chat-mode='pocket'] .composer-region{padding:0;flex:1;display:flex}
  .chat-region[data-chat-mode='pocket'] .composer{padding:12px 14px;border:0;border-radius:0;min-height:74px;width:100%;flex-wrap:nowrap;gap:9px;background:var(--ds-color-background)}
  .pocket-mark{width:38px;height:38px;flex:none}
  .chat-region[data-chat-mode='pocket'] .composer textarea{order:0;flex:1;min-height:36px;max-height:38px;resize:none;}
  .chat-region[data-chat-mode='pocket'] .composer :is(.attach-files,.composer-tools,.composer-model,:global(.context-trigger)){display:none}
  .pocket-expand,.monitor-expand{display:flex;align-items:center;gap:6px;justify-content:center}
  .chat-region[data-chat-mode='monitor'] .composer-region{padding:0;flex:1}
  .chat-region[data-chat-mode='monitor'] .composer{border:0;background:var(--ds-color-background);padding:14px 17px;gap:8px;min-height:154px}
  .chat-region[data-chat-mode='monitor'] .composer :is(textarea,.attach-files,.composer-tools,.composer-model,:global(.context-trigger),.send){display:none}
  .chat-region[data-chat-mode='monitor'] .composer :global(.composer-actions[data-state="idle"]){display:none}
  .chat-region[data-chat-mode='monitor'] .composer :global(.composer-actions){margin-inline-start:0;}
  .monitor-card{width:100%;display:grid;gap:8px}
  .monitor-agent{display:flex;align-items:center;gap:9px}
  .monitor-agent strong{font-size:14px}.monitor-agent small{display:block;color:var(--ds-color-muted);font-size:11px}
  .monitor-progress{display:flex;justify-content:space-between;gap:8px;font-size:11px;margin-top:4px}
  .monitor-progress span:first-child{overflow:hidden;white-space:nowrap;text-overflow:ellipsis}
  .monitor-card progress{width:100%;height:10px;accent-color:var(--ds-color-success)}
  .monitor-expand{margin-left:auto;padding:5px 8px;background:var(--ds-color-hover);border-radius:7px;font-size:11px;min-height:32px}
  .chat-region { grid-template-rows:auto minmax(0,1fr) auto; }
  .reply-actions{position:static;display:flex;align-items:center;gap:6px;flex-wrap:wrap;opacity:1;pointer-events:auto;margin-block-start:8px;justify-content:flex-start}
  .bubble.assistant{position:relative}
  .bubble.assistant:hover .reply-actions,.bubble.assistant:focus-within .reply-actions{opacity:1;pointer-events:auto}
  .bubble.user .user-message-line{position:relative}.bubble.user .user-message-line :global(button){opacity:0;position:absolute;right:0;top:0;background:var(--ds-color-surface-raised)}
  .bubble.user:hover .user-message-line :global(button),.bubble.user:focus-within .user-message-line :global(button){opacity:1}
  .turn-footer{display:flex;align-items:center;gap:12px;min-height:24px}
  @media (hover:hover){.turn-footer:has(.view-work) .schedule-reuse:not(:focus-visible){opacity:0}}
  .turn-footer:hover .schedule-reuse,.turn-footer:focus-within .schedule-reuse{opacity:1!important}
  .schedule-reuse{font-size:11px;color:var(--ds-color-accent-text);justify-self:start;display:inline-flex;gap:5px;align-items:center;min-height:24px}
  .result-frame{border:1px solid var(--ds-color-border);border-radius:9px;overflow:hidden;background:var(--ds-color-result-body);margin-top:14px}
  .result-frame :global(.result-card){margin:0;border:0;border-radius:0}
  .result-frame :global(.result-actions){margin:0;padding:3px 7px;border-top:1px solid var(--ds-color-border-subtle)}
  .composer { gap:5px; }
  .composer-tools :global(.composer-tool){min-height:29px}
  .composer-region { padding-bottom:18px; }
  @media(max-width:1000px){.composer-region{padding-inline:12px;padding-bottom:14px}}
  @media(max-width:600px), (max-width:1000px) and (max-height:500px) {
    .chat-region:not([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer { gap:4px;padding:8px; }
    .chat-region:not([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer textarea { font-size:16px; }
    .chat-region:not([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer :is(.attach-files,.send,.composer-tool) { width:44px;min-width:44px;min-height:44px;height:44px;padding:0;justify-content:center; }
    .composer-tool :global(svg) { width:18px;height:18px;flex:none; }
    .composer-tools { flex:0 0 auto;gap:0; }
    .tool-label { display:none; }
    .composer-model { flex:1 1 64px;min-width:54px;max-width:none; }
    .composer-model :global(.trigger) { width:100%;min-height:44px; }
    .composer :global(.context-trigger),.composer :global(.stop-btn) { min-height:44px; }
    .composer :global(.composer-actions) { margin-inline-start:auto; }
    .reuse-task { gap:8px; }
    .reuse-task > div { flex-basis:calc(100% - 36px); }
    .reuse-task > button { min-height:44px;width:100%; }
    .turn-footer { flex-wrap:wrap; }
    .turn-footer .view-work,.turn-footer .schedule-reuse { min-height:44px; }
    .transcript .bubble.assistant { font-size:16px; }
    .transcript .bubble.user { font-size:15px; }
    .queued-instructions,.draft-files { max-height:min(120px,calc(var(--workspace-visible-height,100dvh) * .22));overflow-y:auto;overscroll-behavior:contain; }
  }
  @media(max-width:360px) {
    .chat-region:not([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer-tools { flex:1 1 calc(100% - 50px); }
    .chat-region:not([data-chat-mode='pocket'],[data-chat-mode='monitor']) .composer-model { flex:1 1 90px; }
  }
  @media(hover:none) {
    .reply-actions { position:static;opacity:1;pointer-events:auto;justify-self:end; }
    .reply-actions :global(button),.bubble.user .user-message-line :global(button) { min-width:44px;min-height:44px; }
    .bubble.user .user-message-line :global(button) { position:static;opacity:1;flex:none; }
  }
</style>
