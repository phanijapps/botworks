// Unit tests for the knowledge map's pure modules (knowledge-graph D2/D3):
// the layout's forces and geometry, and the style rules. node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { bounds, curveControl, fitTransform, linkDistance, pin, radiusOf, toLayout, trimToCircle, typeRing, unpinAll } from '../../src/features/knowledge/graph/graph-layout.ts';
import { dashFor, edgeOpacity, neighbourhood, normalise, realmHues, shortLabel, showLabel, statsLine, typeRole } from '../../src/features/knowledge/graph/graph-style.ts';
import type { KnowledgeGraph } from '../../src/features/knowledge/graph/graph-style.ts';

function graph(over: Partial<KnowledgeGraph> = {}): KnowledgeGraph {
  return {
    items: [
      { id: 'a', type: 'organization', name: 'Acme', normalized_name: 'acme', confidence: 0.5, mention_count: 1, degree_in: 0, degree_out: 2, records: 2 },
      { id: 'b', type: 'tool', name: 'pnpm', normalized_name: 'pnpm', confidence: 0.5, mention_count: 1, degree_in: 1, degree_out: 1, records: 1 },
      { id: 'c', type: 'tool', name: 'Vim', normalized_name: 'vim', confidence: 0.5, mention_count: 1, degree_in: 2, degree_out: 0, records: 1 },
    ],
    relationships: [
      { id: 'r1', from: 'a', to: 'b', type: 'uses', confidence: 0.9, provenance: { source: 'distiller' }, created_at: '2026-12-20T00:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted' },
      { id: 'r2', from: 'a', to: 'c', type: 'uses', confidence: 0.7, provenance: { source: 'distiller' }, created_at: '2026-12-20T00:00:00Z', support: 1, basis: { implied: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted' },
      { id: 'r3', from: 'b', to: 'c', type: 'related_to', confidence: 0.5, provenance: { source: 'distiller' }, created_at: '2026-12-20T00:00:00Z', support: 1, basis: { inferred: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted', candidate: true },
    ],
    stats: { entities: 3, relationships: 3, isolated: 0, by_type: { organization: 1, tool: 2 }, by_realm: { user: 3 }, by_basis: { stated: 1, implied: 1, inferred: 1 }, proposals_pending: 0, dead_lettered_sessions: 0 },
    ...over,
  } as KnowledgeGraph;
}

test('toLayout: degree from both directions, the dominant basis per edge, a dangling edge dropped', () => {
  const { nodes, links } = toLayout(graph().items, [...graph().relationships, { ...graph().relationships[0], id: 'x', to: 'ent_nope' }]);
  assert.equal(nodes.length, 3);
  assert.equal(nodes[0].degree, 2);
  assert.equal(nodes[2].degree, 2);
  assert.deepEqual(links.map((l) => [l.id, l.basis, l.candidate]), [['r1', 'stated', false], ['r2', 'implied', false], ['r3', 'inferred', true]]);
});

test('the hero radius grows with degree, monotonically and from a floor', () => {
  assert.equal(radiusOf(0), 5);
  assert.ok(radiusOf(2) > radiusOf(1) && radiusOf(1) > radiusOf(0));
  assert.ok(radiusOf(100) < 20); // logarithmic: a mega-hub never swallows the map
});

test('spring length by basis: a stated edge is shorter than an inferred one; an unrecorded one sits between', () => {
  assert.ok(linkDistance('stated') < linkDistance('implied'));
  assert.ok(linkDistance('implied') < linkDistance('inferred'));
  assert.equal(linkDistance('unrecorded'), 110);
});

test('typeRing: n points ≥ 24° apart on a circle, a lone type at the centre', () => {
  const ring = typeRing(['a', 'b', 'c'], 100, 200, 150);
  assert.equal(ring.length, 3);
  for (const p of ring) assert.ok(Math.abs(Math.hypot(p.x - 200, p.y - 150) - 100) < 1e-9);
  assert.deepEqual(typeRing(['only'], 100, 0, 0), [{ type: 'only', x: 0, y: 0 }]);
});

test('pin holds a node; unpinAll releases every one', () => {
  const { nodes } = toLayout(graph().items, graph().relationships);
  pin(nodes[0], 10, 20);
  assert.equal(nodes[0].pinned, true);
  assert.equal(nodes[0].fx, 10);
  unpinAll(nodes);
  assert.equal(nodes[0].pinned, false);
  assert.equal(nodes[0].fx, null);
});

test('bounds and fitTransform: a box centred into the viewport, clamped to the zoom range', () => {
  const { nodes } = toLayout(graph().items, graph().relationships);
  nodes[0].x = 0; nodes[0].y = 0; nodes[1].x = 100; nodes[1].y = 50; nodes[2].x = 50; nodes[2].y = 25;
  assert.deepEqual(bounds(nodes), { x0: 0, y0: 0, x1: 100, y1: 50 });
  const t = fitTransform({ x0: 0, y0: 0, x1: 100, y1: 50 }, 400, 400, 50);
  assert.ok(t.k > 1 && t.k <= 4); // a small graph scales up to fill
  assert.ok(Math.abs(t.x + t.k * 50 - 200) < 1e-9); // the box's centre lands on the viewport's
  assert.equal(fitTransform({ x0: 0, y0: 0, x1: 100000, y1: 100000 }, 400, 400).k, 0.25); // a huge one never shrinks past the floor
  assert.equal(bounds([]), null);
});

test('curveControl bows opposite edges to opposite sides; trimToCircle stops an edge at the rim', () => {
  const ab = curveControl(0, 0, 100, 0);
  const ba = curveControl(100, 0, 0, 0);
  assert.ok(ab.cy > 0 && ba.cy < 0); // perpendicular, opposite signs
  assert.ok(Math.abs(ab.cx - 50) < 1e-9);
  assert.deepEqual(trimToCircle(0, 0, 100, 0, 10), { x: 90, y: 0 });
  assert.deepEqual(trimToCircle(0, 0, 0, 0, 10), { x: 0, y: 0 }); // degenerate: no NaN
});

test('dashFor: the audit trail as the dash pattern', () => {
  assert.equal(dashFor('stated', false, 'accepted'), '');
  assert.equal(dashFor('implied', false, 'accepted'), '6 3');
  assert.equal(dashFor('inferred', false, 'accepted'), '2 3');
  assert.equal(dashFor('unrecorded', false, 'accepted'), '1 3');
  assert.equal(dashFor('stated', false, 'retired'), '10 4 2 4');
  assert.equal(dashFor('stated', true, 'accepted'), '2 4'); // a candidate, whatever its basis
});

test('edgeOpacity rises with confidence inside [0.35, 0.85]; showLabel by degree, zoom or focus', () => {
  assert.equal(edgeOpacity(0), 0.35);
  assert.equal(edgeOpacity(1), 0.85);
  assert.equal(edgeOpacity(2), 0.85); // clamped
  assert.equal(showLabel(3, 1, false), true);
  assert.equal(showLabel(1, 1, false), false);
  assert.equal(showLabel(1, 1.4, false), true);
  assert.equal(showLabel(1, 1, true), true);
});

test('roles: a known type maps to its role token, an unknown one to other; each realm its ring colour — a ward its own hue, the same wherever it is drawn', () => {
  assert.equal(typeRole('person'), '--ds-graph-type-person');
  assert.equal(typeRole('gizmo'), '--ds-graph-type-other');
  const hue = realmHues(['legacy', 'user', 'ward:pixelforge', 'ward:bookbinder']);
  assert.equal(hue('user'), 'var(--ds-color-accent)');
  assert.equal(hue('legacy'), 'var(--ds-color-border-strong)');
  assert.equal(hue('(none)'), 'var(--ds-color-border)');
  // Wards take a hue by alphabetical order, never the order they happened to arrive in.
  assert.equal(hue('ward:bookbinder'), 'var(--ds-graph-type-person)');
  assert.equal(hue('ward:pixelforge'), 'var(--ds-graph-type-organization)');
  const again = realmHues(['ward:pixelforge', 'ward:bookbinder']);
  assert.equal(again('ward:pixelforge'), hue('ward:pixelforge'));
  // A seventh ward wraps round the six hues.
  const many = realmHues(['ward:a', 'ward:b', 'ward:c', 'ward:d', 'ward:e', 'ward:f', 'ward:g']);
  assert.equal(many('ward:a'), many('ward:g'));
});

test('neighbourhood, shortLabel, normalise, statsLine', () => {
  const g = graph();
  assert.deepEqual([...neighbourhood('b', g.relationships)].sort(), ['a', 'b', 'c']);
  assert.deepEqual([...neighbourhood('zzz', g.relationships)], ['zzz']);
  assert.equal(shortLabel('a'.repeat(40)), 'a'.repeat(27) + '…');
  assert.equal(shortLabel('short'), 'short');
  const n = normalise({ ...g, items: [{ ...g.items[0], type: undefined, realm: undefined } as unknown as KnowledgeGraph['items'][number]] });
  assert.equal(n.items[0].type, 'other');
  assert.equal(n.items[0].realm, '(none)');
  assert.equal(statsLine(g.stats, 3), '3 entities · 3 relationships · 2 types · 0 isolated');
  assert.equal(statsLine({ ...g.stats, dead_lettered_sessions: 6 }, 3), '3 entities · 3 relationships · 2 types · 0 isolated · 6 sessions dead-lettered');
  assert.equal(statsLine({ ...g.stats, entities: 3000 }, 2000), '3000 entities · 3 relationships · 2 types · 0 isolated — showing 2000 of 3000');
});
