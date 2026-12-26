// Unit tests for the Memory view's pure rules (memory-browse task 2.1):
// filters → params, the card model, the neighbour list, the radial layout,
// the keyboard cursor and the latest-request guard. node:test.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { cardModel, createLatest, formatWhen, moveCursor, neighbourRows, radialLayout, recordPreview, statusLine, toRecallParams, typeLabel, DEFAULT_FILTERS, type Entity, type Dossier, type RecallHit, type Relationship, FLAG_ORDER, FLAG_TEXT, flagGroups, flagSummary, selectionKeepable, type Flag } from '../../src/features/memory/memory-rules.ts';

const NOW = Date.parse('2026-11-30T12:00:00Z');

test('procedure previews expose plain-language steps without requiring JSON on the card', () => {
  const source = '{"name":"package_setup","description":"Set up local tooling","steps":["Install",null,"Configure"]}';
  assert.deepEqual(recordPreview('procedure', source), { title: 'package setup', text: 'Set up local tooling', steps: ['Install', 'Configure'], structured: true });
  assert.equal(recordPreview('fact', source).text, source);
  assert.equal(recordPreview('procedure', '{not json').text, '{not json');
  assert.equal(recordPreview('fact', 'a'.repeat(281)).text, 'a'.repeat(280) + '…');
});

function hit(over: Partial<RecallHit['record']> = {}): RecallHit {
  return {
    record: {
      id: 'mem_1', kind: 'fact', subject: 'user', content: 'Uses pnpm', confidence: 0.9, status: 'active',
      provenance: { source: 'distiller', session_id: 'sess_3f' }, mention_count: 4, created_at: '2026-11-29T10:00:00Z', updated_at: '2026-11-29T10:00:00Z',
      ...over,
    },
    score: 0.42,
    lanes: ['keyword', 'vector'],
  };
}

test('filters become the recall params; blanks are omitted', () => {
  const p = toRecallParams({ ...DEFAULT_FILTERS, query: '  package manager ', kinds: ['fact', 'preference'], tags: ['user.tooling'], limit: 5 });
  assert.deepEqual(p, { q: 'package manager', kinds: 'fact,preference', tags: 'user.tooling', limit: 5 });
  const bare = toRecallParams(DEFAULT_FILTERS);
  assert.deepEqual(bare, { q: '', limit: 20 });
  const dated = toRecallParams({ ...DEFAULT_FILTERS, since: '2026-11-01' });
  assert.equal(dated.since, new Date('2026-11-01').toISOString());
});

test('the card model names who learned it and how confident it is', () => {
  const c = cardModel(hit());
  assert.equal(c.band, 'high');
  assert.equal(c.provenance, 'distilled from sess_3f');
  assert.equal(c.sourceSession, 'sess_3f');
  assert.equal(c.confirmed, 4);
  assert.equal(c.superseded, false);
  const agent = cardModel(hit({ provenance: { source: 'agent', agent_id: 'researcher' } }));
  assert.equal(agent.provenance, 'learned by researcher');
  assert.equal(agent.sourceSession, '');
  const low = cardModel(hit({ confidence: 0.3 }));
  assert.equal(low.band, 'low');
  const corrected = cardModel(hit({ status: 'superseded', superseded_by: 'mem_2' }));
  assert.equal(corrected.superseded, true);
  assert.equal(corrected.correction, 'mem_2');
});

test('time hints', () => {
  assert.equal(formatWhen('2026-11-30T09:00:00Z', NOW), 'today');
  assert.equal(formatWhen('2026-11-29T09:00:00Z', NOW), 'yesterday');
  assert.equal(formatWhen('2026-11-18T09:00:00Z', NOW), '12 days ago');
  assert.equal(formatWhen(undefined, NOW), '');
  assert.equal(formatWhen('garbage', NOW), '');
});

