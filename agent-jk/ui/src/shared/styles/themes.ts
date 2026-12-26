// The theme registry (workspace-themes design.md): ONE source of truth for
// every colour the shell renders. A theme is two OKLCH ramps — a neutral
// ramp (hue + chroma; every step exists because a role consumes it) and an
// accent — plus the shared status ramps. `resolved()` maps roles to concrete
// colours per theme × scheme; the appearance store writes that map onto
// <html>, and the unit tests measure every pair in it. Nothing else in src/
// may hold a literal colour (tests/unit/no-literal-colours.test.ts).
import { contrast, hueDistance, oklch, type Oklch } from './palette.ts';

export type Scheme = 'light' | 'dark';
/** The user's scheme preference: follow the OS, or an explicit variant. */
export type SchemeChoice = 'system' | Scheme;
export type ThemeId = 'graphite' | 'violet' | 'amber' | 'teal' | 'high-contrast';

/** Neutral ramp steps by lightness (OKLCH L); the names are the L × 1000. */
const NEUTRAL_L = { 0: 0, 160: 0.16, 200: 0.2, 240: 0.24, 270: 0.27, 320: 0.32, 510: 0.51, 580: 0.58, 700: 0.7, 770: 0.77, 940: 0.94, 980: 0.98, 1000: 1 } as const;
type Step = keyof typeof NEUTRAL_L;

/** Which neutral step each role uses, per scheme. Standard themes. */
const ROLES = {
  light: { background: 1000, sidebar: 980, surface: 1000, hover: 940, field: 980, border: 940, borderStrong: 580, muted: 510, text: 200, primary: 200, primaryHover: 320, onPrimary: 1000, bubble: 980 },
  dark: { background: 200, sidebar: 160, surface: 240, hover: 270, field: 160, border: 320, borderStrong: 700, muted: 770, text: 980, primary: 980, primaryHover: 1000, onPrimary: 200, bubble: 270 },
} as const satisfies Record<Scheme, Record<string, Step>>;

/** High Contrast: pure black and white; every boundary is the text colour. */
const ROLES_HIGH_CONTRAST = {
  light: { background: 1000, sidebar: 1000, surface: 1000, hover: 940, field: 1000, border: 0, borderStrong: 0, muted: 0, text: 0, primary: 0, primaryHover: 160, onPrimary: 1000, bubble: 940 },
  dark: { background: 0, sidebar: 0, surface: 0, hover: 240, field: 0, border: 1000, borderStrong: 1000, muted: 1000, text: 1000, primary: 1000, primaryHover: 980, onPrimary: 0, bubble: 240 },
} as const satisfies Record<Scheme, Record<string, Step>>;

type AccentVariant = { primary: Oklch; hover: Oklch; soft: Oklch; text: Oklch; on: 'ink' | 'paper' };
export type Theme = {
  id: ThemeId;
  label: string;
  description: string;
  neutral: { hue: number; chroma: number };
  /** 'ink' = the accent is the neutral text colour (Graphite, High Contrast). */
  accent: 'ink' | Record<Scheme, AccentVariant>;
  highContrast?: boolean;
};

/** The status ramps are shared by every theme (one colour, one meaning).
 *  `*-text` steps are the ones that carry text (the ward name, the danger
 *  copy) — darker/lighter than the graphic steps so they hold 4.5:1 on
 *  every surface; High Contrast uses the `hc` set for 7:1. */
type StatusSet = {
  success: string; successText: string;
  /** `warning` is the middle step between fine and failing: a context
   *  meter past its reclaim target but under the limit, a budget filling
   *  up. Amber (H 70) sits ≥ 15° from success, danger and focus. */
  warning: string; warningText: string;
  danger: string; dangerText: string; dangerSoft: string; focus: string;
  /** The label on a filled danger button (its fill is `dangerText`). */
  onDanger: string;
};
const STATUS: Record<Scheme, StatusSet> = {
  light: { success: oklch({ L: 0.6, C: 0.14, H: 152 }), successText: oklch({ L: 0.48, C: 0.13, H: 152 }), warning: oklch({ L: 0.6, C: 0.14, H: 68 }), warningText: oklch({ L: 0.42, C: 0.12, H: 65 }), danger: oklch({ L: 0.55, C: 0.19, H: 27 }), dangerText: oklch({ L: 0.5, C: 0.19, H: 27 }), dangerSoft: oklch({ L: 0.96, C: 0.02, H: 27 }), focus: '#2563eb', onDanger: oklch({ L: 1, C: 0, H: 0 }) },
  dark: { success: oklch({ L: 0.75, C: 0.15, H: 152 }), successText: oklch({ L: 0.75, C: 0.15, H: 152 }), warning: oklch({ L: 0.8, C: 0.15, H: 75 }), warningText: oklch({ L: 0.82, C: 0.12, H: 75 }), danger: oklch({ L: 0.7, C: 0.16, H: 27 }), dangerText: oklch({ L: 0.7, C: 0.16, H: 27 }), dangerSoft: oklch({ L: 0.3, C: 0.06, H: 27 }), focus: '#93c5fd', onDanger: oklch({ L: 0.2, C: 0, H: 0 }) },
};
const STATUS_HIGH_CONTRAST: Record<Scheme, StatusSet> = {
  light: { ...STATUS.light, successText: oklch({ L: 0.4, C: 0.13, H: 152 }), warningText: oklch({ L: 0.36, C: 0.12, H: 65 }), dangerText: oklch({ L: 0.42, C: 0.19, H: 27 }) },
  dark: { ...STATUS.dark, successText: oklch({ L: 0.8, C: 0.14, H: 152 }), warningText: oklch({ L: 0.9, C: 0.1, H: 75 }), dangerText: oklch({ L: 0.78, C: 0.15, H: 27 }), dangerSoft: oklch({ L: 0.2, C: 0.05, H: 27 }) },
};
/** OKLCH hues of the status colours — a theme's accent stays ≥ 15° from each. */
export const STATUS_HUES = { success: 152, warning: 70, danger: 27, focus: 262 } as const;

