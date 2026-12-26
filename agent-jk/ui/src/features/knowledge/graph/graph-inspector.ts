// The map window's pure derivations (knowledge-graph D4/D5): the inspector's
// model from a dossier, the filters, the search index, the export blobs.
// No Svelte, no fetch; unit-tested. The window renders what these return.

import type { Entity, GraphNode, GraphStats, KnowledgeGraph, Relationship } from '../../../shared/api/client';
import type { Dossier, RelationshipDetail, KnowledgeTypeDetail } from '../../../shared/api/client';
import { neighbourhood, shortLabel, statesOf, type NodeState } from './graph-style.ts';

/** What the inspector shows for a selected node — graphify's detail set,
 *  mapped onto what the daemon has: the type's definition, the degree,
 *  the neighbours with verb / basis / confidence / support, the records
 *  behind it, provenance. Everything optional: the dossier and the type
 *  arrive after the node (separate reads), and nothing blocks the first paint. */
export type InspectorModel = {
  node: GraphNode;
  typeDefinition: string;
  typeParent: string;
  in: number;
  out: number;
  neighbours: { entity: Entity; verb: string; direction: 'out' | 'in' | 'both'; confidence: number; support: number; basis: string; relationshipId: string }[];
  records: { id: string; kind: string; content: string; confidence: number }[];
  aliases: string[];
  realm: string;
  visibleIn: string[];
  /** The map's marks on it (the galaxy grammar's status): what it IS beyond its type. */
  states: NodeState[];
};

export function inspectorModel(node: GraphNode, dossier: Dossier | null, type: KnowledgeTypeDetail | null, edges: Relationship[] = []): InspectorModel {
  const byId = new Map((dossier?.neighborhood.entities ?? []).map((e) => [e.id, e]));
  const neighbours: InspectorModel['neighbours'] = [];
  const seen = new Map<string, InspectorModel['neighbours'][number]>();
  for (const rel of dossier?.neighborhood.relationships ?? []) {
    const other = rel.from === node.id ? rel.to : rel.to === node.id ? rel.from : null;
    if (!other) continue;
    const entity = byId.get(other) ?? { id: other, name: other, type: 'other', normalized_name: other, confidence: 0, mention_count: 0 } as Entity;
    const direction = rel.from === node.id && rel.to === node.id ? 'both' : rel.from === node.id ? 'out' : 'in';
    const basis = dominant(rel);
    const prev = seen.get(other);
    if (prev) {
      // The same pair twice (parallel verbs, or both directions): one row, the strongest facts.
      prev.confidence = Math.max(prev.confidence, rel.confidence);
      prev.support = Math.max(prev.support, rel.support);
      prev.verb = [...new Set([...prev.verb.split(', '), rel.type])].join(', ');
      if (prev.direction !== direction) prev.direction = 'both';
      if (prev.basis !== basis) prev.basis = 'mixed';
      continue;
    }
    const entry: InspectorModel['neighbours'][number] = { entity, verb: rel.type, direction, confidence: rel.confidence, support: rel.support, basis, relationshipId: rel.id };
    seen.set(other, entry);
    neighbours.push(entry);
  }
  neighbours.sort((a, b) => b.confidence - a.confidence || a.entity.name.localeCompare(b.entity.name));
  return {
    node,
    typeDefinition: type?.type.definition ?? '',
    typeParent: type?.type.parent_key ?? '',
    in: node.degree_in,
    out: node.degree_out,
    neighbours,
    records: (dossier?.records.items ?? []).slice(0, 3).map((r) => ({ id: r.id, kind: r.kind, content: r.content, confidence: r.confidence })),
    aliases: node.aliases ?? [],
    realm: node.realm ?? '(none)',
    visibleIn: node.visible_in ?? [],
    states: statesOf(node, edges),
  };
}

function dominant(rel: Relationship): string {
  let best = 'unrecorded', n = 0;
  for (const [k, v] of Object.entries(rel.basis ?? {})) {
    if (v > n) { n = v; best = k; }
  }
  return best;
}

/** The edge inspector's lines: verb + definition + status, basis counts,
 *  support, confidence as corroboration, first/last supported, and the
 *  contributions (realm, session, record ids). */
export type EdgeModel = { verb: string; definition: string; status: string; basis: [string, number][]; support: number; confidence: number; first: string; last: string; contributions: { session: string; realm: string; basis: string; records: string[] }[]; from: string; to: string };

const str = (v: string | undefined): string => v ?? '';

export function edgeModel(edge: Relationship, detail: RelationshipDetail | null, names: Map<string, string>): EdgeModel {
  const basis = Object.entries(edge.basis ?? {}).sort((a, b) => b[1] - a[1]) as [string, number][];
  return {
    verb: edge.type,
    definition: detail?.type_definition ?? '',
    status: edge.type_status ?? (detail?.relationship.type_status ?? 'unregistered'),
    basis,
    support: edge.support,
    confidence: edge.confidence,
    first: edge.first_supported_at,
    last: edge.last_supported_at,
    contributions: (detail?.contributions ?? []).map((c) => ({ session: str(c.provenance.session_id), realm: str(c.provenance.agent_id), basis: c.basis, records: c.record_ids ?? [] })),
    from: names.get(edge.from) ?? edge.from,
    to: names.get(edge.to) ?? edge.to,
  };
}