const anchor: Entity = { id: 'ent_1', type: 'tool', name: 'Neovim', normalized_name: 'neovim', confidence: 0.7, mention_count: 3 };
const vim: Entity = { id: 'ent_2', type: 'tool', name: 'Vim', normalized_name: 'vim', confidence: 0.7, mention_count: 1 };
const acme: Entity = { id: 'ent_3', type: 'organization', name: 'Acme', normalized_name: 'acme', confidence: 0.7, mention_count: 1 };
const dossier: Dossier = {
  entity: anchor,
  records: { items: [] },
  neighborhood: {
    entities: [anchor, vim, acme],
    relationships: [
      { id: 'r1', from: 'ent_1', to: 'ent_2', type: 'similar_to', confidence: 0.5, provenance: { source: 'distiller' }, created_at: '2026-11-30T12:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'accepted' },
      { id: 'r2', from: 'ent_3', to: 'ent_1', type: 'uses', confidence: 0.9, provenance: { source: 'distiller' }, created_at: '2026-11-30T12:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'accepted' },
    ],
  },
};

test('the neighbour list groups parallel edges under one neighbour, sorted by name, with verb and direction', () => {
  const names = new Map(dossier.neighborhood.entities.map((e) => [e.id, e.name]));
  const rows = neighbourRows(dossier, 'ent_1', names);
  assert.deepEqual(rows.map((r) => [r.name, r.rels.map((x) => [x.verb, x.direction])]), [['Acme', [['uses', 'in']]], ['Vim', [['similar_to', 'out']]]]);
  // two verbs to the same neighbour: ONE row, ONE node, two relationships
  const parallel = { ...dossier, neighborhood: { entities: dossier.neighborhood.entities, relationships: [...dossier.neighborhood.relationships, { id: 'r3', from: 'ent_1', to: 'ent_2', type: 'forked_from', confidence: 0.6, provenance: { source: 'distiller' as const }, created_at: '2026-11-30T12:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'accepted' } as Relationship] } };
  const pr = neighbourRows(parallel, 'ent_1', names);
  assert.equal(pr.length, 2);
  assert.deepEqual(pr.find((r) => r.id === 'ent_2')?.rels.map((x) => x.verb), ['similar_to', 'forked_from']);
  // an edge between two NEIGHBOURS (not to the anchor) is not a neighbour row
  const side = { ...dossier, neighborhood: { entities: dossier.neighborhood.entities, relationships: [{ id: 'r9', from: 'ent_2', to: 'ent_3', type: 'knows', confidence: 0.5, provenance: { source: 'distiller' as const }, created_at: '2026-11-30T12:00:00Z', support: 1, basis: { stated: 1 }, first_supported_at: '2026-11-30T12:00:00Z', last_supported_at: '2026-11-30T12:00:00Z', type_status: 'accepted' } as Relationship] } };
  assert.deepEqual(neighbourRows(side, 'ent_1', names), []);
});

test('the radial layout is stable and inside the canvas', () => {
  const rows = neighbourRows(dossier, 'ent_1', new Map());
  const a = radialLayout('ent_1', rows, 320);
  const b = radialLayout('ent_1', rows, 320);
  assert.deepEqual(a, b);
  assert.deepEqual(a.anchor, { id: 'ent_1', x: 160, y: 160 });
  for (const n of a.nodes) {
    assert.ok(n.x >= 0 && n.x <= 320 && n.y >= 0 && n.y <= 320);
  }
  assert.equal(a.nodes.length, 2);
  assert.notEqual(a.nodes[0].id, a.nodes[1].id);
});

test('status line, type label, cursor and the latest guard', () => {
  assert.equal(statusLine('Neovim', 'tool · editor', 1), 'Centred on Neovim (tool · editor), 1 neighbour');
  assert.equal(statusLine('Neovim', 'tool', 3), 'Centred on Neovim (tool), 3 neighbours');
  assert.equal(typeLabel({ ...anchor, ontology_type: 'editor' }), 'tool · editor');
  assert.equal(typeLabel({ ...anchor, ontology_type: 'tool' }), 'tool');
  assert.equal(typeLabel(anchor), 'tool');
  assert.equal(moveCursor(-1, 1, 3), 0);
  assert.equal(moveCursor(0, -1, 3), 2);
  assert.equal(moveCursor(2, 1, 3), 0);
  assert.equal(moveCursor(0, 1, 0), -1);
  const latest = createLatest();
  const t1 = latest.next();
  const t2 = latest.next();
  assert.equal(latest.isCurrent(t1), false);
  assert.equal(latest.isCurrent(t2), true);
});

test('the flagged list: rows filed under their FIRST flag in the dream\'s order, empty groups left out', () => {
  const rows = [
    { record: { id: 'c' }, flags: ['correction' as Flag, 'stale' as Flag] },
    { record: { id: 'd' }, flags: ['merge_candidate' as Flag] },
    { record: { id: 'a' }, flags: ['stale' as Flag, 'consolidated' as Flag] },
    { record: { id: 'e' }, flags: ['correction' as Flag] },
    { record: { id: 'b' }, flags: ['consolidated' as Flag] },
  ];
  const groups = flagGroups(rows);
  assert.deepEqual(groups.map((g) => [g.flag, g.rows.map((r) => r.record.id)]), [
    ['stale', ['a']], ['consolidated', ['b']], ['merge_candidate', ['d']], ['correction', ['c', 'e']],
  ]);
  // The rows keep their whole shape for the pane.
  assert.deepEqual(groups[0].rows[0].flags, ['stale', 'consolidated']);
});

test('Keep is offered only where keeping means something: a proposed correction is applied or dismissed, never kept', () => {
  assert.equal(selectionKeepable([]), false);
  assert.equal(selectionKeepable([{ flags: ['stale' as Flag] }, { flags: ['merge_candidate' as Flag] }]), true);
  assert.equal(selectionKeepable([{ flags: ['stale' as Flag] }, { flags: ['correction' as Flag] }]), false);
  // A correction filed under a keepable first flag is still only as keepable as that first flag.
  assert.equal(selectionKeepable([{ flags: ['stale' as Flag, 'correction' as Flag] }]), true);
  for (const f of FLAG_ORDER) assert.equal(FLAG_TEXT[f].keep, f !== 'correction');
});

test('the flag summary names every count once, in words, and nothing when nothing is flagged', () => {
  const zero = { stale: 0, consolidated: 0, merge_candidate: 0, correction: 0 };
  assert.equal(flagSummary(zero), '');
  assert.equal(flagSummary({ ...zero, stale: 1 }), '1 stale');
  assert.equal(flagSummary({ stale: 2, consolidated: 1, merge_candidate: 1, correction: 3 }), '2 stale · 1 consolidated · 1 near-duplicate · 3 proposed corrections');
});
