export const FONTS = [
  { id: 'inter', label: 'Inter' },
  { id: 'system-ui', label: 'System UI' },
  { id: 'plus-jakarta-sans', label: 'Plus Jakarta Sans' },
  { id: 'ibm-plex-sans', label: 'IBM Plex Sans' },
  { id: 'geist', label: 'Geist' },
] as const;
export type FontFamily = typeof FONTS[number]['id'];

export const FONT_SIZES = [
  { id: 'small', label: 'Small' },
  { id: 'default', label: 'Default' },
  { id: 'large', label: 'Large' },
  { id: 'extra-large', label: 'Extra large' },
] as const;
export type FontSize = typeof FONT_SIZES[number]['id'];

export const DEFAULT_FONT = 'inter';
export const DEFAULT_FONT_SIZE = 'default';

export function resolveFont(id: string): FontFamily {
  return FONTS.find((font) => font.id === id)?.id ?? DEFAULT_FONT;
}
