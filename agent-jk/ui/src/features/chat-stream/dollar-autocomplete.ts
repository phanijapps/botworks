// Pure `$<agent>` command autocomplete matcher for the chat composer.
import type { AgentEntry } from '../../shared/api/client';

export interface DollarMatch {
  query: string;
  items: AgentEntry[];
}

/** Extract the active leading `$<query>` token when the composer starts with `$`
 *  and has no whitespace yet (so `$100` currency or mid-sentence text stays quiet). */
export function matchDollarPrefix(draft: string, agents: readonly AgentEntry[]): DollarMatch | null {
  const trimmedStart = draft.replace(/^\s+/, '');
  if (!trimmedStart.startsWith('$')) return null;
  if (/\s/.test(trimmedStart)) return null;
  const query = trimmedStart.slice(1);
  if (query.length > 0 && !/^[a-zA-Z][a-zA-Z0-9_-]*$/.test(query)) return null;
  const q = query.toLowerCase();
  const items = agents.filter((a) => {
    if (!q) return true;
    return a.name.toLowerCase().includes(q) || (a.display_name ?? '').toLowerCase().includes(q);
  });
  return { query, items };
}

/** Parse a leading `$<name>` invocation from a submitted message. */
export function parseLeadingDollarAgent(text: string): { name: string; prompt: string } | null {
  const m = /^\$([a-zA-Z][a-zA-Z0-9_-]*)(?:\s+([\s\S]*))?$/.exec(text.trim());
  if (!m) return null;
  return { name: m[1], prompt: (m[2] ?? '').trim() };
}

/** Format the replacement text when an autocomplete option is chosen. */
export function applyDollarChoice(name: string): string {
  return `$${name} `;
}
