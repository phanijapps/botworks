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
  id: string;
  label: string;
  description: string;
  neutral: { hue: number; chroma: number };
  /** 'ink' = the accent is the neutral text colour (Graphite, High Contrast). */
  accent: 'ink' | Record<Scheme, AccentVariant>;
  highContrast?: boolean;
  workspace?: Record<Scheme, Record<string, string>>;
  navigation?: { hue: number; chroma: number };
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
/** The knowledge map's categorical type ramp (knowledge-graph D3): shared by
 *  every theme like the status set — one type, one colour, every theme —
 *  ten hues ≥ 24° apart around the wheel so neighbours on the map never
 *  read as one cluster. Light steps are darker (fills on a pale canvas),
 *  dark steps lighter. `other` is a neutral: it is the deliberate "not
 *  classified", never a colour that competes with a meaning. */
const GRAPH_HUES = { person: 20, organization: 290, project: 250, tool: 200, concept: 160, place: 110, document: 45, event: 330, claim: 265, other: 0 } as const;
type GraphTypes = Record<keyof typeof GRAPH_HUES, string>;
function graphTypes(scheme: Scheme, L: number, C: number): GraphTypes {
  const out = {} as GraphTypes;
  for (const [type, H] of Object.entries(GRAPH_HUES) as [keyof typeof GRAPH_HUES, number][]) {
    out[type] = type === 'other' ? oklch({ L, C: 0.02, H: 0 }) : oklch({ L, C, H });
  }
  return out;
}
const GRAPH_TYPES: Record<Scheme, GraphTypes> = {
  light: graphTypes('light', 0.58, 0.15),
  dark: graphTypes('dark', 0.76, 0.13),
};
const STATUS_HIGH_CONTRAST: Record<Scheme, StatusSet> = {
  light: { ...STATUS.light, successText: oklch({ L: 0.4, C: 0.13, H: 152 }), warningText: oklch({ L: 0.36, C: 0.12, H: 65 }), dangerText: oklch({ L: 0.42, C: 0.19, H: 27 }) },
  dark: { ...STATUS.dark, successText: oklch({ L: 0.8, C: 0.14, H: 152 }), warningText: oklch({ L: 0.9, C: 0.1, H: 75 }), dangerText: oklch({ L: 0.78, C: 0.15, H: 27 }), dangerSoft: oklch({ L: 0.2, C: 0.05, H: 27 }) },
};

// Decorative work indicator. The status text and keyboard outline keep their
// existing roles. The brighter dark variant complements the darker field.
const composerRay = {
  light: ['#6d4bd7', '#c33483', '#a36509', '#007f70', '#3271c5'],
  dark: ['#a991ff', '#f08bce', '#ffd178', '#79e1cb', '#86bdff'],
} as const;
/** OKLCH hues of the status colours — a theme's accent stays ≥ 15° from each. */
export const STATUS_HUES = { success: 152, warning: 70, danger: 27, focus: 262 } as const;

const graphiteTheme = { id: 'graphite', label: 'Graphite', description: 'Charcoal navigation and monochrome results.', neutral: { hue: 0, chroma: 0 }, accent: 'ink' } as const;

const signatureNavigation = {
  'rail-background': '#132c30', 'index-background': '#e4e7dd', 'navigation-text': '#ecf1e8',
  'navigation-muted': '#adc2be', 'navigation-border': '#71817c', 'navigation-hover': '#294548',
  'navigation-focus': '#f6c84c', 'navigation-popover': '#263f40', 'rail-selected': '#f6c84c',
  'rail-selected-text': '#132c30', 'index-selected': '#d1dacc',
  'navigation-badge': '#f0d797', 'navigation-badge-text': '#60480a',
  'index-text': '#182c30', 'index-muted': '#4b5e58', 'index-border': '#bdc8bc',
  'index-hover': '#d1dacc', 'index-new': '#c9d8c9', 'index-focus': '#765b22', 'index-success': '#366458',
} as const;