export const THEMES: readonly Theme[] = [
  { id: 'graphite', label: 'Graphite', description: "Today's monochrome look.", neutral: { hue: 0, chroma: 0 }, accent: 'ink' },
  { id: 'violet', label: 'Violet', description: 'Cool neutrals, a violet accent.', neutral: { hue: 290, chroma: 0.015 }, accent: {
    light: { primary: { L: 0.5, C: 0.17, H: 295 }, hover: { L: 0.44, C: 0.17, H: 295 }, soft: { L: 0.95, C: 0.03, H: 295 }, text: { L: 0.44, C: 0.17, H: 295 }, on: 'paper' },
    dark: { primary: { L: 0.72, C: 0.14, H: 295 }, hover: { L: 0.78, C: 0.13, H: 295 }, soft: { L: 0.3, C: 0.06, H: 295 }, text: { L: 0.8, C: 0.12, H: 295 }, on: 'ink' },
  } },
  { id: 'amber', label: 'Amber', description: 'Warm paper, an amber accent.', neutral: { hue: 75, chroma: 0.015 }, accent: {
    // Ink on amber in both schemes (white on amber misses 4.5:1).
    light: { primary: { L: 0.62, C: 0.14, H: 70 }, hover: { L: 0.66, C: 0.13, H: 70 }, soft: { L: 0.95, C: 0.04, H: 70 }, text: { L: 0.48, C: 0.12, H: 70 }, on: 'ink' },
    dark: { primary: { L: 0.8, C: 0.13, H: 70 }, hover: { L: 0.85, C: 0.12, H: 70 }, soft: { L: 0.3, C: 0.04, H: 70 }, text: { L: 0.82, C: 0.12, H: 70 }, on: 'ink' },
  } },
  { id: 'teal', label: 'Teal', description: 'Slate neutrals, a teal accent.', neutral: { hue: 200, chroma: 0.012 }, accent: {
    light: { primary: { L: 0.48, C: 0.1, H: 185 }, hover: { L: 0.42, C: 0.1, H: 185 }, soft: { L: 0.95, C: 0.03, H: 185 }, text: { L: 0.42, C: 0.1, H: 185 }, on: 'paper' },
    dark: { primary: { L: 0.78, C: 0.1, H: 185 }, hover: { L: 0.84, C: 0.09, H: 185 }, soft: { L: 0.28, C: 0.04, H: 185 }, text: { L: 0.85, C: 0.09, H: 185 }, on: 'ink' },
  } },
  { id: 'high-contrast', label: 'High Contrast', description: 'Pure black and white, strong boundaries.', neutral: { hue: 0, chroma: 0 }, accent: 'ink', highContrast: true },
];

export const DEFAULT_THEME: ThemeId = 'graphite';
export const themeById = (id: ThemeId): Theme => THEMES.find((t) => t.id === id) ?? THEMES[0];

function neutralStep(theme: Theme, step: Step): string {
  return oklch({ L: NEUTRAL_L[step], C: theme.neutral.chroma, H: theme.neutral.hue });
}

