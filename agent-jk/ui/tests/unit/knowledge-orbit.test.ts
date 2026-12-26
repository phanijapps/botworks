// Unit tests for the galaxy grammar (the orbit layout and the body's marks):
// each realm a sun, each type a ring, each entity a body — deterministic,
// never overlapping, `other` outermost, `legacy` furthest out; and a body's
// radius, stale share and state follow their one meaning. node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { orbitLayout, realmOrder, ringsOf, sectorRanks, BODY_GAP, RING_GAP, SUN_CORE, SYSTEM_GAP, type OrbitLayout } from '../../src/features/knowledge/graph/graph-orbit.ts';
import { bodyRadius, staleShareArc, statesOf, STATE_ORDER, type GraphNode, type KnowledgeGraph, type NodeState } from '../../src/features/knowledge/graph/graph-style.ts';
import { applyFilters, DEFAULT_FILTERS, inspectorModel } from '../../src/features/knowledge/graph/graph-inspector.ts';
import { toLayout } from '../../src/features/knowledge/graph/graph-layout.ts';

const node = (id: string, name: string, type: string, realm: string, records: number, over: Partial<GraphNode> = {}): GraphNode =>
  ({ id, name, type, realm, records, normalized_name: name.toLowerCase(), confidence: 0.5, mention_count: records, degree_in: 0, degree_out: 0, ...over }) as GraphNode;
const rel = (id: string, from: string, to: string, candidate = false) =>
  ({ id, from, to, type: 'related_to', confidence: 0.5, provenance: { source: 'distiller' }, created_at: '2026-12-20T00:00:00Z', support: 1, basis: { inferred: 1 }, first_supported_at: '2026-12-20T00:00:00Z', last_supported_at: '2026-12-20T00:00:00Z', type_status: 'accepted', candidate } as const);

// A graph with two wards and the legacy orphans: 20 entities per ward spread
// over three types, 40 under `other` in legacy, a hub in each ward.
function galaxy(): KnowledgeGraph {
  const items: GraphNode[] = [];
  const relationships = [];
  for (const [realm, tag] of [['ward:alpha', 'a'], ['ward:beta', 'b'], ['legacy', 'l']] as const) {
    const types = realm === 'legacy' ? ['other', 'other', 'other', 'other'] : ['person', 'tool', 'concept', 'other'];
    for (let i = 0; i < 40; i++) {
      const type = types[i % types.length];
      items.push(node(`e_${tag}${i}`, `${tag}${i}`, type, realm, (i % 7) + 1));
    }
    for (let i = 1; i < 12; i++) relationships.push(rel(`r_${tag}${i}`, `e_${tag}0`, `e_${tag}${i}`));
  }
  for (const n of items) {
    n.degree_out = relationships.filter((r) => r.from === n.id).length;
    n.degree_in = relationships.filter((r) => r.to === n.id).length;
  }
  return { items, relationships, stats: { entities: 120, relationships: relationships.length, isolated: 0, by_type: {}, by_realm: {}, by_basis: {}, proposals_pending: 0, dead_lettered_sessions: 0 } } as unknown as KnowledgeGraph;
}

function layout(g: KnowledgeGraph, w = 1200, h = 800): ReturnType<typeof toLayout> & { orbit: OrbitLayout } {
  const data = toLayout(g.items, g.relationships);
  const orbit = orbitLayout(data, w, h);
  return { ...data, orbit };
}

test('a body is its records: the area grows with the count, from a visible floor to a ceiling', () => {
  assert.ok(bodyRadius(0) >= 3 && bodyRadius(1) > bodyRadius(0));
  for (let r = 2; r < 200; r++) assert.ok(bodyRadius(r) >= bodyRadius(r - 1));
  assert.equal(bodyRadius(10_000), 26); // a mega-hub is not a moon
  assert.ok(Math.abs(bodyRadius(4) ** 2 / bodyRadius(1) ** 2 - 2.4) < 1.2); // roughly the area ratio, not the radius ratio
});

test('the stale share is a ring filled to it; no stale records, no ring', () => {
  assert.equal(staleShareArc(0, 10, 5), '');
  assert.equal(staleShareArc(undefined, 10, 5), '');
  const [on, off] = staleShareArc(3, 12, 5).split(' ').map(Number);
  const full = 2 * Math.PI * 5;
  assert.ok(Math.abs(on / full - 0.25) < 0.01 && Math.abs(off / full - 0.75) < 0.01);
  assert.ok(staleShareArc(20, 10, 5).split(' ')[0] === full.toFixed(2)); // never more than whole
});

