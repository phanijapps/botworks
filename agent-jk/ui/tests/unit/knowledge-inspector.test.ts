// Unit tests for the knowledge map window's pure rules (knowledge-graph D4/D5):
// the inspector model, the edge model, filters, search, corroboration. node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { applyFilters, corroboration, DEFAULT_FILTERS, edgeModel, inspectorModel, legendRows, searchIndex, type Filters } from '../../src/features/knowledge/graph/graph-inspector.ts';
import type { Dossier, Entity, KnowledgeGraph, Relationship, RelationshipDetail } from '../../src/shared/api/client.ts';

const ent = (id: string, name: string, type = 'tool'): Entity => ({ id, type, name, normalized_name: name.toLowerCase(), confidence: 0.5, mention_count: 1, realm: 'user' });
const rel = (id: string, from: string, to: string, type: string, over: Partial<Relationship> = {}): Relationship => ({
  id, from, to, type, confidence: 0.9, provenance: { source: 'distiller', session_id: 's1' }, created_at: '2026-12-20T00:00:00Z',
  support: 1, basis: { stated: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted', ...over,
});

function graph(): KnowledgeGraph {
  return {
    items: [
      { ...ent('a', 'Acme', 'organization'), degree_in: 0, degree_out: 2, records: 2, aliases: ['Acme Corp'] },
      { ...ent('b', 'pnpm'), degree_in: 1, degree_out: 1, records: 1 },
      { ...ent('c', 'Vim'), degree_in: 2, degree_out: 0, records: 1 },
      { ...ent('d', 'Lone', 'place'), degree_in: 0, degree_out: 0, records: 0, realm: 'ward:x' },
    ],
    relationships: [rel('r1', 'a', 'b', 'uses'), rel('r2', 'a', 'c', 'uses', { basis: { implied: 1 }, confidence: 0.7 }), rel('r3', 'b', 'c', 'related_to', { candidate: true, basis: { inferred: 1 }, confidence: 0.5 })],
    stats: { entities: 4, relationships: 3, isolated: 1, by_type: { organization: 1, tool: 2, place: 1 }, by_realm: { user: 3, 'ward:x': 1 }, by_basis: { stated: 1, implied: 1, inferred: 1 }, proposals_pending: 0, dead_lettered_sessions: 2 },
  } as KnowledgeGraph;
}

test('inspectorModel: neighbours from the dossier, merged per pair, strongest facts first, records capped at three', () => {
  const node = graph().items[0];
  const dossier = {
    entity: node,
    records: { items: [1, 2, 3, 4].map((i) => ({ id: 'mem_' + i, kind: 'fact', subject: 'user', content: 'r' + i, confidence: 0.5, status: 'active', provenance: { source: 'distiller' }, mention_count: 1, created_at: '2026-12-20T00:00:00Z', updated_at: '2026-12-20T00:00:00Z' })) },
    neighborhood: { entities: [ent('b', 'pnpm'), ent('c', 'Vim'), ent('a', 'Acme', 'organization')], relationships: [rel('r1', 'a', 'b', 'uses'), rel('r9', 'b', 'a', 'related_to', { confidence: 0.5 }), rel('r2', 'a', 'c', 'uses', { confidence: 0.7 })] },
  } as unknown as Dossier;
  const m = inspectorModel(node, dossier, null);
  assert.equal(m.in, 0);
  assert.equal(m.out, 2);
  assert.equal(m.records.length, 3);
  assert.deepEqual(m.aliases, ['Acme Corp']);
  assert.equal(m.neighbours.length, 2);
  const pnpm = m.neighbours.find((n) => n.entity.id === 'b')!;
  assert.equal(pnpm.verb, 'uses, related_to'); // both edges, one row
  assert.equal(pnpm.direction, 'both');
  assert.equal(pnpm.confidence, 0.9); // the stronger
  assert.equal(m.neighbours[0].confidence >= m.neighbours[1].confidence, true);
  assert.equal(m.typeDefinition, ''); // no type detail yet: nothing blocks
});

test('edgeModel: the verb, its definition, the basis counts sorted, the contributions', () => {
  const e = graph().relationships[1];
  const detail = { relationship: e, type_definition: 'X uses Y as a tool or a dependency.', truncated: false, contributions: [{ id: 'c1', provenance: { source: 'distiller', session_id: 's1' }, basis: 'implied', asserted_from: 'a', asserted_to: 'c', record_ids: ['mem_1', 'mem_2'], created_at: '2026-12-20T00:00:00Z' }] } as unknown as RelationshipDetail;
  const names = new Map([['a', 'Acme'], ['c', 'Vim']]);
  const m = edgeModel(e, detail, names);
  assert.equal(m.verb, 'uses');
  assert.equal(m.definition, 'X uses Y as a tool or a dependency.');
  assert.deepEqual(m.basis, [['implied', 1]]);
  assert.equal(m.contributions[0].session, 's1');
  assert.equal(m.contributions[0].records.length, 2);
  assert.equal(`${m.from} ${m.verb} ${m.to}`, 'Acme uses Vim');
});

test('corroboration in words — sessions and the basis mix, never a probability', () => {
  assert.equal(corroboration(2, [['stated', 2]]), '2 sessions · 2 stated');
  assert.equal(corroboration(1, [['stated', 1], ['implied', 1]]), '1 session · 1 stated, 1 implied');
  assert.equal(corroboration(0, []), 'no recorded evidence');
});

test('applyFilters: types, realms, basis, isolated, retired, candidates — and the edges only between kept nodes', () => {
  const g = graph();
  assert.equal(applyFilters(g, DEFAULT_FILTERS).nodes.length, 4);
  assert.equal(applyFilters(g, DEFAULT_FILTERS).edges.length, 2); // the candidate is hidden by default
  let r = applyFilters(g, { ...DEFAULT_FILTERS, types: new Set(['tool']) });
  assert.deepEqual(r.nodes.map((n) => n.id), ['b', 'c']);
  assert.equal(r.edges.length, 0); // Acme is gone: its edges go with it
  r = applyFilters(g, { ...DEFAULT_FILTERS, realms: new Set(['ward:x']) });
  assert.deepEqual(r.nodes.map((n) => n.id), ['d']);
  r = applyFilters(g, { ...DEFAULT_FILTERS, hideIsolated: true });
  assert.equal(r.nodes.length, 3);
  r = applyFilters(g, { ...DEFAULT_FILTERS, basis: new Set(['implied']) });
  assert.equal(r.edges.length, 1);
  r = applyFilters(g, { ...DEFAULT_FILTERS, showCandidates: true });
  assert.equal(r.edges.length, 3);
  r = applyFilters(g, { ...DEFAULT_FILTERS, showRetired: true });
  assert.equal(r.edges.length, 2); // nothing retired in the fixture: no change
});

test('searchIndex: names and aliases, the shorter name first', () => {
  const idx = searchIndex(graph());
  const hits = idx.search('acme');
  assert.equal(hits.length, 2); // "Acme" and its alias "Acme Corp"
  assert.equal(hits[0].name, 'Acme');
  assert.equal(hits[1].alias, 'Acme Corp');
  assert.equal(idx.search('corp')[0].name, 'Acme');
  assert.deepEqual(idx.search(''), []);
  assert.deepEqual(idx.search('zzz'), []);
});

test('legendRows: a type with its count, most frequent first', () => {
  assert.deepEqual(legendRows(graph().stats).map((r) => r.type), ['tool', 'organization', 'place']);
});
