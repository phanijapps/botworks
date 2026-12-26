// Roving-tabindex keyboard navigation for radio groups and tablists (APG):
// arrows move (wrapping), Home/End jump. Returns true when the key was
// handled; the caller moves focus to the selected item.
export type Orientation = 'horizontal' | 'vertical' | 'both';

export function rovingKey(event: KeyboardEvent, ids: readonly string[], current: string, select: (id: string) => void, orientation: Orientation = 'both'): boolean {
  const index = Math.max(0, ids.indexOf(current));
  let next: number | null = null;
  const forward = orientation === 'vertical' ? ['ArrowDown'] : orientation === 'horizontal' ? ['ArrowRight'] : ['ArrowRight', 'ArrowDown'];
  const backward = orientation === 'vertical' ? ['ArrowUp'] : orientation === 'horizontal' ? ['ArrowLeft'] : ['ArrowLeft', 'ArrowUp'];
  if (forward.includes(event.key)) next = (index + 1) % ids.length;
  else if (backward.includes(event.key)) next = (index - 1 + ids.length) % ids.length;
  else if (event.key === 'Home') next = 0;
  else if (event.key === 'End') next = ids.length - 1;
  if (next === null) return false;
  event.preventDefault();
  select(ids[next]);
  return true;
}