test('a body\'s state, one meaning each: proposed, stale, candidate (every link inferred), isolated, untyped', () => {
  const edges = [rel('r1', 'x', 'y', true)];
  assert.deepEqual(statesOf(node('x', 'X', 'tool', 'user', 2, { proposed_records: 1, stale_records: 1 }), edges).sort(), ['candidate', 'proposed', 'stale']);
  assert.deepEqual(statesOf(node('y', 'Y', 'tool', 'user', 2), edges), ['candidate']);
  assert.deepEqual(statesOf(node('z', 'Z', 'other', 'user', 1), edges), ['isolated', 'untyped']);
  const mixed = [rel('r2', 'p', 'q', true), rel('r3', 'q', 'p', false)];
  assert.deepEqual(statesOf(node('p', 'P', 'tool', 'user', 1), mixed), []); // one stated link: not a candidate
  for (const s of STATE_ORDER) assert.ok(typeof s === 'string');
});

test('the state filter keeps a body that is in any chosen state; none chosen means all', () => {
  const g = galaxy();
  const all = applyFilters(g, { ...DEFAULT_FILTERS });
  assert.equal(all.nodes.length, 120);
  const untyped = applyFilters(g, { ...DEFAULT_FILTERS, states: new Set<NodeState>(['untyped']) });
  assert.equal(untyped.nodes.length, 60); // the 10 `other` per ward and all 40 of legacy
  const isolated = applyFilters(g, { ...DEFAULT_FILTERS, states: new Set<NodeState>(['isolated']) });
  assert.equal(isolated.nodes.length, 120 - 36); // a hub and its 11 neighbours per realm → 36 bodies with a link
  const proposed = applyFilters(g, { ...DEFAULT_FILTERS, states: new Set<NodeState>(['proposed']) });
  assert.equal(proposed.nodes.length, 0);
});

test('the inspector names the marks and the stale share', () => {
  const n = node('x', 'X', 'tool', 'ward:alpha', 4, { stale_records: 1, proposed_records: 2 });
  const m = inspectorModel(n, null, null, []);
  assert.deepEqual(m.states, ['proposed', 'stale', 'isolated']);
  assert.equal(m.node.stale_records, 1);
});

test('realmOrder: the most populated first, legacy always last', () => {
  assert.deepEqual(realmOrder(new Map([['legacy', 99], ['user', 5], ['ward:a', 12], ['ward:b', 12]])), ['ward:a', 'ward:b', 'user', 'legacy']);
});

test('sectorRanks: the hub is 0, its neighbours follow, an island ranks last', () => {
  const g = galaxy();
  const { nodes, links } = toLayout(g.items, g.relationships);
  const alpha = nodes.filter((n) => n.realm === 'ward:alpha');
  const ranks = sectorRanks(alpha, links);
  assert.equal(ranks.get('e_a0'), 0);
  // The hub's eleven neighbours take ranks 1..11 — in name order, so the order is stable whatever the input order.
  const linked = [...ranks.entries()].filter(([id]) => /^e_a(\d+)$/.test(id) && Number(id.slice(3)) < 12).map(([, r]) => r).sort((x, y) => x - y);
  assert.deepEqual(linked, Array.from({ length: 12 }, (_, i) => i));
  const island = [...ranks.entries()].filter(([id]) => Number(id.slice(3)) >= 12);
  assert.ok(island.every(([, r]) => r >= 12));
});

test('ringsOf: a ring wide enough for every body, other outermost, each ring beyond the last', () => {
  const g = galaxy();
  const { nodes } = toLayout(g.items, g.relationships);
  const alpha = nodes.filter((n) => n.realm === 'ward:alpha');
  const { rings, outer } = ringsOf('ward:alpha', alpha, 0, 0);
  assert.deepEqual(rings.map((r) => r.type), ['person', 'tool', 'concept', 'other']);
  let prev = SUN_CORE;
  for (const ring of rings) {
    const group = alpha.filter((n) => n.type === ring.type);
    const needed = group.reduce((sum, n) => sum + 2 * bodyRadius(n.records) + BODY_GAP, 0) / (2 * Math.PI);
    assert.ok(ring.r >= needed - 0.01, `${ring.type}: every body holds its slot`);
    assert.ok(ring.r > prev);
    prev = ring.r;
  }
  assert.ok(outer > prev);
});