const signatureTheme = {
  id: 'signature', label: 'Signature', description: 'Botworks petrol, sage, warm paper and amber.',
  neutral: { hue: 95, chroma: 0.012 },
  accent: {
    light: { primary: { L: 0.43, C: 0.065, H: 183 }, hover: { L: 0.39, C: 0.065, H: 183 }, soft: { L: 0.93, C: 0.03, H: 183 }, text: { L: 0.38, C: 0.065, H: 183 }, on: 'paper' },
    dark: { primary: { L: 0.78, C: 0.105, H: 281 }, hover: { L: 0.83, C: 0.095, H: 281 }, soft: { L: 0.31, C: 0.06, H: 281 }, text: { L: 0.82, C: 0.09, H: 281 }, on: 'ink' },
  },
  workspace: {
    light: {
      ...signatureNavigation,
      background: '#f7f5ee', surface: '#fcfaf4', 'surface-raised': '#fcfaf4', hover: '#e1e2d7',
      field: '#fffdf6', border: '#d9d9ce', 'border-subtle': '#d9d9ce', 'border-strong': '#788579',
      text: '#182c30', muted: '#56645e', bubble: '#e5e2d6',
      'work-background': '#efeee5', 'work-surface': '#fcfaf4',
      'result-header': '#263f40', 'result-header-text': '#f7f4e8', 'result-body': '#fcfaf4',
      'composer-border': '#788579', 'brand-action': '#f6c84c', 'brand-action-hover': '#e2af2f', 'on-brand-action': '#132c30',
      'agent-badge': '#f0d797', 'agent-badge-text': '#60480a', 'agent-badge-second': '#b6d6cd', 'agent-badge-second-text': '#305c50', 'agent-badge-third': '#d7d0eb', 'agent-badge-third-text': '#54437b', 'success-text': '#366458',
      'workspace-outline': '#d9d9ce', 'focus': '#b3780b',
    },
    dark: {
      ...signatureNavigation, 'index-background': '#192c30', 'index-selected': '#354e4f', 'index-text': '#ecf1e8', 'index-muted': '#adc2be', 'index-border': '#71817c', 'index-hover': '#354e4f', 'index-new': '#354e4f', 'index-focus': '#f6c84c', 'index-success': '#a5cdb7',
      background: '#1d2524', surface: '#27312e', 'surface-raised': '#303b37', hover: '#394540',
      field: '#27312e', border: '#52625b', 'border-subtle': '#41504a', 'border-strong': '#8d9b93',
      text: '#f1f4e8', muted: '#c1cfc4', bubble: '#394540', 'danger-text': '#ffa78f',
      'work-background': '#232d2a', 'work-surface': '#303b37',
      'result-header': '#bdc9ff', 'result-header-text': '#16204e', 'result-body': '#293530',
    },
  },
} as const satisfies Theme;

