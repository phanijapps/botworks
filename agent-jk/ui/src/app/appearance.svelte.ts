// The appearance store (workspace-themes design.md "The scheme model"),
// app-owned like the layout store: the chosen theme and scheme preference,
// the resolved scheme (System follows the OS), and the effect that writes
// the registry's colours onto <html> before first paint. The daemon remembers
// the preference (ui-preferences); the shell writes no browser storage.
import { applyColours, DEFAULT_THEME, themeById, type Scheme, type SchemeChoice, type ThemeId } from '../shared/styles/themes.ts';

import { DEFAULT_FONT, DEFAULT_FONT_SIZE, resolveFont, type FontFamily, type FontSize } from '../shared/styles/fonts';

export type { Scheme, SchemeChoice, ThemeId };
/** The persisted appearance — the contract's `appearance` block. */
export type AppearanceSnapshot = { theme: string; scheme: SchemeChoice; fontFamily: string; fontSize: FontSize; composerAnimation?: boolean };

export function createAppearance() {
  const media = typeof matchMedia === 'function' ? matchMedia('(prefers-color-scheme: dark)') : null;
  let savedTheme = $state<string>(DEFAULT_THEME);
  const theme = $derived(themeById(savedTheme).id);
  let scheme = $state<SchemeChoice>('system'); // the default follows the OS (the Settings' first choice; 22 workspace-themes specs pin it) — a fresh shell pinned LIGHT from the first commit and nobody ran them
  let savedFont = $state<string>(DEFAULT_FONT);
  const fontFamily = $derived(resolveFont(savedFont));
  let fontSize = $state<FontSize>(DEFAULT_FONT_SIZE);
  let composerAnimation = $state(true);
  $effect(() => {
    document.documentElement.dataset.fontFamily = fontFamily;
    document.documentElement.dataset.fontSize = fontSize;
  });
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
  const snapshot = $derived.by<AppearanceSnapshot>(() => ({ theme: savedTheme, scheme, fontFamily: savedFont, fontSize, ...(composerAnimation ? {} : {composerAnimation: false}) }));
  // Preserve newer theme IDs in preferences while the rendered theme uses
  // the local fallback. Only an explicit theme choice replaces the saved ID.
  function normalized(stored: Partial<AppearanceSnapshot> | undefined): AppearanceSnapshot {
    return {
      theme: stored?.theme ?? DEFAULT_THEME,
      scheme: stored?.scheme ?? 'system',
      fontFamily: stored?.fontFamily ?? DEFAULT_FONT,
      fontSize: stored?.fontSize ?? DEFAULT_FONT_SIZE,
      ...(stored?.composerAnimation === false ? {composerAnimation: false} : {}),
    };
  }
  function restore(stored: Partial<AppearanceSnapshot> | undefined): void {
    const want = normalized(stored);
    if (!touched.has('theme')) savedTheme = want.theme;
    if (!touched.has('scheme')) scheme = want.scheme;
    if (!touched.has('fontFamily')) savedFont = want.fontFamily;
    if (!touched.has('fontSize')) fontSize = want.fontSize;
    if (!touched.has('composerAnimation')) composerAnimation = want.composerAnimation ?? true;
  }

  return {
    get snapshot() { return snapshot; },
    normalized,
    restore,
    get theme() { return theme; },
    set theme(value: ThemeId) { savedTheme = value; touched.add('theme'); },
    get scheme() { return scheme; },
    set scheme(value: SchemeChoice) { scheme = value; touched.add('scheme'); },
    /** The variant actually shown (light/dark). */
    get resolved() { return schemeResolved; },
    /** The header toggle: flip the shown variant and make it the explicit choice. */
    toggleScheme() { scheme = schemeResolved === 'dark' ? 'light' : 'dark'; touched.add('scheme'); },
    get fontFamily() { return fontFamily; },
    set fontFamily(value: FontFamily) { savedFont = value; touched.add('fontFamily'); },
    get fontSize() { return fontSize; },
    set fontSize(value: FontSize) { fontSize = value; touched.add('fontSize'); },
    get composerAnimation() { return composerAnimation; },
    set composerAnimation(value: boolean) { composerAnimation = value; touched.add("composerAnimation"); },
    reset() {
      savedTheme = DEFAULT_THEME;
      scheme = 'system';
      savedFont = DEFAULT_FONT;
      fontSize = DEFAULT_FONT_SIZE;
      composerAnimation = true;
      for (const key of ['theme', 'scheme', 'fontFamily', 'fontSize', 'composerAnimation'] as const) touched.add(key);
    },
  };
}

export type Appearance = ReturnType<typeof createAppearance>;