test('orbitLayout: every body on its type\'s ring round its realm\'s sun; nothing overlaps; deterministic', () => {
  const g = galaxy();
  const a = layout(g);
  const b = layout(g);
  const pos = (l: typeof a) => l.nodes.map((n) => `${n.id}:${n.x.toFixed(3)},${n.y.toFixed(3)}`).sort();
  assert.deepEqual(pos(a), pos(b)); // the same graph, the same map
  assert.equal(a.orbit.suns.length, 3);
  assert.equal(a.orbit.suns[2].realm, 'legacy');
  for (const n of a.nodes) {
    const sun = a.orbit.suns.find((s) => s.realm === n.realm)!;
    const ring = a.orbit.rings.find((r) => r.realm === n.realm && r.type === n.type)!;
    const d = Math.hypot(n.x - sun.x, n.y - sun.y);
    assert.ok(Math.abs(d - ring.r) < 0.01, `${n.id} sits on the ${n.type} ring (${d} vs ${ring.r})`);
  }
  // Bodies never overlap: the distance between two bodies is at least the sum of their radii.
  for (let i = 0; i < a.nodes.length; i++) {
    for (let j = i + 1; j < a.nodes.length; j++) {
      const p = a.nodes[i], q = a.nodes[j];
      assert.ok(Math.hypot(p.x - q.x, p.y - q.y) >= bodyRadius(p.records) + bodyRadius(q.records) - 0.01, `${p.id} and ${q.id} overlap`);
    }
  }
  // Systems never overlap, and the whole arrangement is on the canvas.
  for (let i = 0; i < a.orbit.suns.length; i++) {
    for (let j = i + 1; j < a.orbit.suns.length; j++) {
      const p = a.orbit.suns[i], q = a.orbit.suns[j];
      assert.ok(Math.hypot(p.x - q.x, p.y - q.y) >= p.system + q.system + SYSTEM_GAP - 0.01, `${p.realm} and ${q.realm} systems overlap`);
    }
  }
  // The arrangement is centred on the canvas (the fit zooms it into view: a layout larger than the canvas is the fit's job, not the layout's).
  const box = { x0: Math.min(...a.orbit.suns.map((s) => s.x - s.system)), x1: Math.max(...a.orbit.suns.map((s) => s.x + s.system)), y0: Math.min(...a.orbit.suns.map((s) => s.y - s.system)), y1: Math.max(...a.orbit.suns.map((s) => s.y + s.system)) };
  assert.ok(Math.abs((box.x0 + box.x1) / 2 - 600) < 1 && Math.abs((box.y0 + box.y1) / 2 - 400) < 1, `centred: ${JSON.stringify(box)}`);
  assert.ok(box.x1 - box.x0 < 3600 && box.y1 - box.y0 < 2400, 'never absurdly larger than the canvas');
  // Packed for the viewport: the arrangement draws at least as large as the same systems in one row would.
  const fitOf = (w: number, h: number) => Math.max(w / 1200, h / 800);
  const laid = fitOf(box.x1 - box.x0, box.y1 - box.y0);
  const rowW = a.orbit.suns.reduce((sum, s) => sum + 2 * s.system, 0) + SYSTEM_GAP * (a.orbit.suns.length - 1);
  const row = fitOf(rowW, Math.max(...a.orbit.suns.map((s) => 2 * s.system)));
  assert.ok(laid <= row, `the layout draws at 1/${laid.toFixed(2)}, a row at 1/${row.toFixed(2)}`);
  // Legacy is the furthest system from the centre.
  const centre = { x: 600, y: 400 };
  const dist = (s: { x: number; y: number }) => Math.hypot(s.x - centre.x, s.y - centre.y);
  const legacy = a.orbit.suns.find((s) => s.realm === 'legacy')!;
  assert.ok(a.orbit.suns.every((s) => s.realm === 'legacy' || dist(legacy) > dist(s)));
  // Pinned nodes are released: an orbit has no pins of its own.
  assert.ok(a.nodes.every((n) => !n.pinned && n.fx === null));
});

test('orbitLayout on the window\'s own fixture: two suns, the ward\'s lone body on its ring', () => {
  const g: KnowledgeGraph = {
    items: [
      node('ent_acme', 'Acme', 'organization', 'user', 2, { degree_out: 2 }),
      node('ent_pnpm', 'pnpm', 'tool', 'user', 1, { degree_in: 1, degree_out: 1 }),
      node('ent_vim', 'Vim', 'tool', 'user', 1, { degree_in: 2 }),
      node('ent_lone', 'Lone', 'place', 'ward:market-watcher', 0),
    ],
    relationships: [rel('r1', 'ent_acme', 'ent_pnpm'), rel('r2', 'ent_acme', 'ent_vim')],
    stats: {} as KnowledgeGraph['stats'],
  };
  const { nodes, orbit } = layout(g, 900, 600);
  assert.deepEqual(orbit.suns.map((s) => s.realm), ['user', 'ward:market-watcher']);
  assert.deepEqual(orbit.rings.map((r) => `${r.realm}:${r.type}`).sort(), ['user:organization', 'user:tool', 'ward:market-watcher:place']);
  const lone = nodes.find((n) => n.id === 'ent_lone')!;
  const ward = orbit.suns.find((s) => s.realm === 'ward:market-watcher')!;
  const ring = orbit.rings.find((r) => r.realm === 'ward:market-watcher')!;
  assert.ok(Math.abs(Math.hypot(lone.x - ward.x, lone.y - ward.y) - ring.r) < 0.01);
  assert.ok(RING_GAP > 0);
});
