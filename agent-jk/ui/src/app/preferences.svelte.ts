// The preferences coordinator (ui-preferences): the daemon remembers the
// shell's PREFERRED layout and appearance (`~/.zbot/config/ui.yaml` over
// GET/PUT /api/ui/preferences). This store loads them once at start — the
// stores' restore() writes only UNTOUCHED fields, so a user action that
// raced the answer is kept (and, differing from the daemon's document, is
// saved) — and saves the merged snapshot on change: debounced 400 ms and
// coalesced (one PUT in flight, at most one more behind it), flushed on
// pagehide with keepalive. Nothing is saved before the load settles (a PUT
// racing the GET could overwrite the stored file with defaults), nothing
// when the snapshot equals what the daemon last confirmed, and a change
// that is undone before the debounce fires is never sent at all. A failed
// PUT is silent: a preference is a convenience, never data. No browser
// storage.
//
// Write order is clock-free: the GET reserves this page an `epoch` (the
// daemon's monotonic counter), every send carries it with a strictly
// increasing `seq`, and the daemon accepts a write only when (epoch, seq)
// beats the last accepted pair — so the pagehide flush (a later seq) always
// wins over an older PUT of this page that the daemon already received,
// and a page loaded later (a higher epoch) always outranks an older page.
import { getUiPreferences, putUiPreferences, type UiPreferences, type UiPreferencesPut } from '../shared/api/client';
import type { Appearance, AppearanceSnapshot } from './appearance.svelte';
import type { Layout, LayoutSnapshot } from './layout.svelte';

const DEBOUNCE_MS = 400;

/** The stores' snapshots → the contract's document (full replace). */
export function toDocument(layout: LayoutSnapshot, appearance: AppearanceSnapshot): UiPreferences {
  return {
    layout: {
      left_mode: layout.leftMode,
      left_width: layout.leftWidth,
      left_last_shown: layout.leftLastShown,
      right_mode: layout.rightMode,
      right_width: layout.rightWidth,
      right_tab: layout.rightTab,
    },
    appearance: { theme: appearance.theme, scheme: appearance.scheme },
  };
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
        }
      : undefined,
    appearance: doc.appearance
      ? { theme: doc.appearance.theme as AppearanceSnapshot['theme'] | undefined, scheme: doc.appearance.scheme ?? undefined }
      : undefined,
  };
}

export function createPreferences(layout: Layout, appearance: Appearance) {
  let settled = $state(false); // the load answered (or failed) — saving is allowed after this
  let available = $state(false); // the daemon answered the load — saves are attempted only then
  let lastSynced: string | null = null; // the document the daemon last confirmed, as a FULL document
  let timer: ReturnType<typeof setTimeout> | null = null;
  let pending: UiPreferences | null = null; // the newest unsaved document
  let inFlight: AbortController | null = null;
  let inFlightDoc: UiPreferences | null = null; // what the outstanding PUT may commit (without its write pair)
  // This page's write pair: `epoch` reserved by the daemon on load, `seq`
  // incremented on every send.
  let epoch = 0;
  let seq = 0;

  function cancelPending() {
    if (timer !== null) clearTimeout(timer);
    timer = null;
    pending = null;
  }


  async function load() {
    const stored = await getUiPreferences();
    if (stored) {
      const { layout: l, appearance: a } = fromDocument(stored);
      layout.restore(l);
      appearance.restore(a);
      // What the daemon has, normalised to the full shape the shell sends:
      // a later snapshot is compared against THIS, so a user change that
      // raced the load — which restore() left in place — differs from it
      // and is saved, while an untouched partial document is never rewritten.
      lastSynced = JSON.stringify(toDocument(layout.normalized(l), appearance.normalized(a)));
      epoch = stored.epoch ?? 0;
    }
    available = stored !== null && epoch >= 1; // no epoch (no answer, or an old daemon) → nothing to send
    settled = true;
  }

  /** One PUT; `keepalive` for the unload-safe flush. When it completes
   *  and a newer document waited behind it, that one goes out at once (it
   *  already waited out its debounce). */
  /** One PUT; `keepalive` for the unload-safe flush. Every document
   *  carries this page's next (epoch, seq) — the daemon rejects a pair
   *  that does not beat the last accepted write, so an aborted PUT that
   *  already arrived cannot overtake the pagehide flush (a later seq).
   *  When the PUT completes and a newer document waited behind it —
   *  including a reversal back to the confirmed state, which still differs
   *  from what this PUT may have committed — that one goes out at once (it
   *  already waited out its debounce). */
  async function send(plain: UiPreferences, keepalive: boolean): Promise<void> {
    const controller = new AbortController();
    const doc: UiPreferencesPut = { ...plain, epoch, seq: ++seq };
    inFlight = controller;
    inFlightDoc = plain;
    const saved = await putUiPreferences(doc, keepalive, controller.signal);
    if (inFlight === controller) {
      inFlight = null;
      inFlightDoc = null;
    }
    if (saved) lastSynced = JSON.stringify(plain); // the confirmed document, without its write pair, like the snapshots
    // A document that waited behind this PUT (the user reversed while it
    // was in flight — back to the confirmed state, which still differs
    // from what this PUT may have committed) goes out now.
    if (!keepalive && inFlight === null && timer === null && pending !== null) {
      const next = pending;
      pending = null;
      if (JSON.stringify(next) !== lastSynced) void send(next, false);
    }
  }

  // One load at start.
  $effect(() => {
    if (settled) return;
    void load();
  });

  // Save on change, after the load settled, only while the document
  // differs from what the daemon will hold once the outstanding PUT (if
  // any) has committed; debounced and coalesced. Returning to the
  // confirmed document cancels a pending save (an undone change is never
  // sent) — unless a PUT is in flight with a different document, in which
  // case the reversal must still be sent after it.
  $effect(() => {
    if (!settled || !available) return; // offline: nothing is attempted, nothing is lost
    const doc = toDocument(layout.snapshot, appearance.snapshot);
    const compareTo = inFlightDoc ? JSON.stringify(inFlightDoc) : lastSynced;
    if (JSON.stringify(doc) === compareTo) {
      cancelPending();
      return;
    }
    pending = doc;
    // Trailing debounce: every change restarts the window, so a drag or a
    // burst of toggles saves once, 400 ms after the LAST change.
    if (timer !== null) clearTimeout(timer);
    timer = setTimeout(() => {
      timer = null;
      if (inFlight !== null) return; // `pending` waits behind the PUT in flight; send() drains it
      const next = pending;
      pending = null;
      if (next) void send(next, false);
    }, DEBOUNCE_MS);
  });

  // A pending save survives the page going away — as an unload-safe
  // (keepalive) request. It is sent even if an ordinary PUT is still in
  // flight (that one is aborted first) and even when the snapshot equals
  // the CONFIRMED document if the in-flight PUT carries a different one:
  // the user reversed while it was in flight, and the daemon would end on
  // the undone state. The flush's seq is later than the in-flight PUT's,
  // so the daemon rejects the older document if it still arrives.
  $effect(() => {
    const onHide = () => {
      const doc = toDocument(layout.snapshot, appearance.snapshot);
      const differsFromInFlight = inFlightDoc !== null && JSON.stringify(doc) !== JSON.stringify(inFlightDoc);
      if (timer === null && pending === null && !differsFromInFlight) return;
      cancelPending();
      inFlight?.abort();
      inFlight = null;
      inFlightDoc = null;
      if (JSON.stringify(doc) === lastSynced && !differsFromInFlight) return;
      void send(doc, true);
    };
    window.addEventListener('pagehide', onHide);
    return () => window.removeEventListener('pagehide', onHide);
  });
}