/** Every `--ds-*` colour/shadow custom property for a theme × scheme. */
export function resolved(themeId: ThemeId, scheme: Scheme): Record<string, string> {
  const theme = themeById(themeId);
  const roles: Record<string, Step> = { ...(theme.highContrast ? ROLES_HIGH_CONTRAST : ROLES)[scheme] };
  // A tinted page background must sit one step below white: at L = 1 the
  // gamut cannot hold chroma and a tint would clip to pure white. Cards
  // (surface) stay white so they still lift off the page.
  if (theme.neutral.chroma > 0 && scheme === 'light') roles.background = 980;
  const status = (theme.highContrast ? STATUS_HIGH_CONTRAST : STATUS)[scheme];
  const n = (step: Step) => neutralStep(theme, step);
  const out: Record<string, string> = {
    '--ds-color-background': n(roles.background),
    '--ds-color-sidebar': n(roles.sidebar),
    '--ds-color-surface': n(roles.surface),
    '--ds-color-hover': n(roles.hover),
    '--ds-color-field': n(roles.field),
    '--ds-color-border': n(roles.border),
    '--ds-color-border-strong': n(roles.borderStrong),
    '--ds-color-muted': n(roles.muted),
    '--ds-color-text': n(roles.text),
    '--ds-color-primary': n(roles.primary),
    '--ds-color-primary-hover': n(roles.primaryHover),
    '--ds-color-on-primary': n(roles.onPrimary),
    '--ds-color-bubble': n(roles.bubble),
    '--ds-color-success': status.success,
    '--ds-color-success-text': status.successText,
    '--ds-color-warning': status.warning,
    '--ds-color-warning-text': status.warningText,
    '--ds-color-danger': status.danger,
    '--ds-color-danger-text': status.dangerText,
    '--ds-color-danger-soft': status.dangerSoft,
    '--ds-color-on-danger': status.onDanger,
    '--ds-color-focus': status.focus,
    '--ds-color-overlay': scheme === 'light' ? 'rgb(0 0 0 / 0.5)' : 'rgb(0 0 0 / 0.7)',
    '--ds-shadow-popover': `0 8px 24px rgb(0 0 0 / ${scheme === 'light' ? '0.18' : '0.6'})`,
    '--ds-shadow-tooltip': `0 4px 12px rgb(0 0 0 / ${scheme === 'light' ? '0.12' : '0.5'})`,
  };
  if (theme.accent === 'ink') {
    out['--ds-color-accent'] = out['--ds-color-primary'];
    out['--ds-color-accent-hover'] = out['--ds-color-primary-hover'];
    out['--ds-color-accent-soft'] = out['--ds-color-hover'];
    out['--ds-color-accent-text'] = out['--ds-color-text'];
    out['--ds-color-on-accent'] = out['--ds-color-on-primary'];
  } else {
    const a = theme.accent[scheme];
    out['--ds-color-accent'] = oklch(a.primary);
    out['--ds-color-accent-hover'] = oklch(a.hover);
    out['--ds-color-accent-soft'] = oklch(a.soft);
    out['--ds-color-accent-text'] = oklch(a.text);
    // 'ink' = the dark neutral (the label is dark on a light accent, in both schemes).
    out['--ds-color-on-accent'] = a.on === 'ink' ? n(200) : n(1000);
    // D-T6: for a coloured theme the filled emphasis IS the accent — the
    // user bubble, Send, the active-row stripe — so the primary family
    // mirrors the accent family and every `primary`/`on-primary` consumer
    // renders a measured pair.
    out['--ds-color-primary'] = out['--ds-color-accent'];
    out['--ds-color-primary-hover'] = out['--ds-color-accent-hover'];
    out['--ds-color-on-primary'] = out['--ds-color-on-accent'];
  }
  return out;
}

/** Write a theme × scheme onto an element (the appearance store does this
 *  on <html> before first paint; tokens.css carries Graphite as the static
 *  first-paint fallback). Returns the values written. */
export function applyColours(root: HTMLElement, themeId: ThemeId, scheme: Scheme): Record<string, string> {
  const values = resolved(themeId, scheme);
  for (const [prop, value] of Object.entries(values)) root.style.setProperty(prop, value);
  return values;
}

/** Swatches for the theme picker: the roles a theme visibly colours. */
export function swatches(themeId: ThemeId, scheme: Scheme): { label: string; value: string }[] {
  const v = resolved(themeId, scheme);
  return [
    { label: 'Background', value: v['--ds-color-background'] },
    { label: 'Sidebar', value: v['--ds-color-sidebar'] },
    { label: 'Surface', value: v['--ds-color-surface'] },
    { label: 'Accent', value: v['--ds-color-accent'] },
    { label: 'Text', value: v['--ds-color-text'] },
  ];
}

/** Hue distance between a theme's accent and the status colours (≥ 15° required). */
export function accentHueDistances(themeId: ThemeId): { success: number; danger: number; focus: number } {
  const theme = themeById(themeId);
  const hue = theme.accent === 'ink' ? theme.neutral.hue : theme.accent.light.primary.H;
  return { success: hueDistance(hue, STATUS_HUES.success), danger: hueDistance(hue, STATUS_HUES.danger), focus: hueDistance(hue, STATUS_HUES.focus) };
}

export { contrast };
