// Event-time stamps at the daemon's precision. The daemon stamps events
// RFC3339Nano; `Date.parse` keeps only milliseconds, so two decisions in
// the same millisecond would compare equal and an older replay could
// replace a newer one (ui-preferences gate finding). A stamp is the
// millisecond plus the nanoseconds WITHIN it; stamps compare by ms then ns.
// Pure TS — unit-tested under node:test.

export type Stamp = { ms: number; ns: number };

const FRACTION = /\.(\d+)/;

/** Parse an RFC3339 timestamp; null when it does not parse. */
export function parseStamp(iso: string | undefined): Stamp | null {
  if (!iso) return null;
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return null;
  const frac = FRACTION.exec(iso)?.[1] ?? '';
  // Digits beyond the millisecond (the 4th onward), right-padded to nanoseconds.
  const beyondMs = frac.slice(3).padEnd(6, '0');
  return { ms, ns: beyondMs ? Number(beyondMs) : 0 };
}

/** −1 when a is before b, 0 when equal, 1 when after. */
export function compareStamps(a: Stamp, b: Stamp): number {
  if (a.ms !== b.ms) return a.ms < b.ms ? -1 : 1;
  if (a.ns !== b.ns) return a.ns < b.ns ? -1 : 1;
  return 0;
}

export const stampBefore = (a: Stamp, b: Stamp) => compareStamps(a, b) < 0;
export const stampAfter = (a: Stamp, b: Stamp) => compareStamps(a, b) > 0;