/** Confidence as corroboration, in words — never a probability. */
export function corroboration(support: number, basisCounts: [string, number][]): string {
  const stated = basisCounts.find(([k]) => k === 'stated')?.[1] ?? 0;
  const implied = basisCounts.find(([k]) => k === 'implied')?.[1] ?? 0;
  const inferred = basisCounts.find(([k]) => k === 'inferred')?.[1] ?? 0;
  const parts: string[] = [];
  if (stated) parts.push(`${stated} stated`);
  if (implied) parts.push(`${implied} implied`);
  if (inferred) parts.push(`${inferred} inferred`);
  if (parts.length === 0) return 'no recorded evidence';
  return `${support} session${support === 1 ? '' : 's'} · ${parts.join(', ')}`;
}

export type Filters = { types: Set<string>; realms: Set<string>; basis: Set<string>; states: Set<NodeState>; hideIsolated: boolean; showRetired: boolean; showCandidates: boolean };

export const DEFAULT_FILTERS: Filters = { types: new Set(), realms: new Set(), basis: new Set(), states: new Set(), hideIsolated: false, showRetired: false, showCandidates: false };

/** The graph after the filters: nodes, the edges between kept nodes (an
 *  empty type/realm/basis set means "all"). */
export function applyFilters(graph: KnowledgeGraph, f: Filters): { nodes: GraphNode[]; edges: Relationship[] } {
  // A state filter keeps a body that is in ANY of the chosen states (the
  // map's status marks — a body may be several at once).
  const nodes = graph.items.filter((n) => (f.types.size === 0 || f.types.has(n.type)) && (f.realms.size === 0 || f.realms.has(n.realm ?? '(none)')) && (f.states.size === 0 || statesOf(n, graph.relationships).some((st) => f.states.has(st))) && (!f.hideIsolated || n.degree_in + n.degree_out > 0));
  const keep = new Set(nodes.map((n) => n.id));
  const edges = graph.relationships.filter((e) => keep.has(e.from) && keep.has(e.to) && (f.basis.size === 0 || f.basis.has(dominant(e))) && (f.showRetired || e.type_status !== 'retired') && (f.showCandidates || !e.candidate));
  // Nodes left with no edge by the basis/retired filters still show (they are entities).
  return { nodes, edges };
}

/** A type-ahead index over names AND aliases: a normalized substring match,
 *  ranked by name length (the shorter name wins: "NVIDIA" before "NVIDIA
 *  Corporation" when both match "nvidia"). */
export type SearchHit = { id: string; name: string; alias?: string };

export function searchIndex(graph: KnowledgeGraph): { list: SearchHit[]; search(q: string): SearchHit[] } {
  const list: SearchHit[] = [];
  for (const n of graph.items) {
    list.push({ id: n.id, name: n.name });
    for (const a of n.aliases ?? []) list.push({ id: n.id, name: n.name, alias: a });
  }
  const norm = (s: string) => s.toLowerCase();
  return {
    list,
    search(q: string) {
      const needle = norm(q.trim());
      if (!needle) return [];
      return list
        .filter((h) => norm(h.alias ?? h.name).includes(needle) || norm(h.name).includes(needle))
        .sort((a, b) => a.name.length - b.name.length || a.name.localeCompare(b.name))
        .slice(0, 12);
    },
  };
}

/** The legend's rows: a type with its count, sorted by count. */
export function legendRows(stats: GraphStats): { type: string; count: number }[] {
  return Object.entries(stats.by_type).map(([type, count]) => ({ type, count })).sort((a, b) => b.count - a.count);
}

/** Exports: SVG (the current viewport's markup, styles inlined by the
 *  browser's computed styles is the renderer's job — here the blob wrappers). */
export function download(name: string, mime: string, text: string): void {
  const blob = new Blob([text], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function svgDocument(svg: SVGSVGElement): string {
  const clone = svg.cloneNode(true) as SVGSVGElement;
  clone.setAttribute('xmlns', 'http://www.w3.org/2000/svg');
  // Inline the role tokens the stylesheet resolves, so the file stands alone.
  const computed = getComputedStyle(document.documentElement);
  const roles = ['--ds-color-text', '--ds-color-muted', '--ds-color-border', '--ds-color-border-subtle', '--ds-color-accent', '--ds-color-accent-soft', '--ds-color-surface', '--ds-color-work-background', '--ds-color-agent-badge', '--ds-color-border-strong']
    .concat(Array.from({ length: 10 }, (_, i) => `--ds-graph-type-${['person', 'organization', 'project', 'tool', 'concept', 'place', 'document', 'event', 'claim', 'other'][i]}`));
  const vars = roles.map((r) => `${r}:${computed.getPropertyValue(r).trim()}`).join(';');
  clone.setAttribute('style', `${clone.getAttribute('style') ?? ''};${vars}`);
  return new XMLSerializer().serializeToString(clone);
}

export { neighbourhood, shortLabel };
