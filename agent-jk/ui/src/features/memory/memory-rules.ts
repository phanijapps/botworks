// The Memory view's pure derivations (memory-browse design "The UI plan"):
// filters → query params, a hit → the card's model, the depth-1 radial
// layout, the neighbourhood list (the keyboard surface), the status line,
// and the latest-request guard. No DOM, no fetch — unit-tested with
// node:test (tests/unit/memory-rules.test.ts).
import type { components } from '../../shared/api/schema';

export type RecallHit = components['schemas']['RecallHit'];
export type MemoryRecord = components['schemas']['MemoryRecord'];
export type Entity = components['schemas']['Entity'];
export type Relationship = components['schemas']['Relationship'];
export type Dossier = components['schemas']['Dossier'];
export type RelationshipDetail = components['schemas']['RelationshipDetail'];
export type RelationshipContribution = components['schemas']['RelationshipContribution'];

export type MemoryKind = 'fact' | 'preference' | 'correction' | 'observation' | 'procedure';
export const RECALL_KINDS: MemoryKind[] = ['fact', 'preference', 'correction', 'observation', 'procedure'];

/** The Search pane's filters — the recall's own. */
export type SearchFilters = {
  query: string;
  kinds: MemoryKind[];
  tags: string[];
  subject: string;
  entity: string;
  since: string; // ISO date or ""
  until: string;
  limit: number;
};

export const DEFAULT_FILTERS: SearchFilters = { query: '', kinds: [], tags: [], subject: '', entity: '', since: '', until: '', limit: 20 };

/** filters → the generated client's query params (blanks omitted). */
export function toRecallParams(f: SearchFilters): { q: string; kinds?: string; tags?: string; subject?: string; entity_id?: string; since?: string; until?: string; limit: number } {
  return {
    q: f.query.trim(),
    ...(f.kinds.length ? { kinds: f.kinds.join(',') } : {}),
    ...(f.tags.length ? { tags: f.tags.join(',') } : {}),
    ...(f.subject.trim() ? { subject: f.subject.trim() } : {}),
    ...(f.entity.trim() ? { entity_id: f.entity.trim() } : {}),
    ...(f.since ? { since: new Date(f.since).toISOString() } : {}),
    ...(f.until ? { until: new Date(f.until).toISOString() } : {}),
    limit: f.limit,
  };
}

export type CardModel = {
  kindLabel: string;
  band: 'high' | 'medium' | 'low';
  bandLabel: string;
  provenance: string;
  sourceSession: string; // "" when not distilled from a session
  confirmed: number;
  superseded: boolean;
  correction: string;
};

export function recordPreview(kind: string, content: string) {
  const excerpt = (text: string) => text.length > 280 ? `${text.slice(0, 280).trimEnd()}…` : text;
  if (kind === 'procedure' && content.trimStart().startsWith('{')) {
    try {
      const value = JSON.parse(content);
      const description = typeof value?.description === 'string' ? value.description.trim() : '';
      const name = typeof value?.name === 'string' ? value.name.replaceAll('_', ' ').trim() : '';
      if (description || name) {
        const steps = Array.isArray(value.steps)
          ? value.steps.filter((step: unknown): step is string => typeof step === 'string' && step.trim().length > 0)
          : [];
        return { text: excerpt(description || name), title: description ? name : '', steps, structured: true };
      }
    } catch {
      // Not a recognized procedure payload: render it as an ordinary record.
    }
  }
  return { text: excerpt(content), title: '', steps: [] as string[], structured: false };
}

/** A hit → what the card shows (labels, the confidence band, provenance). */
export function cardModel(hit: RecallHit): CardModel {
  const r = hit.record;
  const p = r.provenance;
  const band = r.confidence >= 0.8 ? 'high' : r.confidence >= 0.5 ? 'medium' : 'low';
  const sourceSession = p.session_id ?? '';
  const who = p.source === 'distiller' ? (sourceSession ? `distilled from ${sourceSession}` : 'distilled') : `learned by ${p.agent_id || 'an agent'}`;
  return {
    kindLabel: r.kind,
    band,
    bandLabel: `${band} confidence (${r.confidence.toFixed(2)})`,
    provenance: who,
    sourceSession,
    confirmed: r.mention_count,
    superseded: r.status === 'superseded',
    correction: r.superseded_by ?? '',
  };
}

export function formatWhen(iso: string | null | undefined, now = Date.now()): string {
  if (!iso) return '';
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return '';
  const days = Math.round((now - t) / 86_400_000);
  if (days <= 0) return 'today';
  if (days === 1) return 'yesterday';
  if (days < 30) return `${days} days ago`;
  if (days < 365) return `${Math.round(days / 30)} months ago`;
  return `${Math.round(days / 365)} years ago`;
}

/** One relationship to a neighbour, as the list and the drawing show it. */
export type NeighbourRel = { id: string; verb: string; direction: 'out' | 'in'; confidence: number };

/** One NEIGHBOUR (entity): every relationship to it is grouped under the
 *  row — parallel edges (two verbs to the same entity) never duplicate a
 *  node or a row (memory-browse G2 P1-5). */
export type NeighbourRow = { id: string; name: string; rels: NeighbourRel[] };

export function neighbourRows(d: Dossier, anchorId: string, names: Map<string, string>): NeighbourRow[] {
  const byId = new Map<string, NeighbourRow>();
  for (const rel of d.neighborhood.relationships) {
    let other = '';
    let direction: 'out' | 'in' = 'out';
    if (rel.from === anchorId) { other = rel.to; direction = 'out'; }
    else if (rel.to === anchorId) { other = rel.from; direction = 'in'; }
    else continue; // an edge between two neighbours, not to the anchor
    const row = byId.get(other) ?? { id: other, name: names.get(other) ?? other, rels: [] };
    row.rels.push({ id: rel.id, verb: rel.type, direction, confidence: rel.confidence });
    byId.set(other, row);
  }
  const rows = [...byId.values()];
  rows.sort((a, b) => a.name.localeCompare(b.name));
  return rows;
}