const themeRegistry = [
  graphiteTheme,
  { id: 'violet', label: 'Violet', description: 'Aubergine navigation with violet highlights.', neutral: { hue: 290, chroma: 0.015 }, navigation: { hue: 302, chroma: 0.047 }, accent: {
    light: { primary: { L: 0.5, C: 0.17, H: 295 }, hover: { L: 0.44, C: 0.17, H: 295 }, soft: { L: 0.95, C: 0.03, H: 295 }, text: { L: 0.44, C: 0.17, H: 295 }, on: 'paper' },
    dark: { primary: { L: 0.72, C: 0.14, H: 295 }, hover: { L: 0.78, C: 0.13, H: 295 }, soft: { L: 0.3, C: 0.06, H: 295 }, text: { L: 0.8, C: 0.12, H: 295 }, on: 'ink' },
  } },
  { id: 'amber', label: 'Amber', description: 'Umber navigation, warm surfaces, and amber accents.', neutral: { hue: 75, chroma: 0.015 }, navigation: { hue: 70, chroma: 0.045 }, accent: {
    // Ink on amber in both schemes (white on amber misses 4.5:1).
    light: { primary: { L: 0.62, C: 0.14, H: 70 }, hover: { L: 0.66, C: 0.13, H: 70 }, soft: { L: 0.95, C: 0.04, H: 70 }, text: { L: 0.48, C: 0.12, H: 70 }, on: 'ink' },
    dark: { primary: { L: 0.8, C: 0.13, H: 70 }, hover: { L: 0.85, C: 0.12, H: 70 }, soft: { L: 0.3, C: 0.04, H: 70 }, text: { L: 0.82, C: 0.12, H: 70 }, on: 'ink' },
  } },
  { id: 'teal', label: 'Teal', description: 'Blue-green navigation, slate neutrals, and teal accents.', neutral: { hue: 200, chroma: 0.012 }, navigation: { hue: 209, chroma: 0.042 }, accent: {
    light: { primary: { L: 0.48, C: 0.1, H: 185 }, hover: { L: 0.42, C: 0.1, H: 185 }, soft: { L: 0.95, C: 0.03, H: 185 }, text: { L: 0.42, C: 0.1, H: 185 }, on: 'paper' },
    dark: { primary: { L: 0.78, C: 0.1, H: 185 }, hover: { L: 0.84, C: 0.09, H: 185 }, soft: { L: 0.28, C: 0.04, H: 185 }, text: { L: 0.85, C: 0.09, H: 185 }, on: 'ink' },
  } },
  { id: 'midnight-indigo', label: 'Midnight Indigo', description: 'Navy navigation and blue-gray surfaces with periwinkle accents.', neutral: { hue: 270, chroma: 0.025 }, navigation: { hue: 270, chroma: 0.052 }, accent: {
    light: { primary: { L: 0.49, C: 0.17, H: 279 }, hover: { L: 0.43, C: 0.17, H: 279 }, soft: { L: 0.95, C: 0.03, H: 279 }, text: { L: 0.43, C: 0.17, H: 279 }, on: 'paper' },
    dark: { primary: { L: 0.79, C: 0.11, H: 279 }, hover: { L: 0.85, C: 0.09, H: 279 }, soft: { L: 0.31, C: 0.06, H: 279 }, text: { L: 0.84, C: 0.09, H: 279 }, on: 'ink' },
  } },
  { id: 'warm-paper', label: 'Warm Paper', description: 'Evergreen navigation, warm paper, and green results.',
    neutral: { hue: 80, chroma: 0.017 }, navigation: { hue: 170, chroma: 0.038 },
    workspace: {
      light: { background: '#f7efe0', 'work-background': '#f1e7d5', 'work-surface': '#fff8eb', 'result-body': '#fffbf2' },
      dark: {},
    },
    accent: {
    light: { primary: { L: 0.48, C: 0.085, H: 181 }, hover: { L: 0.42, C: 0.08, H: 181 }, soft: { L: 0.95, C: 0.03, H: 173 }, text: { L: 0.39, C: 0.07, H: 173 }, on: 'paper' },
    dark: { primary: { L: 0.80, C: 0.125, H: 168 }, hover: { L: 0.85, C: 0.11, H: 168 }, soft: { L: 0.29, C: 0.04, H: 173 }, text: { L: 0.82, C: 0.08, H: 173 }, on: 'ink' },
  } },
  signatureTheme,
  { id: 'high-contrast', label: 'High Contrast', description: 'Pure black and white, strong boundaries.', neutral: { hue: 0, chroma: 0 }, accent: 'ink', highContrast: true },
] as const satisfies readonly Theme[];

export type ThemeId = (typeof themeRegistry)[number]['id'];
type RegisteredTheme = Theme & { id: ThemeId };
export const THEMES: readonly RegisteredTheme[] = themeRegistry;
export const DEFAULT_THEME = signatureTheme.id;
export const themeById = (id: string): RegisteredTheme =>
  THEMES.find((theme) => theme.id === id) ?? graphiteTheme;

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
    '--ds-color-surface-raised': theme.highContrast ? n(roles.surface) : n(scheme === 'dark' ? 270 : 1000),
    '--ds-color-hover': n(roles.hover),
    '--ds-color-field': n(roles.field),
    '--ds-color-border': n(roles.border),
    '--ds-color-border-subtle': theme.highContrast ? n(roles.border) : n(scheme === 'dark' ? 270 : 940),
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
    ...Object.fromEntries(Object.entries(GRAPH_TYPES[scheme]).map(([type, value]) => [`--ds-graph-type-${type}`, value])),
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
  out['--ds-color-agent-badge'] = out['--ds-color-accent-soft'];
  out['--ds-color-agent-badge-text'] = out['--ds-color-accent-text'];
  const overrides = theme.workspace?.[scheme] ?? {};
  Object.assign(out, workspaceColors(theme, scheme, out));
  for (const [role, value] of Object.entries(overrides)) out[`--ds-color-${role}`] = value;
  const extraRoles: Record<string, string> = {
    'index-text': 'navigation-text', 'index-muted': 'navigation-muted', 'index-border': 'navigation-border',
    'index-hover': 'navigation-hover', 'index-new': 'navigation-hover', 'index-focus': 'navigation-focus', 'index-success': 'navigation-success',
    'agent-badge-second': 'agent-badge', 'agent-badge-second-text': 'agent-badge-text',
    'agent-badge-third': 'agent-badge', 'agent-badge-third-text': 'agent-badge-text',
    'brand-action': 'primary', 'brand-action-hover': 'primary-hover', 'on-brand-action': 'on-primary',
  };
  for (const [role, fallback] of Object.entries(extraRoles)) {
    out[`--ds-color-${role}`] ??= out[`--ds-color-${fallback}`];
  }
  composerRay[scheme].forEach((value, index) => { out[`--ds-color-composer-ray-${index + 1}`] = value; });
  out['--ds-composer-ray-display'] = theme.highContrast ? 'none' : 'block';
  out['--ds-color-composer-active'] = theme.highContrast ? out['--ds-color-focus'] :
    oklch({ L: scheme === 'light' ? .59 : .68, C: .055, H: 281 });
  return out;
}

