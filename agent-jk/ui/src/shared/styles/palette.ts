// Colour math for the theme registry (workspace-themes design.md): OKLCH
// anchors → CSS strings, and the WCAG 2.x relative-luminance contrast used
// by the per-theme unit tests. Pure TS (erasable syntax) so it runs under
// node:test; nothing here touches the DOM.

export type Oklch = { L: number; C: number; H: number };

export const oklch = ({ L, C, H }: Oklch): string => `oklch(${round(L, 3)} ${round(C, 3)} ${round(H, 1)})`;

function round(n: number, digits: number): number {
  const f = 10 ** digits;
  return Math.round(n * f) / f;
}

/** OKLCH → linear sRGB (Björn Ottosson's OKLab), each channel clamped to [0, 1]. */
export function toLinearSrgb({ L, C, H }: Oklch): [number, number, number] {
  const a = C * Math.cos((H * Math.PI) / 180);
  const b = C * Math.sin((H * Math.PI) / 180);
  const l_ = L + 0.3963377774 * a + 0.2158037573 * b;
  const m_ = L - 0.1055613458 * a - 0.0638541728 * b;
  const s_ = L - 0.0894841775 * a - 1.291485548 * b;
  const l = l_ ** 3;
  const m = m_ ** 3;
  const s = s_ ** 3;
  const clamp = (x: number) => Math.min(1, Math.max(0, x));
  return [
    clamp(+4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s),
    clamp(-1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s),
    clamp(-0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s),
  ];
}

const srgbToLinear = (c: number) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4);

/** WCAG relative luminance of a CSS colour: `oklch()`, `#rgb`/`#rrggbb`, `rgb(r g b)`/`rgb(r, g, b)`. */
export function luminance(color: string): number {
  const value = color.trim();
  let lin: [number, number, number];
  if (value.startsWith('oklch(')) {
    const [L, C, H] = value.slice(6, -1).split(/\s+/).map(Number);
    lin = toLinearSrgb({ L, C, H });
  } else if (value.startsWith('#')) {
    const hex = value.slice(1);
    const full = hex.length === 3 ? hex.split('').map((c) => c + c).join('') : hex;
    const n = parseInt(full.slice(0, 6), 16);
    lin = [((n >> 16) & 255) / 255, ((n >> 8) & 255) / 255, (n & 255) / 255].map(srgbToLinear) as [number, number, number];
  } else if (value.startsWith('rgb(')) {
    const parts = value.slice(4, -1).split(/[\s,\/]+/).filter(Boolean).slice(0, 3).map(Number);
    lin = parts.map((c) => srgbToLinear(c / 255)) as [number, number, number];
  } else {
    throw new Error(`luminance: unsupported colour ${color}`);
  }
  const [r, g, b] = lin;
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

/** A CSS colour as linear-sRGB channels + alpha (0–1) — colour IDENTITY,
 *  unlike luminance: two colours are equal iff all four channels are. */
export function parseColor(color: string): { r: number; g: number; b: number; a: number } {
  const value = color.trim();
  if (value.startsWith('oklch(')) {
    const [L, C, H] = value.slice(6, -1).split(/\s+/).map(Number);
    const [r, g, b] = toLinearSrgb({ L, C, H });
    return { r, g, b, a: 1 };
  }
  if (value.startsWith('#')) {
    const hex = value.slice(1);
    const full = hex.length <= 4 ? hex.split('').map((c) => c + c).join('') : hex;
    const n = parseInt(full.slice(0, 6), 16);
    const a = full.length === 8 ? parseInt(full.slice(6, 8), 16) / 255 : 1;
    return { r: srgbToLinear(((n >> 16) & 255) / 255), g: srgbToLinear(((n >> 8) & 255) / 255), b: srgbToLinear((n & 255) / 255), a };
  }
  if (value.startsWith('rgb')) {
    const parts = value.slice(value.indexOf('(') + 1, -1).split(/[\s,\/]+/).filter(Boolean).map(Number);
    return { r: srgbToLinear(parts[0] / 255), g: srgbToLinear(parts[1] / 255), b: srgbToLinear(parts[2] / 255), a: parts.length > 3 ? parts[3] : 1 };
  }
  throw new Error(`parseColor: unsupported colour ${color}`);
}

/** Do two CSS colours name the same colour (channels and alpha within 1e-6)? */
export function sameColor(a: string, b: string): boolean {
  const x = parseColor(a);
  const y = parseColor(b);
  return Math.abs(x.r - y.r) < 1e-6 && Math.abs(x.g - y.g) < 1e-6 && Math.abs(x.b - y.b) < 1e-6 && Math.abs(x.a - y.a) < 1e-6;
}

/** sRGB bytes (0–255) of an OKLCH colour as a browser renders it (gamut-clamped). */
export function oklchToSrgbBytes(c: Oklch): [number, number, number] {
  const enc = (v: number) => Math.round(255 * (v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055));
  const [r, g, b] = toLinearSrgb(c);
  return [enc(r), enc(g), enc(b)];
}

/** WCAG 2.x contrast ratio (≥ 1). */
export function contrast(a: string, b: string): number {
  const ya = luminance(a);
  const yb = luminance(b);
  return (Math.max(ya, yb) + 0.05) / (Math.min(ya, yb) + 0.05);
}

/** OKLCH hue distance in degrees (0–180). */
export function hueDistance(a: number, b: number): number {
  const d = Math.abs(((a - b) % 360 + 360) % 360);
  return Math.min(d, 360 - d);
}
