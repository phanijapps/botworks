<script lang="ts">
  import { setContext } from 'svelte';
  import { agentNavigationKey, type RegisterAgentDraft } from '../shared/ui/agent-navigation';
  import { brand } from '../shared/brand.generated';
  import { tick } from 'svelte';
  import { clearChat, deleteWardSession, type AgentEntry } from '../shared/api/client';
  import { PanelLeft, PanelRight, Ellipsis, Settings as SettingsIcon, ChevronLeft } from '@lucide/svelte';
  import Sidebar from './Sidebar.svelte';
 import {artifactCatalog} from '../entities/artifact/catalog.svelte';
 import {artifactReference} from '../shared/api/artifacts';
  import WorkspaceChrome from './WorkspaceChrome.svelte';
  import { isDesktopWindow, desktopWorkspaceMode, nativeWindowAction, nativeResize, openNativeArtifact, acknowledgeNativeArtifactReturn, type ArtifactReturn, acknowledgeNativeResultReturn, type FloatingResultReference, type WorkspaceMode } from '../shared/platform/desktop';
  import CommandPalette, { type Destination } from './CommandPalette.svelte';
  import { listConnectorSummaries, type ConnectorSummary } from '../shared/api/client';
  import ContextPanel from './ContextPanel.svelte';
  import Chat from '../features/chat-stream/Chat.svelte';
  import { rememberTextDraft } from '../features/chat-stream/text-drafts';
  import { acceptNativeAttachmentDrop } from '../features/chat-stream/attachment-drafts.svelte';
  import ChatAgentEditor from '../features/agents/ChatAgentEditor.svelte';
  import AgentsHub from '../features/agents/AgentsHub.svelte';
  import Skills from '../features/skills/Skills.svelte';
  import Schedules from '../features/schedules/Schedules.svelte';
  import Memory from '../features/memory/Memory.svelte';
  import Settings from '../features/settings/Settings.svelte';
  import Modal from '../shared/ui/Modal.svelte';
  import SplitHandle from '../shared/ui/SplitHandle.svelte';
  import { createSessions } from '../entities/session/session.svelte';
  import { createAgentRoster } from '../entities/agent/agents.svelte';
  import { createLayout } from './layout.svelte';
  import { createAppearance } from './appearance.svelte';
  import { createPreferences } from './preferences.svelte';
  import { gridTracks } from './layout-rules';
  import ModelPicker from '../shared/ui/ModelPicker.svelte';
  import ModelConnection from '../features/settings/ModelConnection.svelte';
  import Onboarding from '../features/onboarding/Onboarding.svelte';
  import {getOnboarding, putOnboarding, type OnboardingState} from '../shared/api/onboarding';
  let onboardingState=$state<OnboardingState>();
  let onboardingOpen=$state(false);
  let starterAssistant=$state('');
  const sessions = createSessions();
  $effect(() => {
    window.addEventListener('karta:native-attachment-drop', acceptNativeAttachmentDrop);
    return () => window.removeEventListener('karta:native-attachment-drop', acceptNativeAttachmentDrop);
  });
  const agentRoster = createAgentRoster();
  const activeAgent = $derived.by<AgentEntry | null>(() => {
    const name = sessions.active?.agent;
    return agentRoster.wardAgents.find((agent) => agent.name === name) ?? null;
  });
  let chatEditor = $state('');
  let chatRecovery = $state('');
  // First paint at the right breakpoint: the viewport is read once
  // synchronously (no SSR), then MEASURED by the ResizeObserver below.
  const layout = createLayout();
  layout.setViewport(window.innerWidth, window.innerHeight);
  // A saved selection applies to its conversation; new agent chats use their pin.
  function effortFor(model: string) {
    const effort = layout.reasoningEffort(sessions.activeId, model);
    if (effort === "") return "default";
    return effort;
  }
  const modelOverride = $derived(layout.chatModel(sessions.activeId));
  const fallbackModel = $derived(layout.chatModel('default') ?? sessions.model);
  const selectedModel = $derived(modelOverride ?? (activeAgent?.model || fallbackModel));
  function modelMissing(model: string) {
    if (routePending || view !== 'chat' || preferences.status === 'loading' || selectedModel !== model || (sessions.active?.agent && !activeAgent)) return;
    if (model === activeAgent?.model && modelOverride === undefined) return;
    layout.selectChatModel(sessions.activeId, '');
  }
  const isMac = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform);
  const mod = isMac ? '⌘' : 'Ctrl+';
  const shift = isMac ? '⇧⌘' : 'Ctrl+Shift+';
  let settings = $state(false);
  let palette = $state(false);
  let overviewAgent = $state<{ name: string; purpose?: string; origin?: string }>({ name: '' });
  let agentStage = $state<'directory' | 'create' | 'configure'>('directory');
  let agentProfile = $state<{ name: string; label: string; configure: () => void; back: () => void } | null>(null);
  let overviewSkill = $state('');
  let overviewConnector = $state('');
  let scheduleDraft = $state<{ goal: string; agent: string; model?: string; origin: string }>();
  let capabilityOrigin = $state<{ agent: string; destination: 'skills' | 'memory' | 'connectors' }>();
  let attentionConnectors = $state<ConnectorSummary[]>([]);
  $effect(() => {
    if (view !== 'chat' || layout.view.effLeft !== 'expanded') return;
    const controller = new AbortController();
    void listConnectorSummaries(controller.signal).then(rows => { if (!controller.signal.aborted) attentionConnectors = rows.filter(row => row.runtime_state === 'attention_required'); }).catch(() => {});
    return () => controller.abort();
  });
  let removal = $state<{ id: string; title: string; deleteSession: boolean } | null>(null);
  let removalDialog = $state<HTMLDialogElement>();
  let removeButton = $state<HTMLElement>();
  let chatActions = $state<HTMLDetailsElement>();
  let workRequest = $state<{ key: string; trigger: HTMLButtonElement }>();
  let modelStatus = $state<'loading' | 'failed' | 'empty' | 'ready'>('loading');
  let removalError = $state('');
  let removing = $state(false);
  const canDeleteSession = $derived(sessions.isResearch && !sessions.active?.is_warden);
  $effect(() => { removalDialog?.showModal(); });

  function dismissChatActions(event: FocusEvent) {
    if (chatActions && event.relatedTarget instanceof Node && !chatActions.contains(event.relatedTarget)) chatActions.open = false;
  }
  function askRemoval() {
    if (chatActions) chatActions.open = false;
    removalError = '';
    removal = { id: sessions.activeId, title: sessions.active?.title ?? 'Untitled session', deleteSession: canDeleteSession };
  }
  function closeRemoval() {
    if (removing) return;
    removalDialog?.close();
    removal = null;
    void tick().then(() => removeButton?.focus());
  }
  async function confirmRemoval() {
    const target = removal;
    if (!target || removing) return;
    removing = true;
    if (target.deleteSession) {
      const result = await deleteWardSession(target.id);
      removing = false;
      if (!result.ok) { removalError = result.error; return; }
      if (layout.pinnedSessions.includes(target.id)) layout.togglePin(target.id);
      void sessions.deletedLocally(target.id);
      if (sessions.activeId === 'default') writePath('/', true);
    } else {
      const ok = await clearChat(target.id);
      removing = false;
      if (!ok) { removalError = 'Could not confirm that the conversation was cleared.'; return; }
      sessions.clearedLocally(target.id);
    }
    closeRemoval();
  }
  const workspaceViews = { '/agents': 'agents', '/skills': 'skills', '/schedules': 'schedules', '/memory': 'memory', '/connectors': 'connectors', '/artifacts':'artifacts' } as const;
  type WorkspaceView = (typeof workspaceViews)[keyof typeof workspaceViews];
  let view = $state<'chat' | WorkspaceView>('chat');
 $effect(()=>sessions.timeline.onFrame(ev=>{if(ev.kind==='artifact_published')void artifactCatalog.refresh()}));
 $effect(()=>{
   void artifactCatalog.refresh();
   const timer=setInterval(()=>void artifactCatalog.refreshPolicy(),10000);
   const returnToChat=async(event:Event)=>{
     const reference=(event as CustomEvent<ArtifactReturn>).detail;
     if(!canLeaveAgent())return;
     changeMode('workbench');
     layout.drawer=null;
     writePath(sessionPath(reference.sessionId));
     await restoreRoute();
     const resolved=reference.sessionId==='default'||sessions.active?.id===reference.sessionId;
     if(resolved&&view==='chat'&&!chatEditor&&!routePending&&sessions.activeId===reference.sessionId&&!routeError&&!sessions.sendError)acknowledgeNativeArtifactReturn(reference);
   };
   const openLink=(event:MouseEvent)=>{
     if(event.defaultPrevented || event.button!==0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey)return;
     const link=(event.target as Element | null)?.closest('a[href]') as HTMLAnchorElement | null;
     if(!link || link.origin!==location.origin || link.hasAttribute('download'))return;
     const reference=artifactReference(link.pathname);
     if(!reference)return;
     if(openNativeArtifact(reference)){event.preventDefault();return;}
     if(link.target!=='_blank'){event.preventDefault();window.open(link.href,'_blank','noopener');}
   };
   window.addEventListener('botworks:return-artifact',returnToChat);
   document.addEventListener('click',openLink);
   return()=>{clearInterval(timer);window.removeEventListener('botworks:return-artifact',returnToChat);document.removeEventListener('click',openLink)};
 });
  let setupSession = $state('');
  $effect(() => { if (capabilityOrigin && capabilityOrigin.destination !== view) capabilityOrigin = undefined; if (scheduleDraft && view !== 'schedules') scheduleDraft = undefined; });
  const modelConnecting = $derived(view === 'chat' && setupSession === sessions.activeId);
  $effect(() => { if (setupSession && (view !== 'chat' || setupSession !== sessions.activeId)) setupSession = ''; });

  let routeError = $state('');
  let routePending = $state(true);
  let routeReady = false;
  let routeGeneration = 0;
  let currentPath = window.location.pathname;
  let agentDraft: (() => boolean) | undefined;
  setContext<RegisterAgentDraft>(agentNavigationKey, (guard) => {
    agentDraft = guard;
    return () => { if (agentDraft === guard) agentDraft = undefined; };
  });
  function canLeaveAgent() {
    return !agentDraft?.() || window.confirm('Discard unsaved agent changes?');
  }

  function sessionPath(id: string) {
    return id === 'default' ? '/' : `/research/${encodeURIComponent(id)}`;
  }
  function writePath(path: string, replace = false) {
    currentPath = path;
    if (window.location.pathname === path) return;
    if (replace) history.replaceState(history.state, '', path);
    else history.pushState(null, '', path);
  }
  async function restoreRoute() {
    workRequest = undefined;
    chatLaunchError = '';
    const generation = ++routeGeneration;
    const previousEditor = chatEditor;
    chatRecovery = '';
    const path = window.location.pathname.replace(/^\/wards\/?$/, '/');
    if (path !== window.location.pathname) writePath(path, true);
    let id = 'default';
    let editing = false;
    if (Object.hasOwn(workspaceViews, path)) {
      chatEditor = '';
      routePending = false;
      routeError = '';
      view = workspaceViews[path as keyof typeof workspaceViews];
      return;
    }
    if (path !== '/') {
      const match = /^\/research\/([^/]+)(\/agent-settings)?\/?$/.exec(path);
      try { id = match ? decodeURIComponent(match[1]) : ''; } catch { id = ''; }
      editing = !!match?.[2];
      routePending = view !== 'chat' || sessions.activeId !== id;
      const result = id
        ? await sessions.findResearch(id, () => generation === routeGeneration, editing || previousEditor === id)
        : 'missing';
      if (generation !== routeGeneration) return;
      if (result === 'unavailable' && !editing && previousEditor === id && sessions.activeId === id && sessions.active) {
        chatRecovery = id;
      } else if (result !== 'found') {
        chatEditor = '';
        routePending = false;
        routeError = result === 'unavailable' || sessions.rosterError ? 'Could not load sessions. Check that the daemon is running and reload.' : 'Research session not found.';
        view = 'chat';
        return;
      }
    }
    routeError = '';
    view = 'chat';
    await sessions.select(id);
    if (generation !== routeGeneration) return;
    chatEditor = editing ? id : '';
    routePending = false;
    if (!editing && previousEditor === id) {
      void agentRoster.refresh();
      await tick();
      if (generation === routeGeneration) focusChatAfterConfigure();
    }
  }
  $effect(() => {
    let cancelled = false;
    const initialGeneration = routeGeneration;
    void agentRoster.refresh();
    void sessions.load().then(() => {
      if (cancelled) return;
      routeReady = true;
      if (routeGeneration === initialGeneration) void restoreRoute();
    });
    return () => { cancelled = true; };
  });
  function onHistory() {
    if (!routeReady) return;
    if (!canLeaveAgent()) {
      history.pushState(chatEditor ? { kartaChatEditor: chatEditor } : null, '', currentPath);
      return;
    }
    currentPath = window.location.pathname;
    void restoreRoute();
  }
  $effect(() => {
    document.title = view === 'agents'
      ? `Agents | ${brand.name}`
      : view === 'skills' ? `Skills | ${brand.name}`
      : view === 'connectors' ? `Connectors | ${brand.name}`
      : !routeError && view === 'chat' && activeAgent
        ? `$${activeAgent.name} | ${brand.name}`
        : !routeError && view === 'chat' && sessions.isResearch
          ? `${sessions.active?.title || 'Research'} | ${brand.name}`
          : brand.name;
  });
  const appearance = createAppearance();
  const suppressChatChrome = $derived(view !== 'chat');
  const navigationWidth = $derived(layout.viewportWidth <= 1000 ? 60 : 67);
  let workspaceMode = $state<WorkspaceMode>(desktopWorkspaceMode());
  const nativeWindow = isDesktopWindow();
  $effect(()=>{
    const listener=(event:Event)=>{
      const next=(event as CustomEvent<WorkspaceMode>).detail;
      if (!['workbench','focus','pocket','monitor'].includes(next)) return;
      changeMode(next);
    };
    window.addEventListener('botworks:native-mode',listener);
    const returnResult=async(event:Event)=>{const ref=(event as CustomEvent<FloatingResultReference>).detail; changeMode('workbench'); await showSession(ref.sessionId); if(view!=='chat'||chatEditor||sessions.activeId!==ref.sessionId||routeError)return; await showMessage(ref.messageId); acknowledgeNativeResultReturn(ref);};
    window.addEventListener('botworks:return-result',returnResult);
    return ()=>{window.removeEventListener('botworks:native-mode',listener);window.removeEventListener('botworks:return-result',returnResult);};
  });
  function changeMode(mode: WorkspaceMode) {
    if(onboardingOpen && mode!=='workbench')return;
    const expanding = mode === 'workbench' || mode === 'focus' && (workspaceMode === 'pocket' || workspaceMode === 'monitor');
    if (!expanding && (settings || palette || removal || chatEditor || modelConnecting || modelStatus !== 'ready' || routePending || routeError)) return;
    if (expanding && mode === 'focus' && (view !== 'chat' || chatEditor || modelConnecting || modelStatus !== 'ready' || routeError)) mode = 'workbench';
    if (mode!=='workbench' && view!=='chat') { void showSession(sessions.activeId).then(()=>{if(view==='chat') changeMode(mode);}); return; }
    workspaceMode = mode;
    layout.drawer = null;
    nativeWindowAction(mode);
  }
  function restoreBotworks() {
    appearance.reset();
    layout.resetLeftWidth();
    layout.resetRightWidth();
    layout.setLeftMode('expanded');
    layout.setRightMode('docked');
    layout.setRightTab('outputs');
    changeMode('workbench');
  }
  const panelLabel = $derived(({ work: 'Log', context: 'Outputs', outputs: 'Outputs' })[layout.tabFor(sessions.isResearch)]);
  const hasChatIndex = $derived(view === 'chat' || view === 'agents' || (view === 'schedules' && !!scheduleDraft));
  const showHeaderNavigation = $derived(workspaceMode !== 'workbench' || !['expanded', 'rail'].includes(layout.view.effLeft));
  const standaloneNav = $derived(!hasChatIndex && layout.view.effLeft === 'expanded');
  const splitNav = $derived(hasChatIndex && layout.view.effLeft === 'expanded'
    && layout.view.leftMax >= layout.view.leftW + navigationWidth);
  const leftTrack = $derived(workspaceMode !== 'workbench' ? 0 : standaloneNav ? navigationWidth : layout.view.leftW + (splitNav ? navigationWidth : 0));
  const rightTrack = $derived(suppressChatChrome || workspaceMode !== 'workbench' ? 0 : layout.view.rightW);
  const tracks = $derived(gridTracks({ ...layout.view, leftW: leftTrack, rightW: rightTrack }));
  // Browser-only SPA (no SSR): the appearance store reads the OS scheme
  // synchronously so the first paint matches it instead of flashing.
  // The daemon remembers the preferred layout + appearance (ui-preferences):
  // loads once at start, saves on change. Nothing to bind — its effects run.
  const preferences = createPreferences(layout, appearance);
  let main: HTMLElement;
  let workspace: HTMLElement;
  let rightToggle = $state<HTMLButtonElement>();
  // A separator drag suspends the grid's width transition (the panel
  // must follow the pointer exactly).
  let dragging = $state(false);
  // Some mobile browsers resize only the visual viewport when the keyboard
  // opens. Keep the composer inside that visible area without altering zoom.
  $effect(() => {
    if (nativeWindow || !window.visualViewport) return;
    const viewport = window.visualViewport;
    const root = document.documentElement;
    function syncVisibleHeight() {
      if (window.innerWidth <= 1000 && viewport.scale === 1 && viewport.height < window.innerHeight - 1) {
        root.style.setProperty('--workspace-visible-height', `${viewport.height}px`);
      } else root.style.removeProperty('--workspace-visible-height');
    }
    syncVisibleHeight();
    viewport.addEventListener('resize', syncVisibleHeight);
    window.addEventListener('resize', syncVisibleHeight);
    return () => {
      viewport.removeEventListener('resize', syncVisibleHeight);
      window.removeEventListener('resize', syncVisibleHeight);
      root.style.removeProperty('--workspace-visible-height');
    };
  });
  // The viewport is MEASURED on the stable workspace root (ResizeObserver
  // in an effect, disconnected on teardown) and only ever feeds the
  // derived widths — never the preferred state.
  $effect(() => {
    const root = workspace;
    layout.setViewport(root.clientWidth, window.innerHeight);
    let resizeFrame = 0;
    const observer = new ResizeObserver(() => {
      // Apply track changes outside the observer delivery. WebKit can
      // report a resize loop when docking changes another observed box.
      cancelAnimationFrame(resizeFrame);
      resizeFrame = requestAnimationFrame(() => layout.setViewport(root.clientWidth, window.innerHeight));
    });
    observer.observe(root, { box: 'border-box' });
    return () => {
      observer.disconnect();
      cancelAnimationFrame(resizeFrame);
    };
  });
  /** Focus recovery (design.md): when a user action collapses or closes
   *  a docked panel that holds focus, focus moves to its header toggle
   *  once the DOM has updated. The drawers restore it themselves. */
  function recoverFocus(panelId: string, toggle: HTMLButtonElement | undefined, change: () => void) {
    const inside = !!document.getElementById(panelId)?.contains(document.activeElement);
    change();
    if (inside) void tick().then(() => toggle?.focus());
  }
  function changeLeft(change: () => void) {
    const inside = !!document.getElementById('left-panel-frame')?.contains(document.activeElement);
    const onToggle = document.activeElement?.matches('button[data-left-toggle]');
    change();
    if (inside || (onToggle && layout.view.wideL)) void tick().then(() => document.querySelector<HTMLButtonElement>('button[data-left-toggle]')?.focus());
  }
  function onToggleLeft() { changeLeft(layout.toggleLeft); }
  function closeWork() {
    const trigger = workRequest?.trigger;
    if (layout.drawer === 'right') layout.drawer = null;
    else if (layout.view.effRight === 'docked') layout.toggleRight();
    workRequest = undefined;
    if (trigger) void tick().then(() => trigger.focus({ preventScroll: true }));
  }
  function onToggleRight() {
    if (workRequest && layout.rightExpanded) closeWork();
    else recoverFocus('right-sidebar', rightToggle, layout.toggleRight);
  }
  function viewWork(key: string, trigger: HTMLButtonElement) {
    workRequest = { key, trigger };
    if (layout.view.wideR) layout.openRight();
    else layout.drawer = 'right';
  }
  async function showMessage(id: string) {
    if (layout.drawer === 'right') layout.drawer = null;
    await tick();
    const message = Array.from(document.querySelectorAll<HTMLElement>('[data-message-id]')).find(el => el.dataset.messageId === id);
    message?.scrollIntoView({ block: 'center' });
    message?.focus({ preventScroll: true });
  }
  async function openOnboarding() {
    try {
      let next = await getOnboarding();
      if(next.operator&&next.status!=='in_progress')next=await putOnboarding({revision:next.revision,status:'in_progress'});
      onboardingState = next;
      settings = false;
      layout.drawer = null;
      if (workspaceMode !== 'workbench') changeMode('workbench');
      onboardingOpen = true;
      return true;
    } catch { return false; }
  }
  async function finishOnboarding(state: OnboardingState) {
    onboardingState = state;
    starterAssistant = state.agent ?? '';
    onboardingOpen = false;
    await agentRoster.refresh();
    await sessions.loadRoster();
    const existing = sessions.sessions.find(session=>session.agent===state.agent);
    if (existing) { await showSession(existing.id); return; }
    const agent = state.agent ? agentRoster.byName(state.agent) : undefined;
    if (agent) await startConversation(agent);
  }
  $effect(()=>{
    let alive=true;
    void getOnboarding().then(async state=>{
      if(!alive)return;
      onboardingState=state;
      if(state.status==='completed')starterAssistant=state.agent??'';
      if(location.pathname==='/'&&(state.status==='available'||state.status==='in_progress')){
        if(state.operator&&state.status==='available')onboardingState=await putOnboarding({revision:state.revision,status:'in_progress'});
        if(!alive)return;
        if(workspaceMode!=='workbench')changeMode('workbench');
        onboardingOpen=true;
      }
    }).catch(()=>{});
    return()=>{alive=false};
  });
  function modelSetup() {
    if (modelStatus === 'failed') window.dispatchEvent(new Event('karta:models-refreshed'));
    else if (modelStatus === 'empty') { setupSession = sessions.activeId; }

    else if (modelStatus === 'ready') document.getElementById('composer-model')?.click();
  }
  async function finishModelConnection(model?: string) {
    if (model && modelConnecting) layout.selectChatModel(sessions.activeId, model);
    setupSession = '';
    await tick();
    document.getElementById('composer-input')?.focus();
  }
  /** Shortcuts (design.md "Shortcuts", G1 F6): exact chords — ⌘/Ctrl+B
   *  left expanded ↔ rail, ⇧⌘/Ctrl+Shift+B hide ↔ show, ⌘/Ctrl+J right
   *  docked ↔ closed. Exactly ONE of ⌘/Ctrl (never both); skipped for an
   *  event already handled, an IME composition, a held (repeated) key,
   *  Alt chords, an open <dialog> (the drawers, Settings) or the clear
   *  confirmation, or a rich-text editor (contenteditable owns its chords
   *  — plain inputs and the composer do not: the composer's own
   *  Enter/Escape handling has no chord). Otherwise preventDefault
   *  (Ctrl+J is "downloads" in browsers). */
  function onShortcut(event: KeyboardEvent) {
    if (onboardingOpen) return;
    if (event.defaultPrevented || event.isComposing || event.repeat || event.altKey) return;
    if (event.key === 'Escape' && chatActions?.open && chatActions.contains(document.activeElement)) {
      event.preventDefault();
      chatActions.open = false;
      removeButton?.focus();
      return;
    }
    if (event.key === 'Escape' && workRequest && layout.view.effRight === 'docked'
        && document.getElementById('right-sidebar')?.contains(document.activeElement)) {
      event.preventDefault();
      closeWork();
      return;
    }
    if (event.metaKey === event.ctrlKey) return; // neither, or both
    if (event.code === 'KeyK' && !event.shiftKey && palette) { event.preventDefault(); palette = false; return; }
    if (removal || document.querySelector('dialog[open]')) return;
    const target = event.target as HTMLElement | null;
    if (target?.isContentEditable) return;
    if (event.code === 'KeyK' && !event.shiftKey) { event.preventDefault(); palette = true; }
    else if (event.code === 'KeyB' && !event.shiftKey) { event.preventDefault(); onToggleLeft(); }
    else if (event.code === 'KeyB' && event.shiftKey) { event.preventDefault(); changeLeft(layout.toggleLeftHidden); }
    else if (event.code === 'KeyJ' && !event.shiftKey && !suppressChatChrome) { event.preventDefault(); onToggleRight(); }
  }
  async function retryChatRestore() {
    const id = chatRecovery;
    const generation = routeGeneration;
    if (!id) return;
    const isCurrent = () => generation === routeGeneration && chatRecovery === id && sessions.activeId === id;
    const result = await sessions.findResearch(id, isCurrent, true);
    if (!isCurrent() || result === 'unavailable') return;
    chatRecovery = '';
    if (result === 'missing') routeError = 'Research session not found.';
    else await sessions.reconcile(id);
  }

  function focusChatAfterConfigure() {
    const button = document.querySelector<HTMLElement>('#configure-chat-agent');
    const composer = main.querySelector<HTMLElement>('#composer-input');
    (button ?? composer ?? main).focus({ preventScroll: true });
  }

  function configureFromChat() {
    const id = sessions.activeId;
    if (!sessions.isResearch || !activeAgent || chatEditor) return;
    routeGeneration++;
    chatRecovery = '';
    currentPath = `${sessionPath(id)}/agent-settings`;
    history.pushState({ kartaChatEditor: id }, '', currentPath);
    chatEditor = id;
  }

  function returnToChat(id: string) {
    if (view !== 'chat' || id !== chatEditor || id !== sessions.activeId) return;
    if (history.state?.kartaChatEditor === id) {
      history.back();
      return;
    }
    history.replaceState(null, '', sessionPath(id));
    currentPath = sessionPath(id);
    void restoreRoute();
  }

  function showArtifacts() {if(!canLeaveAgent())return;routeGeneration++;routePending=false;routeError='';layout.drawer=null;view='artifacts';writePath('/artifacts');}
  async function showSession(id: string) { if (!canLeaveAgent()) return; chatLaunchError = ''; workRequest = undefined; chatEditor = ''; chatRecovery = ''; routeGeneration++; routePending = false; routeError = ''; layout.drawer = null; view = 'chat'; writePath(sessionPath(id)); await sessions.select(id); await tick(); main.focus(); }
  async function showAgents(name = '') { if (!canLeaveAgent()) return; chatLaunchError = ''; chatEditor = ''; routeGeneration++; routePending = false; routeError = ''; writePath('/agents'); layout.drawer = null; view = 'agents'; overviewAgent = { name }; void agentRoster.refresh(); await tick(); main.focus(); }
  async function createAgentForTask(purpose: string) {
    const origin = sessions.activeId;
    await showAgents();
    if (view === 'agents') overviewAgent = { name: '', purpose: purpose.slice(0, 2048), origin };
  }
  let startingConversation = $state(false);
  let chatLaunchError = $state('');
  async function startConversation(agent?: AgentEntry, ward?: string, initialDraft?: string) {
    if (startingConversation || !canLeaveAgent()) return;
    startingConversation = true;
    chatLaunchError = '';
    const generation = ++routeGeneration;
    try {
      const result = await sessions.newChat(agent?.name, ward);
      if (generation !== routeGeneration) return;
      if (result.ok) {
        routePending = false;
        routeError = '';
        layout.drawer = null;
        chatEditor = '';
        workRequest = undefined;
        view = 'chat';
        const id = result.session.id;
        if(initialDraft) rememberTextDraft(id,initialDraft);
        void sessions.select(id);
        writePath(sessionPath(id));
        await tick();
        if (generation === routeGeneration) { if(initialDraft !== undefined) document.getElementById("composer-input")?.focus(); else main.focus(); }
        return result.session.agent;
      } else {
        chatLaunchError = result.error;
      }
    } finally {
      startingConversation = false;
    }
  }
  async function openScheduleHistory(id: string) {
    const generation = ++routeGeneration;
    const result = await sessions.findResearch(id, () => generation === routeGeneration);
    if (generation !== routeGeneration) return 'cancelled' as const;
    if (result === 'found') { await showSession(id); return 'found' as const; }
    return result;
  }
  async function showSkills(name = '') { if (!canLeaveAgent()) return; chatEditor = ''; routeGeneration++; routePending = false; routeError = ''; writePath('/skills'); layout.drawer = null; view = 'skills'; overviewSkill = name; await tick(); main.focus(); }
  async function showSchedules() { if (!canLeaveAgent()) return; scheduleDraft = undefined; chatEditor = ''; routeGeneration++; routePending = false; routeError = ''; writePath('/schedules'); layout.drawer = null; view = 'schedules'; await tick(); main.focus(); }
  async function showMemory() { if (!canLeaveAgent()) return; chatEditor = ''; routeGeneration++; routePending = false; routeError = ''; writePath('/memory'); layout.drawer = null; view = 'memory'; await tick(); main.focus(); }
  async function showConnectors(id = '') { overviewConnector = id; if (!canLeaveAgent()) return; chatEditor = ''; routeGeneration++; routePending = false; routeError = ''; writePath('/connectors'); layout.drawer = null; view = 'connectors'; await tick(); main.focus(); }
  async function scheduleForTask(goal: string, agent: string, model?: string) {
    const origin = sessions.activeId;
    await showSchedules();
    if (view === 'schedules') scheduleDraft = { goal, agent, model, origin };
  }
  async function showCapability(destination: 'skills' | 'memory' | 'connectors', id = '') {
    const agent = agentProfile?.name;
    if (destination === 'skills') await showSkills();
    else if (destination === 'memory') await showMemory();
    else await showConnectors(id);
    if (agent && view === destination) capabilityOrigin = { agent, destination };
  }
  function selectDestination(destination: Destination) {
    if (destination === 'agents') void showAgents();
    else if (destination === 'skills') void showSkills();
    else if (destination === 'schedules') void showSchedules();
    else if (destination === 'memory') void showMemory();
    else if (destination === 'connectors') void showConnectors();
    else void openSettings();
  }
  function toggleActivePin() {
    layout.togglePin(sessions.activeId);
    if (chatActions) chatActions.open = false;
    removeButton?.focus();
  }
  let settingsSection = $state<'Appearance' | 'Advanced' | 'Providers' | 'Speech'>('Appearance');
  async function openSettings(section: 'Appearance' | 'Advanced' | 'Providers' | 'Speech' = 'Appearance') {
    if (startingConversation) routeGeneration++;
    settingsSection = section;
    layout.drawer = null;
    await tick();
    settings = true;
  }
