/** Token counts as people read them: 0, 850, 12.5k, 1.2M. */
export function fmtTokens(n: number | undefined | null): string {
  const v = Number(n ?? 0);
  if (!v) return '0';
  const trim = (x: number) => x.toFixed(1).replace(/\.0$/, '');
  if (v >= 1_000_000) return `${trim(v / 1_000_000)}M`;
  if (v >= 1000) return `${trim(v / 1000)}k`;
  return String(v);
}
