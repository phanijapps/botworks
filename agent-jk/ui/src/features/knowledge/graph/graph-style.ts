// The map's types over the generated contract schema, and the pure style
// rules (knowledge-graph D3): every colour is a semantic ROLE token (the UI
// constitution forbids literals — tests/unit/no-literal-colours.test.ts
// fails on one); a new colour is a role in the registry, never a value here.

import type { components } from '../../../shared/api/schema';

export type GraphNode = components['schemas']['GraphNode'];
export type GraphRelationship = components['schemas']['Relationship'];
export type GraphStats = components['schemas']['GraphStats'];
export type KnowledgeGraph = components['schemas']['KnowledgeGraph'];

/** The entity types the map knows a role for; anything else reads as `other`. */
export const TYPE_ORDER = ['person', 'organization', 'project', 'tool', 'concept', 'place', 'document', 'event', 'claim', 'other'] as const;

/** The CSS custom property for a type's fill — a role token the theme registry defines. */
export function typeRole(type: string): string {
  return `--ds-graph-type-${TYPE_ORDER.includes(type as (typeof TYPE_ORDER)[number]) ? type : 'other'}`;
}

/** The hues a ward's system may take, in order — the type palette REUSED for
 *  realms, on a different mark: the ring round a body and its sun, never the
 *  body's fill (that stays its type). So each ward reads as its own system,
 *  as the reference map's divisions do, without a colour entering the
 *  registry. Wards beyond six share a hue, in order. */
export const WARD_HUES = ['person', 'organization', 'project', 'tool', 'concept', 'place'] as const;

/** The CSS custom property for each realm's ring, from the realms the map
 *  holds: `user` is the accent, `shared` the neutral, `legacy` the muted, and
 *  every ward its own hue by the wards' alphabetical order — the same colour
 *  wherever the window draws that realm (bodies' rings, suns, the legend,
 *  the inspector). */
export function realmHues(realms: string[]): (realm: string) => string {
  const wards = [...new Set(realms.filter((r) => r.startsWith('ward:')))].sort();
  const hue = new Map(wards.map((r, i) => [r, `var(${typeRole(WARD_HUES[i % WARD_HUES.length])})`]));
  return (realm: string) => {
    if (realm === 'user') return 'var(--ds-color-accent)';
    if (realm === 'shared') return 'var(--ds-color-muted)';
    if (realm === 'legacy') return 'var(--ds-color-border-strong)';
    return hue.get(realm) ?? 'var(--ds-color-border)';
  };
}

/** The dash pattern that IS the audit trail (the proposal's D3): solid
 *  stated, dashed implied, dotted inferred, the muted double-dash for a
 *  retired verb, a fine dotted line for an edge with no ledger row. */
export function dashFor(basis: string, candidate: boolean, typeStatus: string | undefined): string {
  if (candidate) return '2 4';
  if (typeStatus === 'retired') return '10 4 2 4';
  switch (basis) {
    case 'stated':
      return '';
    case 'implied':
      return '6 3';
    case 'inferred':
      return '2 3';
    default:
      return '1 3';
  }
}

/** Edge opacity rises with confidence — never fully opaque, so a hub's
 *  many edges read as a fan rather than a slab. */
export function edgeOpacity(confidence: number): number {
  return 0.35 + 0.5 * Math.max(0, Math.min(1, confidence));
}

/** Labels: always for a hub (degree ≥ 3), the selected or the hovered node;
 *  below that, only once zoomed in past 1.4× (level of detail). */
export function showLabel(degree: number, zoom: number, selectedOrHovered: boolean): boolean {
  if (selectedOrHovered) return true;
  if (degree >= 3) return true;
  return zoom >= 1.4;
}

/** A label truncated to the map's limit, with the full name in the tooltip. */
export function shortLabel(name: string, max = 28): string {
  const points = [...name]; // by code point: a slice(0, n) can cut a surrogate pair and show a broken glyph
  return points.length > max ? points.slice(0, max - 1).join('') + '…' : name;
}

/** A body's radius: its AREA is its records — a larger body holds more
 *  records. A floor so a lone record is visible, a ceiling so a hub is not
 *  a moon (the galaxy grammar; the field layout's collide radius still
 *  follows degree, so labels keep their room). */
export function bodyRadius(records: number): number {
  return Math.min(26, 3.5 + 1.7 * Math.sqrt(Math.max(0, records)));
}

/** The stale share as a ring filled to it — the reference's "a ring filled
 *  to its share": of a body's records, the fraction the dream flagged
 *  stale. An empty string when none are: no ring, not an empty one. */
export function staleShareArc(stale: number | undefined, records: number, r: number): string {
  const s = Math.max(0, stale ?? 0);
  if (s === 0 || records <= 0) return '';
  const share = Math.min(1, s / records);
  const full = 2 * Math.PI * r;
  return `${(full * share).toFixed(2)} ${(full * (1 - share)).toFixed(2)}`;
}

/** What a body IS, beyond its type — the map's "status", each mark one
 *  meaning: `candidate`, every link it has is inferred; `stale`, the dream
 *  flagged records of its (dim); `proposed`, open proposals name it
 *  (a marker); `isolated`, no link at all; `untyped`, filed under `other`
 *  (the dashed outer ring). */
export type NodeState = 'candidate' | 'stale' | 'proposed' | 'isolated' | 'untyped';
export const STATE_ORDER: readonly NodeState[] = ['proposed', 'stale', 'candidate', 'isolated', 'untyped'];
export const STATE_LABEL: Record<NodeState, string> = {
  proposed: 'Proposal open',
  stale: 'Has stale records',
  candidate: 'Only inferred links',
  isolated: 'Isolated',
  untyped: 'Untyped',
};

export function statesOf(n: GraphNode, edges: GraphRelationship[]): NodeState[] {
  const out: NodeState[] = [];
  if ((n.proposed_records ?? 0) > 0) out.push('proposed');
  if ((n.stale_records ?? 0) > 0) out.push('stale');
  const mine = edges.filter((e) => e.from === n.id || e.to === n.id);
  if (mine.length > 0 && mine.every((e) => e.candidate === true)) out.push('candidate');
  if (mine.length === 0) out.push('isolated');
  if ((n.type ?? 'other') === 'other') out.push('untyped');
  return out;
}

/** The neighbours of a node, for focus mode: what stays lit on hover. */
export function neighbourhood(id: string, edges: GraphRelationship[]): Set<string> {
  const out = new Set<string>([id]);
  for (const e of edges) {
    if (e.from === id) out.add(e.to);
    if (e.to === id) out.add(e.from);
  }
  return out;
}

/** The graph as the layout wants it: `type` defaults, `realm` defaults. */
export function normalise(graph: KnowledgeGraph): KnowledgeGraph {
  return {
    ...graph,
    items: graph.items.map((n) => ({ ...n, type: n.type || 'other', realm: n.realm || '(none)' })),
  };
}

/** The stats strip as one line, honest about the bound. */
export function statsLine(stats: GraphStats, shown: number): string {
  const bound = shown < stats.entities ? ` — showing ${shown} of ${stats.entities}` : '';
  const dead = stats.dead_lettered_sessions > 0 ? ` · ${stats.dead_lettered_sessions} sessions dead-lettered` : '';
  return `${stats.entities} entities · ${stats.relationships} relationships · ${Object.keys(stats.by_type).length} types · ${stats.isolated} isolated${bound}${dead}`;
}