</script>

{#snippet composerModel()}
  <ModelPicker id="composer-model" label="Chat model" value={selectedModel} onmissing={modelMissing} recent={layout.recentChatModels}
    effort={effortFor(selectedModel) ?? (activeAgent?.model === selectedModel ? activeAgent?.reasoning_effort : '') ?? ''}
    oneffort={(model, effort) => layout.recordReasoningEffort(sessions.activeId, model, effort)}
    effortPending={preferences.status === "loading"}
    onchoose={(model) => layout.selectChatModel(sessions.activeId, model)} onstatus={(status) => (modelStatus = status)} />
{/snippet}

<svelte:window onkeydown={onShortcut} onpopstate={onHistory} />
<a class="skip-link" href="#workspace">{view === 'memory' ? 'Skip to Memory' : view === 'skills' ? 'Skip to Skills' : view === 'connectors' ? 'Skip to Connectors' : 'Skip to conversation'}</a>
<div class="botworks-shell" class:native-window={nativeWindow} data-window-mode={workspaceMode}>
<WorkspaceChrome mode={workspaceMode} onchange={changeMode} onreset={restoreBotworks} onskills={()=>{changeMode('workbench');void showSkills();}} onnavigate={onToggleLeft} />
{#if nativeWindow && (workspaceMode==='workbench'||workspaceMode==='focus')}
  {#each ['n','s','e','w','ne','nw','se','sw'] as edge}<div class="native-resize" data-edge={edge} role="presentation" onpointerdown={(event)=>nativeResize(edge,event)}></div>{/each}
{/if}
{#if onboardingOpen&&onboardingState}
  {#snippet connection(onchoose:(model:string)=>void,onbusy:(busy:boolean)=>void)}
    <ModelConnection onboarding {onchoose} {onbusy} onback={()=>onboardingOpen=false} onsettings={()=>{onboardingOpen=false;void openSettings('Providers')}}/>
  {/snippet}
  <Onboarding initial={onboardingState} provider={connection} onclose={()=>onboardingOpen=false} onfinished={finishOnboarding}/>
{/if}
<div class="workspace" class:setup-hidden={onboardingOpen} inert={onboardingOpen} class:compact-mode={workspaceMode!=='workbench'} bind:this={workspace!} class:dragging style:grid-template-columns={tracks}>
  {#if workspaceMode==='workbench' && (layout.view.effLeft === 'expanded' || layout.view.effLeft === 'rail')}
    <div class="left-panel" id="left-panel-frame">
      <div class="sidebar-region" id={splitNav ? undefined : 'left-sidebar'}>
      <Sidebar {sessions} showChats={hasChatIndex} pinnedSessions={layout.pinnedSessions} {attentionConnectors} onsearch={() => { layout.drawer = null; palette = true; }} creating={startingConversation} roster={agentRoster} activeAgentName={view === 'agents' ? agentProfile?.name ?? '' : activeAgent?.name ?? ''} current={view} rail={layout.view.effLeft === 'rail'} splitWidth={splitNav ? navigationWidth : 0} ontoggle={onToggleLeft} onselect={showSession} onstartAgent={startConversation} onnewchat={(ward) => startConversation(undefined, ward)} onagents={() => void showAgents()} onsettings={() => void openSettings()} onskills={() => void showSkills()} onschedules={showSchedules} onmemory={showMemory} onconnectors={(id) => void showConnectors(id)} onartifacts={()=>showArtifacts()} artifactsEnabled={artifactCatalog.enabled} />
      </div>
      {#if layout.view.effLeft === 'expanded' && !standaloneNav && layout.view.leftRange[0] < layout.view.leftRange[1]}
        <SplitHandle side="left" label="Resize left sidebar" controls="left-sidebar" value={layout.view.leftW} min={layout.view.leftRange[0]} max={layout.view.leftRange[1]} onchange={layout.setLeftWidth} onreset={layout.resetLeftWidth} ondrag={(d) => (dragging = d)} />
      {/if}
    </div>
  {/if}
  <div class="main-column">
    {#if view !== 'artifacts' || showHeaderNavigation}
    <header class="workspace-header" class:thread-header={view === 'chat' && !routePending && !routeError}>
      {#if showHeaderNavigation}<button class="icon-button" data-left-toggle onclick={onToggleLeft} aria-label="Toggle left sidebar" title={`Toggle left sidebar (${mod}B · ${shift}B hides)`} aria-expanded={layout.leftExpanded} aria-controls={layout.view.effLeft !== 'closed' ? 'left-sidebar' : undefined}><PanelLeft size={18} strokeWidth={1.6} /></button>{/if}
      {#if view === 'chat' && !routePending && !routeError}
        <div class="thread-heading">
          <strong>{sessions.activeId === 'default' ? 'Quick Chat' : sessions.active?.title || 'New chat'}</strong>
          {#if activeAgent}<div role="group" aria-label="Agent chat status"><span class="sr-only">${activeAgent.name} · Ward {sessions.active?.ward ?? 'Local workspace'} · {modelOverride ? 'Model override' : 'Model'} {selectedModel}</span><button class="agent-context-button" id="configure-chat-agent" type="button" onclick={configureFromChat} title={`Configure $${activeAgent.name} · ${sessions.active?.ward ?? 'Local workspace'} · ${selectedModel}`} aria-label="Configure">{activeAgent.display_name || activeAgent.name}{#if sessions.active?.ward} · Local workspace{/if}</button></div>{/if}
        </div>
      {:else if view === 'agents' && agentProfile}
        <button class="icon-button" aria-label="All agents" onclick={agentProfile.back}><ChevronLeft size={18} /></button>
        <div class="thread-heading"><strong>Agents / {agentProfile.label}</strong><span>Agent overview</span></div>
      {:else if view === 'agents'}
        <div class="thread-heading"><strong>{agentStage === 'create' ? 'Agents / New agent' : agentStage === 'configure' ? 'Agents / Configure' : 'Agents'}</strong><span>{agentStage === 'directory' ? 'Manage your reusable assistants' : agentStage === 'create' ? 'Guided setup' : 'Agent settings'}</span></div>
      {:else if view === 'schedules' && scheduleDraft}
        <button class="studio-btn" onclick={() => void showSession(scheduleDraft?.origin ?? 'default')}><ChevronLeft size={16} /> Back to conversation</button>
      {:else if capabilityOrigin && capabilityOrigin.destination === view}
        <button class="studio-btn" onclick={() => { const agent = capabilityOrigin?.agent; capabilityOrigin = undefined; void showAgents(agent); }}><ChevronLeft size={16} /> Back to agent</button>
      {/if}
      <div class="header-actions">{#if view === 'agents' && agentProfile}<button class="studio-btn" onclick={agentProfile.configure}><SettingsIcon size={15} /> Configure</button>{/if}{#if view === 'chat' && !routeError && !routePending && !chatEditor}<details class="chat-actions" bind:this={chatActions} onfocusout={dismissChatActions}>
        <summary class="icon-button" bind:this={removeButton} aria-label="Conversation actions"><Ellipsis size={18} /></summary>
        <div class="chat-action-menu">{#if sessions.activeId !== 'default'}<button class="chat-action pin-action" disabled={layout.pinnedSessions.length >= 100 && !layout.pinnedSessions.includes(sessions.activeId)} title={layout.pinnedSessions.length >= 100 ? 'Unpin a conversation to add another' : undefined} onclick={toggleActivePin}>{layout.pinnedSessions.includes(sessions.activeId) ? 'Unpin conversation' : 'Pin conversation'}</button>{/if}
        <button class="chat-action" onclick={askRemoval}>{canDeleteSession ? 'Delete session' : 'Clear conversation'}</button></div>
      </details>{/if}{#if !suppressChatChrome && !routeError && !routePending}<button class="icon-button work-toggle" bind:this={rightToggle!} onclick={onToggleRight} aria-label={`Toggle right sidebar · ${panelLabel}`} title={`Toggle ${panelLabel} (${mod}J)`} aria-expanded={layout.rightExpanded} aria-controls={layout.view.effRight !== 'closed' ? 'right-sidebar' : undefined}><PanelRight size={15} strokeWidth={1.6} /><span class="work-label" aria-hidden="true">{panelLabel}</span></button>{/if}</div>
    </header>
    {/if}
    <main id="workspace" class:editing-chat={!!chatEditor || modelConnecting} bind:this={main!} tabindex="-1">
      {#if (view === 'agents' || view === 'chat') && layout.drawer !== 'left' && chatLaunchError}<p class="route-error" role="alert">{chatLaunchError}</p>{/if}
      {#if routePending}<div class="route-error" role="status">Loading session…</div>{:else if routeError}<div class="route-error" role="alert"><p>{routeError}</p><button onclick={() => void showSession('default')}>Open Quick Chat</button></div>{:else if view === 'agents'}<AgentsHub roster={agentRoster} {sessions} initialAgent={overviewAgent} oncancelCreation={() => { const origin = overviewAgent.origin; overviewAgent = { name: '' }; void showSession(origin ?? 'default'); }} oncreated={(name) => overviewAgent = { name }} onstage={(stage) => agentStage = stage} onprofile={(profile) => agentProfile = profile} onopenSession={showSession} onconnectors={(id) => void showCapability('connectors', id)} onskills={() => void showCapability('skills')} onmemory={() => void showCapability('memory')} onstartchat={(a) => void startConversation(a)} />{:else if view === 'skills'}<Skills initialSkill={overviewSkill} />{:else if view === 'schedules'}<Schedules roster={agentRoster} onopenSession={openScheduleHistory} initialTask={scheduleDraft} onreturn={() => void showSession(scheduleDraft?.origin ?? 'default')} />{:else if view === 'memory'}<Memory onopenSession={showSession} sessionKnown={(id) => sessions.knows(id)} onregistry={() => void openSettings('Advanced')} />{:else if view === 'artifacts'}
        {#await import('../features/artifacts/Artifacts.svelte') then {default: Artifacts}}<Artifacts/>{:catch}<p role="alert">Could not load artifacts.</p>{/await}
      {:else if view === 'connectors'}
        {#snippet connectorPageStatus(failed: boolean)}
          <section class="workspace-page" aria-label="Connectors">
            <header class="workspace-page-head"><h1>Connectors</h1></header>
            <p class="muted" role={failed ? 'alert' : 'status'}>{failed ? 'Connectors could not be displayed.' : 'Loading connectors…'}</p>
          </section>
        {/snippet}
        {#await import('../features/connectors/Connectors.svelte')}
          {@render connectorPageStatus(false)}
        {:then { default: Connectors }}
          <Connectors initialApp={overviewConnector} />
        {:catch}
          {@render connectorPageStatus(true)}
        {/await}
      {:else}
        <div class="chat-host" inert={!!chatEditor || modelConnecting}><Chat {sessions} onstartCommandAgent={(agent,prompt)=>startConversation(agent,undefined,prompt)} mode={workspaceMode} onmode={changeMode} roster={agentRoster} {activeAgent} onopenQuickChat={() => void showSession('default')} onconfigureAgent={configureFromChat} oncreateAgent={createAgentForTask} onscheduleTask={scheduleForTask} onmanageAgents={() => void showAgents()} onretrychat={chatRecovery === sessions.activeId ? retryChatRestore : undefined} {modelOverride} {fallbackModel} {effortFor} modelPreferenceStatus={preferences.status} composerAnimation={appearance.composerAnimation} onresearch={layout.openRight} onviewwork={viewWork} {modelStatus} onmodelsetup={modelSetup} onspeechsettings={()=>void openSettings('Speech')} {composerModel} starterWelcome={!!starterAssistant&&activeAgent?.name===starterAssistant} composerVisible={!chatEditor && !settings && !modelConnecting && !onboardingOpen} /></div>
        {#if modelConnecting}
          <div class="chat-editor"><ModelConnection onback={() => void finishModelConnection()} onchoose={(model) => void finishModelConnection(model)} onsettings={() => { void finishModelConnection(); void openSettings('Providers'); }} /></div>
        {:else if chatEditor}
          {@const origin = chatEditor}
          {#key origin}
            <div class="chat-editor">
              <ChatAgentEditor agentName={sessions.active?.agent} onreturn={() => returnToChat(origin)} onsaved={agentRoster.refresh} />
            </div>
          {/key}
        {/if}
      {/if}
    </main>
  </div>

 {#if workspaceMode==='workbench' && !suppressChatChrome && !routeError && !routePending && layout.view.effRight === 'docked'}
    <div class="right-panel" id="right-sidebar">
      <ContextPanel {sessions} {layout} {workRequest} onmessage={showMessage} onclose={onToggleRight} />
      {#if layout.view.rightRange[0] < layout.view.rightRange[1]}<SplitHandle side="right" label="Resize right context panel" controls="right-sidebar" value={layout.view.rightW} min={layout.view.rightRange[0]} max={layout.view.rightRange[1]} onchange={layout.setRightWidth} onreset={layout.resetRightWidth} ondrag={(d) => (dragging = d)} />{/if}
    </div>
  {/if}
</div>
</div>
{#if layout.drawer === 'left'}<Modal label="Workspace navigation" kind="left" onclose={() => (layout.drawer = null)}><div id="left-sidebar" class="drawer-content"><Sidebar {sessions} showChats={hasChatIndex} pinnedSessions={layout.pinnedSessions} {attentionConnectors} onsearch={() => { layout.drawer = null; palette = true; }} creating={startingConversation} roster={agentRoster} activeAgentName={view === 'agents' ? agentProfile?.name ?? '' : activeAgent?.name ?? ''} current={view} inDrawer launchError={chatLaunchError} ontoggle={() => (layout.drawer = null)} onselect={showSession} onstartAgent={startConversation} onnewchat={(ward) => startConversation(undefined, ward)} onagents={() => void showAgents()} onsettings={() => void openSettings()} onskills={() => void showSkills()} onschedules={showSchedules} onmemory={showMemory} onconnectors={(id) => void showConnectors(id)} onartifacts={()=>showArtifacts()} artifactsEnabled={artifactCatalog.enabled} /></div></Modal>{:else if layout.drawer === 'right' && !suppressChatChrome && !routeError && !routePending}<Modal label="Session context" kind="right" onclose={closeWork}><div id="right-sidebar" class="drawer-content"><ContextPanel {sessions} {layout} {workRequest} onmessage={showMessage} inDrawer onclose={closeWork} /></div></Modal>{/if}
{#if palette}<CommandPalette {sessions} roster={agentRoster} onclose={() => palette = false} onselect={showSession} onagent={(name) => void showAgents(name)} onskill={(name) => void showSkills(name)} ondestination={selectDestination} />{/if}
{#if removal}
  <dialog bind:this={removalDialog} class="confirm-card" role="alertdialog" aria-labelledby={removal.deleteSession ? 'removal-title' : undefined} aria-label={removal.deleteSession ? undefined : 'Clear conversation'} aria-describedby="removal-description" oncancel={(event) => { event.preventDefault(); closeRemoval(); }}>
    <h3 id="removal-title">{removal.deleteSession ? 'Delete this session?' : 'Clear this conversation?'}</h3>
    <p id="removal-description" class="muted">{removal.deleteSession
      ? `“${removal.title}”, its messages, and all its execution history will be permanently deleted. Workspace files and other conversations stay available.`
      : 'All messages in this session will be permanently deleted from your local database. This cannot be undone.'}</p>
    {#if removalError}<p role="alert">{removalError}</p>{/if}
    <div class="confirm-actions">
      <button class="cancel" disabled={removing} onclick={closeRemoval}>Cancel</button>
      <button class="danger" disabled={removing} onclick={confirmRemoval}>{removal.deleteSession ? 'Delete session' : 'Clear everything'}</button>
    </div>
  </dialog>
{/if}
{#if settings}<Settings {appearance} initialSection={settingsSection} onsetup={openOnboarding} onclose={() => settings = false} />{/if}

<style>
  /* The layout store supplies the panel tracks and retains a flexible centre. */
  .workspace { flex: 1; min-height:0; height: auto; overflow: clip; display: grid; background: var(--ds-color-background); color: var(--ds-color-text); }
  @media (prefers-reduced-motion: no-preference) {
    .workspace:not(.dragging) {
      transition-property: grid-template-columns, padding-inline-end;
      transition-duration: 160ms;
      transition-timing-function: ease-out;
    }
  }
  .work-label { display: none; }
  @media (min-width: 1000px) {
    .work-toggle {
      inline-size: auto; gap: var(--ds-space-1); padding-inline: var(--ds-space-2);
      background: var(--ds-color-hover); border: 1px solid var(--ds-color-workspace-outline); font-size: var(--ds-font-caption);
    }
    .work-toggle:hover { background: var(--ds-color-accent-soft); }
    .work-label { display: inline; }
  }
  .workspace.setup-hidden{display:none;}
  .workspace.dragging { cursor: col-resize; user-select: none; }
  .left-panel, .right-panel, .main-column { min-width: 0; min-height: 0; }
  .left-panel, .right-panel { position: relative; }
  .sidebar-region { height: 100%; }
  .main-column {
    --ds-measure-chat: 42rem;
    --chat-leading-inset: max(3.25rem, calc((100% - var(--ds-measure-chat)) / 2));
    --chat-trailing-inset: max(var(--ds-space-4), calc((100% - var(--ds-measure-chat)) / 2));
    display: flex; flex-direction: column;
  }
  .workspace-header { display: flex; align-items: center; gap: var(--ds-space-2); height: 48px; flex-shrink: 0; padding-inline: var(--ds-space-2) var(--ds-space-4); border-bottom: 1px solid var(--ds-color-workspace-outline); }
  .chat-actions { position: relative; }
  .chat-actions summary { list-style: none; cursor: pointer; }
  .chat-actions summary::-webkit-details-marker { display: none; }
  .chat-action-menu { position: absolute; z-index: 25; inset-block-start: calc(100% + 4px); inset-inline-end: 0; display: grid; padding: var(--ds-space-1); border-radius: var(--ds-radius-control); background: var(--ds-color-surface-raised); box-shadow: var(--ds-shadow-popover); }
  .chat-action { text-align: start; padding: var(--ds-space-2) var(--ds-space-3); white-space: nowrap; border-radius: var(--ds-radius-control); color: var(--ds-color-danger-text); }
  .chat-action.pin-action { color: var(--ds-color-text); }
  .chat-action.pin-action:hover { background: var(--ds-color-hover); }
  .chat-action:hover { background: var(--ds-color-danger-soft); }
  .header-actions { margin-inline-start: auto; display: flex; align-items:center; flex:none; gap: var(--ds-space-1); }
  .thread-heading { display: grid; gap: 2px; min-width: 0; flex: 1; }
  .thread-heading > * { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
  .thread-heading strong { font-size: var(--ds-font-control); font-weight: 650; }
  .thread-heading span { color: var(--ds-color-muted); font-size: var(--ds-font-caption); }
  .workspace-header.thread-header {
    display: grid; grid-template-columns: var(--chat-leading-inset) minmax(0, 1fr) auto;
    gap: 0; padding: 0;
  }
  .thread-header > .icon-button { justify-self: start; margin-inline-start: var(--ds-space-2); }
  .thread-header .header-actions { margin-inline: 0 var(--ds-space-4); }
  main { flex: 1; min-height: 0; outline: none; }
  .chat-host { height: 100%; min-height: 0; }
  .editing-chat { position: relative; }
  .chat-editor { position: absolute; inset: 0; z-index: 30; background: var(--ds-color-background); }
  .route-error { padding: var(--ds-space-6); }
  .drawer-content { height: 100%; }
  @media (max-width: 767px) {
    .workspace-header { padding: 0 var(--ds-space-2); gap: var(--ds-space-1); }
    .workspace-header .icon-button { width: var(--ds-control-compact); }
    .thread-heading span { display: none; }
    .thread-header .header-actions { margin-inline-end: var(--ds-space-2); }
  }
  .botworks-shell { height:var(--workspace-visible-height,100dvh); width:100%; display:flex; flex-direction:column; background:var(--ds-color-background); position:relative; overflow:hidden; }
  .botworks-shell:not(.native-window)[data-window-mode='focus'] { width:min(560px,100%);height:min(680px,100dvh);margin:auto; }
  .botworks-shell:not(.native-window)[data-window-mode='pocket'] { width:min(450px,100%);height:min(104px,100dvh);margin:auto; }
  .botworks-shell:not(.native-window)[data-window-mode='monitor'] { width:min(390px,100%);height:min(210px,100dvh);margin:auto; }
  .compact-mode { grid-template-columns:minmax(0,1fr)!important; }
  .main-column { --ds-measure-chat:100%; --chat-leading-inset:25px; --chat-trailing-inset:25px; }
  .workspace-header.thread-header { display:flex; height:67.5px; gap:8px; padding:13px 22px; border-color:var(--ds-color-border-subtle); }
  .thread-header > .icon-button { margin:0; }
  .thread-heading strong { font-size:calc(16px * var(--ds-type-scale)); }
  .thread-heading span { font-size:calc(11px * var(--ds-type-scale)); }
  .thread-header .header-actions { margin:0; }
  .work-toggle { min-height:34px; width:auto; border:1px solid var(--ds-color-border); background:transparent; padding:0 10px; }
  .work-label { display:inline; font-size:calc(12px * var(--ds-type-scale)); }
  [data-window-mode='focus'] .main-column { --chat-leading-inset:22px; --chat-trailing-inset:22px; }
  [data-window-mode='focus'] .workspace-header.thread-header { height:65.5px;padding:12px 18px; }
  [data-window-mode='pocket'] .workspace-header,[data-window-mode='monitor'] .workspace-header { display:none; }
  .native-resize { position:absolute;z-index:35;touch-action:none; }
  .native-resize[data-edge='n'],.native-resize[data-edge='s'] { height:4px;inset-inline:8px;cursor:ns-resize; }
  .native-resize[data-edge='n'] { top:0 }.native-resize[data-edge='s'] { bottom:0 }
  .native-resize[data-edge='w'],.native-resize[data-edge='e'] { width:4px;inset-block:8px;cursor:ew-resize; }
  .native-resize[data-edge='w'] { left:0 }.native-resize[data-edge='e'] { right:0 }
  .native-resize:is([data-edge='ne'],[data-edge='nw'],[data-edge='se'],[data-edge='sw']) { width:8px;height:8px; }
  .native-resize[data-edge='ne'] { top:0;right:0;cursor:nesw-resize }.native-resize[data-edge='nw'] { top:0;left:0;cursor:nwse-resize }
  .native-resize[data-edge='se'] { bottom:0;right:0;cursor:nwse-resize }.native-resize[data-edge='sw'] { bottom:0;left:0;cursor:nesw-resize }
  @media(max-width:1000px) { .main-column { --chat-leading-inset:16px; --chat-trailing-inset:16px; } .workspace-header.thread-header { padding-inline:16px; } }
  @media(max-width:460px) { .workspace-header.thread-header { padding:10px 12px; } .main-column { --chat-leading-inset:13px; --chat-trailing-inset:13px; } }
  .agent-context-button{display:block;max-width:100%;text-align:left;padding:0;color:var(--ds-color-muted);font-size:calc(11px * var(--ds-type-scale));line-height:1.5;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
  .agent-context-button:hover{text-decoration:underline}
  .workspace-header.thread-header{position:relative}
  @media(max-width:800px), (max-width:1000px) and (max-height:500px) {
    .botworks-shell:not(.native-window)[data-window-mode='workbench'] :global(.workspace-brand) { display:none; }
    .workspace-header,.workspace-header.thread-header { min-height:56px;height:auto;padding:6px 10px;gap:4px; }
    .workspace-header > .icon-button,.workspace-header .chat-actions > .icon-button { flex:0 0 44px;width:44px;height:44px; }
    .workspace-header .work-toggle { display:flex;align-items:center;justify-content:center;flex:none;width:auto;min-width:44px;min-height:44px;height:44px;padding-inline:9px;gap:5px; }
    .work-toggle :global(svg) { flex:none; }
    .work-label { white-space:nowrap; }
    .thread-heading { flex:1 1 0;min-width:0; }
    .thread-heading > strong { white-space:nowrap;text-overflow:ellipsis;overflow:hidden; }
    .agent-context-button { min-height:24px; }
    .thread-header .header-actions { margin:0;gap:2px; }
    .chat-action { min-height:44px; }
  }

</style>
