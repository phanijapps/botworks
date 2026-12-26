// The appearance store (workspace-themes design.md "The scheme model"),
// app-owned like the layout store: the chosen theme and scheme preference,
// the resolved scheme (System follows the OS), and the effect that writes
// the registry's colours onto <html> before first paint. The daemon remembers
// the preference (ui-preferences); the shell writes no browser storage.
import { applyColours, DEFAULT_THEME, THEMES, type Scheme, type SchemeChoice, type ThemeId } from '../shared/styles/themes.ts';

export type { Scheme, SchemeChoice, ThemeId };
/** The persisted appearance — the contract's `appearance` block. */
export type AppearanceSnapshot = { theme: ThemeId; scheme: SchemeChoice };

export function createAppearance() {
  const media = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;
  let theme = $state<ThemeId>(DEFAULT_THEME);
  let scheme = $state<SchemeChoice>('system');
  // Fields changed by the user since this store was created — the load's
  // restore() never writes these, whatever their current value.
  const touched = new Set<keyof AppearanceSnapshot>();
  let systemDark = $state(media?.matches ?? false);

  // System follows the OS live; an explicit choice ignores it.
  $effect(() => {
    if (!media) return;
    const onChange = (event: MediaQueryListEvent) => (systemDark = event.matches);
    media.addEventListener('change', onChange);
    return () => media.removeEventListener('change', onChange);
  });

  const schemeResolved = $derived<Scheme>(scheme === 'system' ? (systemDark ? 'dark' : 'light') : scheme);

  // The one place colours are applied: inline on <html> (overriding the
  // Graphite first-paint fallback in tokens.css), before the browser paints.
  $effect(() => {
    const id = theme;
    const variant = schemeResolved;
    const values = applyColours(document.documentElement, id, variant);
    document.documentElement.dataset.theme = id;
    document.documentElement.dataset.scheme = variant;
    document.querySelector('meta[name="theme-color"]')?.setAttribute('content', values['--ds-color-background']);
  });

  // --- Persistence (ui-preferences) -----------------------------------
  const snapshot = $derived.by<AppearanceSnapshot>(() => ({ theme, scheme }));
  /** Apply stored preferences ONCE at start: a value the user already
   *  changed from its default is left alone; a theme slug the registry
   *  does not know falls back to the default (D-P3). */
  function normalized(stored: Partial<AppearanceSnapshot> | undefined): AppearanceSnapshot {
    return {
      theme: stored?.theme && THEMES.some((t) => t.id === stored.theme) ? stored.theme : DEFAULT_THEME,
      scheme: stored?.scheme ?? 'system',
    };
  }
  function restore(stored: Partial<AppearanceSnapshot> | undefined): void {
    const want = normalized(stored);
    if (!touched.has('theme')) theme = want.theme;
    if (!touched.has('scheme')) scheme = want.scheme;
  }

  return {
    get snapshot() { return snapshot; },
    normalized,
    restore,
    get theme() { return theme; },
    set theme(value: ThemeId) { theme = value; touched.add('theme'); },
    get scheme() { return scheme; },
    set scheme(value: SchemeChoice) { scheme = value; touched.add('scheme'); },
    /** The variant actually shown (light/dark). */
    get resolved() { return schemeResolved; },
    /** The header toggle: flip the shown variant and make it the explicit choice. */
    toggleScheme() { scheme = schemeResolved === 'dark' ? 'light' : 'dark'; touched.add('scheme'); },
    reset() { theme = DEFAULT_THEME; scheme = 'system'; touched.add('theme'); touched.add('scheme'); },
  };
}

export type Appearance = ReturnType<typeof createAppearance>;