export function entityNames(d: Dossier): Map<string, string> {
  const m = new Map<string, string>();
  for (const e of d.neighborhood.entities) m.set(e.id, e.name);
  if (d.entity) m.set(d.entity.id, d.entity.name);
  return m;
}

/** The depth-1 radial layout: the anchor at the centre, one node per
 *  neighbour on a ring sorted by name — stable positions from the ids
 *  (never from physics). Parallel edges share a node; the drawing offsets
 *  their labels along the line. */
export type Placed = { id: string; x: number; y: number };
export function radialLayout(anchorId: string, rows: NeighbourRow[], size: number): { anchor: Placed; nodes: Placed[] } {
  const c = size / 2;
  const r = size / 2 - 36;
  const n = rows.length;
  return {
    anchor: { id: anchorId, x: c, y: c },
    nodes: rows.map((row, i) => {
      const a = -Math.PI / 2 + (2 * Math.PI * i) / Math.max(n, 1);
      return { id: row.id, x: c + r * Math.cos(a), y: c + r * Math.sin(a) };
    }),
  };
}

/** A point along the anchor→node line at fraction t (for edge labels). */
export function along(ax: number, ay: number, bx: number, by: number, t: number): { x: number; y: number } {
  return { x: ax + (bx - ax) * t, y: ay + (by - ay) * t };
}

/** The persistent status line: what is centred and how many neighbours
 *  (entities, not edges). */
export function statusLine(name: string, typeLabel: string, count: number): string {
  return `Centred on ${name} (${typeLabel}), ${count} ${count === 1 ? 'neighbour' : 'neighbours'}`;
}

export function typeLabel(e: Entity): string {
  const precise = e.ontology_type && e.ontology_type !== e.type ? e.ontology_type : '';
  return precise ? `${e.type} · ${precise}` : e.type;
}

/** The keyboard model over the neighbour list: a cursor with wrap. */
export function moveCursor(cur: number, delta: number, length: number): number {
  if (length === 0) return -1;
  return ((cur + delta) % length + length) % length;
}

/** The latest-request guard: only the most recent token's answer renders. */
export function createLatest() {
  let current = 0;
  return {
    next(): number { return ++current; },
    isCurrent(token: number): boolean { return token === current; },
  };
}

/** A per-instance SVG marker id (two drawings on one page must not share a def). */
export function markerId(anchorName: string): string {
  return 'mem-arrow-' + Math.abs(Array.from(anchorName).reduce((h, c) => h * 31 + c.charCodeAt(0), 7)).toString(36);
}

// The flagged list (knowledge-graph F): the dream flags, the operator decides.
// Each flag one meaning, each row filed under its FIRST flag (the dream's
// order), and "Keep" offered only where keeping means something.

export type Flag = 'stale' | 'consolidated' | 'merge_candidate' | 'correction';

export const FLAG_ORDER: readonly Flag[] = ['stale', 'consolidated', 'merge_candidate', 'correction'];

/** The flags "Keep" can remove; a correction is applied or dismissed, never kept. */
export type KeepableFlag = 'stale' | 'consolidated' | 'merge_candidate';

export type FlagText = { title: string; why: string; keep: boolean };

export const FLAG_TEXT: Record<Flag, FlagText> = {
  stale: { title: 'Stale', why: 'No recall has returned it in 90 days. A recall lifts the flag on its own.', keep: true },
  consolidated: { title: 'Consolidated', why: 'Its knowledge lives in the graph — it backs a relationship other records back too.', keep: true },
  merge_candidate: { title: 'Near-duplicate', why: 'Another record says the same thing. Merge the pair in Settings › Advanced › Proposals, or delete the duplicate here.', keep: true },
  correction: { title: 'Proposed correction', why: 'Two records disagree. Apply or dismiss it in Settings › Advanced › Proposals.', keep: false },
};

/** The rows filed under their first flag, in the dream's order; empty groups left out. */
export function flagGroups<T extends { flags: Flag[] }>(items: T[]): { flag: Flag; rows: T[] }[] {
  const out: { flag: Flag; rows: T[] }[] = [];
  for (const flag of FLAG_ORDER) {
    const rows = items.filter((it) => it.flags[0] === flag);
    if (rows.length) out.push({ flag, rows });
  }
  return out;
}

/** Whether "Keep" may remove a selection's flags: every selected row's first flag is keepable. */
export function selectionKeepable(rows: { flags: Flag[] }[]): boolean {
  return rows.length > 0 && rows.every((r) => FLAG_TEXT[r.flags[0]].keep);
}

/** One line with every flag's count — what the tab's badge and the pane's head say. */
export function flagSummary(counts: { stale: number; consolidated: number; merge_candidate: number; correction: number }): string {
  const parts: string[] = [];
  const say = (n: number, singular: string, plural: string) => parts.push(`${n} ${n === 1 ? singular : plural}`);
  if (counts.stale) say(counts.stale, 'stale', 'stale');
  if (counts.consolidated) say(counts.consolidated, 'consolidated', 'consolidated');
  if (counts.merge_candidate) say(counts.merge_candidate, 'near-duplicate', 'near-duplicates');
  if (counts.correction) say(counts.correction, 'proposed correction', 'proposed corrections');
  return parts.join(' · ');
}