/** Shared workspace roles. Every palette can override these without changing geometry. */
function workspaceColors(theme: Theme, scheme: Scheme, base: Record<string, string>): Record<string, string> {
  const color = (role: string) => base[`--ds-color-${role}`];
  const nav = (L: number) => oklch({ L, C: theme.navigation?.chroma ?? theme.neutral.chroma, H: theme.navigation?.hue ?? theme.neutral.hue });
  const highContrast = theme.highContrast;
  const selected = color(highContrast ? 'primary' : 'accent-soft');
  const selectedText = color(highContrast ? 'on-primary' : 'accent-text');
  return {
    '--ds-color-rail-background': highContrast ? color('sidebar') : nav(0.19),
    '--ds-color-index-background': highContrast ? color('surface') : nav(0.24),
    '--ds-color-navigation-text': highContrast ? color('text') : nav(0.98),
    '--ds-color-navigation-muted': highContrast ? color('muted') : nav(0.79),
    '--ds-color-navigation-border': highContrast ? color('border-strong') : nav(0.61),
    // The conversation column's divider — the border at a quarter strength over the
    // index background, so it reads as an edge and not a rule; full-strength under High
    // Contrast, whose promise is strong boundaries. It is the blend the component once
    // did inline, color-mix(in oklab, index-border 24%, index-background): both inputs
    // share the navigation hue and chroma, and an OKLab mix of such colours is linear in
    // L alone — 0.24·0.61 + 0.76·0.24 = 0.329, the chroma unchanged (branding.spec.ts
    // pins the blend, and caught a first token that scaled the chroma). It was a
    // `data-theme` selector in Sidebar.svelte, which the theme-independence guard
    // forbids: the theme sets the value, not the component.
    '--ds-color-navigation-divider': highContrast ? color('border-strong') : nav(0.329),
    '--ds-color-navigation-hover': highContrast ? color('hover') : nav(0.32),
    '--ds-color-navigation-focus': highContrast ? color('focus') : STATUS.dark.focus,
    '--ds-color-navigation-success': highContrast ? color('success') : STATUS.dark.success,
    '--ds-color-navigation-popover': highContrast ? color('surface-raised') : nav(0.28),
    '--ds-color-rail-selected': selected,
    '--ds-color-rail-selected-text': selectedText,
    '--ds-color-index-selected': highContrast ? color('hover') : nav(0.32),
    '--ds-color-navigation-badge': selected,
    '--ds-color-navigation-badge-text': selectedText,
    '--ds-color-workspace-outline': highContrast ? color('border') : 'rgb(0 0 0 / 0)',
    '--ds-color-composer-border': highContrast ? color('border-strong')
      : oklch({ L: scheme === 'light' ? 0.63 : 0.61, C: theme.neutral.chroma, H: theme.neutral.hue }),
    '--ds-color-work-background': highContrast ? color('background') : neutralStep(theme, scheme === 'dark' ? 240 : 980),
    '--ds-color-work-surface': color('surface-raised'),
    '--ds-color-result-header': color('primary'),
    '--ds-color-result-header-text': color('on-primary'),
    '--ds-color-result-body': color('surface'),
  };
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
    { label: 'Navigation', value: v['--ds-color-rail-background'] },
    { label: 'Surface', value: v['--ds-color-surface'] },
    { label: 'Result header', value: v['--ds-color-result-header'] },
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
