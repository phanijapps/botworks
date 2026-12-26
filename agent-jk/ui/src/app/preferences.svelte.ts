// Restore both preference sections together and save them independently.
import { getUiPreferences, putUiSection, type UiPreferences } from '../shared/api/client';
import type { Appearance, AppearanceSnapshot } from './appearance.svelte';
import type { Layout, LayoutSnapshot } from './layout.svelte';

const DEBOUNCE_MS = 400;

/** The stores' snapshots → the contract's document (full replace). */
function toLayout(layout: LayoutSnapshot): NonNullable<UiPreferences['layout']> {
  return {
    left_mode: layout.leftMode,
    left_width: layout.leftWidth,
    left_last_shown: layout.leftLastShown,
    right_mode: layout.rightMode,
    right_width: layout.rightWidth,
    right_tab: layout.rightTab,
    ...(layout.pinnedSessions?.length ? { pinned_sessions: layout.pinnedSessions } : {}),
    ...(layout.recentChatModels?.length ? { recent_chat_models: layout.recentChatModels } : {}),
    ...(layout.chatModelPreferences?.length ? { chat_model_preferences: layout.chatModelPreferences } : {}),
    ...(layout.chatReasoningPreferences?.length ? { chat_reasoning_preferences: layout.chatReasoningPreferences } : {}),
  };
}

function toAppearance(appearance: AppearanceSnapshot): NonNullable<UiPreferences['appearance']> {
  return { theme: appearance.theme, scheme: appearance.scheme, font_family: appearance.fontFamily, font_size: appearance.fontSize, ...(appearance.composerAnimation === false ? {composer_animation:false} : {}) };
}

/** The contract's document → the stores' snapshots (absent = undefined). */
export function fromDocument(doc: UiPreferences): { layout?: Partial<LayoutSnapshot>; appearance?: Partial<AppearanceSnapshot> } {
  return {
    layout: doc.layout
      ? {
          leftMode: doc.layout.left_mode ?? undefined,
          leftWidth: doc.layout.left_width ?? undefined,
          leftLastShown: doc.layout.left_last_shown ?? undefined,
          rightMode: doc.layout.right_mode ?? undefined,
          rightWidth: doc.layout.right_width ?? undefined,
          rightTab: doc.layout.right_tab ?? undefined,
          pinnedSessions: doc.layout.pinned_sessions,
          recentChatModels: doc.layout.recent_chat_models,
          chatReasoningPreferences: doc.layout.chat_reasoning_preferences,
          chatModelPreferences: doc.layout.chat_model_preferences,
        }
      : undefined,
    appearance: doc.appearance
      ? { theme: doc.appearance.theme ?? undefined, scheme: doc.appearance.scheme ?? undefined, fontFamily: doc.appearance.font_family, fontSize: doc.appearance.font_size, composerAnimation: doc.appearance.composer_animation }
      : undefined,
  };
}

export function createPreferences(layout: Layout, appearance: Appearance) {
  let ready = $state(false);
  let status = $state<"loading" | "ready" | "unavailable">("loading");
  let epoch = 0;
  let seq = 0;
  const stamp = () => ({ epoch, seq: ++seq });
  const layoutWriter = createSectionWriter(
    () => ready, () => toLayout(layout.snapshot),
    (value, keepalive, signal) => putUiSection('layout', { ...stamp(), layout: value }, keepalive, signal),
  );
  const appearanceWriter = createSectionWriter(
    () => ready, () => toAppearance(appearance.snapshot),
    (value, keepalive, signal) => putUiSection('appearance', { ...stamp(), appearance: value }, keepalive, signal),
  );

  void getUiPreferences().then((stored) => {
    if (!stored?.epoch) { status = "unavailable"; return; }
    const { layout: storedLayout, appearance: storedAppearance } = fromDocument(stored);
    layoutWriter.restore(toLayout(layout.normalized(storedLayout)));
    appearanceWriter.restore(toAppearance(appearance.normalized(storedAppearance)));
    layout.restore(storedLayout);
    appearance.restore(storedAppearance);
    epoch = stored.epoch;
    ready = true;
    status = "ready";
  });
  return { get status() { return status; } };
}

function createSectionWriter<T>(
  ready: () => boolean,
  snapshot: () => T,
  put: (value: T, keepalive: boolean, signal: AbortSignal) => Promise<unknown>,
) {
  let confirmed = '';
  let timer: ReturnType<typeof setTimeout> | undefined;
  let pending: T | undefined;
  let flight: { controller: AbortController; encoded: string } | undefined;
  const encode = (value: T) => JSON.stringify(value);

  function cancelPending() {
    clearTimeout(timer);
    timer = undefined;
    pending = undefined;
  }

  async function send(value: T, keepalive: boolean) {
    const request = { controller: new AbortController(), encoded: encode(value) };
    flight = request;
    const saved = await put(value, keepalive, request.controller.signal);
    if (flight !== request) return;
    flight = undefined;
    if (saved) confirmed = request.encoded;
    if (!keepalive && timer === undefined && pending !== undefined) {
      const next = pending;
      pending = undefined;
      if (encode(next) !== confirmed) void send(next, false);
    }
  }

  $effect(() => {
    if (!ready()) return;
    const value = snapshot();
    if (encode(value) === (flight?.encoded ?? confirmed)) {
      cancelPending();
      return;
    }
    clearTimeout(timer);
    pending = value;
    timer = setTimeout(() => {
      timer = undefined;
      if (flight || pending === undefined) return;
      const next = pending;
      pending = undefined;
      void send(next, false);
    }, DEBOUNCE_MS);
  });

  $effect(() => {
    const onHide = () => {
      if (!ready()) return;
      const value = snapshot();
      const reversal = flight !== undefined && encode(value) !== flight.encoded;
      if (pending === undefined && !reversal) return;
      cancelPending();
      flight?.controller.abort();
      flight = undefined;
      if (encode(value) !== confirmed || reversal) void send(value, true);
    };
    window.addEventListener('pagehide', onHide);
    return () => {
      window.removeEventListener('pagehide', onHide);
      cancelPending();
      flight?.controller.abort();
    };
  });

  return { restore: (value: T) => { confirmed = encode(value); } };
}
