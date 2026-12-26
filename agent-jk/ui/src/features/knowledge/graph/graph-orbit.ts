// The orbit layout — the galaxy grammar (borrowed from a reference map of
// an enterprise's integrations): each realm is a SUN with its own system;
// each entity type is a RING round its sun; each entity is a BODY on its
// type's ring. Pure TypeScript and deterministic — no simulation, so the
// same graph lays out the same way every time and a re-layout never
// reshuffles what the operator is looking at. The field layout
// (graph-layout.ts) stays for seeing clusters; this one is for hierarchy.
//
// Rules, each borrowed:
//   - a ring's radius grows with its population: every body gets a slot of
//     its own diameter plus a gap, so bodies never overlap on a ring;
//   - `other` is the outermost ring of every system, drawn dashed — the
//     untyped read at a glance;
//   - bodies on a ring are ordered so that connected ones sit close (a
//     breadth-first walk from the realm's hub gives each body a rank; the
//     rank fixes the sector), which keeps an edge short;
//   - suns are packed for the VIEWPORT: each system takes, of a lattice of
//     candidates (rows and columns come naturally) and a phyllotaxis spiral
//     round the centre (diagonals do), the one that lets the whole
//     arrangement be drawn largest — the smaller of the width and height
//     overruns, since a row wastes a tall canvas and a column a wide one —
//     and never overlaps another, whatever their number;
//   - the `legacy` realm is placed last, hugging the live arrangement from
//     OUTSIDE it — one distant, dim system, not two thirds of the centre.

import { bodyRadius, TYPE_ORDER } from './graph-style.ts';
import type { LayoutLink, LayoutNode } from './graph-layout.ts';

export type OrbitSun = { realm: string; x: number; y: number; r: number; system: number; count: number; legacy: boolean };
export type OrbitRing = { realm: string; type: string; x: number; y: number; r: number; count: number };
export type OrbitLayout = { suns: OrbitSun[]; rings: OrbitRing[] };

/** Ring order, inner to outer; `other` is last and dashed. */
export const RING_ORDER: readonly string[] = TYPE_ORDER;

/** Clear space round a sun before the first ring. */
export const SUN_CORE = 30;
/** Between a ring's bodies and the next ring's. */
export const RING_GAP = 26;
/** Between two bodies side by side on a ring. */
export const BODY_GAP = 9;
/** Between two realms' systems. */
export const SYSTEM_GAP = 56;

/** The realm order: the most populated first, `legacy` always last. */
export function realmOrder(counts: Map<string, number>): string[] {
  return [...counts.keys()].sort((a, b) => {
    if (a === 'legacy') return 1;
    if (b === 'legacy') return -1;
    return counts.get(b)! - counts.get(a)! || a.localeCompare(b);
  });
}

/** A breadth-first rank per node within its realm: the hub (highest degree)
 *  is 0, its neighbours follow, and an island (no path from the hub) ranks
 *  after everything reached — by name, so the order is stable. */
export function sectorRanks(nodes: LayoutNode[], links: LayoutLink[]): Map<string, number> {
  const ids = new Set(nodes.map((n) => n.id));
  const adj = new Map<string, string[]>();
  for (const l of links) {
    const s = typeof l.source === 'string' ? l.source : l.source.id;
    const t = typeof l.target === 'string' ? l.target : l.target.id;
    if (!ids.has(s) || !ids.has(t)) continue;
    (adj.get(s) ?? adj.set(s, []).get(s)!).push(t);
    (adj.get(t) ?? adj.set(t, []).get(t)!).push(s);
  }
  const hub = [...nodes].sort((a, b) => b.degree - a.degree || a.name.localeCompare(b.name))[0];
  const rank = new Map<string, number>();
  const seen = new Set<string>();
  let next = 0;
  const queue = hub ? [hub.id] : [];
  for (let head = 0; head < queue.length; head++) {
    const id = queue[head];
    if (seen.has(id)) continue;
    seen.add(id);
    rank.set(id, next++);
    for (const m of (adj.get(id) ?? []).slice().sort()) if (!seen.has(m)) queue.push(m);
  }
  for (const n of [...nodes].sort((a, b) => a.name.localeCompare(b.name))) {
    if (!rank.has(n.id)) rank.set(n.id, next++);
  }
  return rank;
}

/** The rings of one realm's system: a radius per type from its population.
 *  Returns the rings and the system's outer radius. */
export function ringsOf(realm: string, nodes: LayoutNode[], cx: number, cy: number): { rings: OrbitRing[]; outer: number } {
  const byType = new Map<string, LayoutNode[]>();
  for (const n of nodes) (byType.get(n.type) ?? byType.set(n.type, []).get(n.type)!).push(n);
  let cursor = SUN_CORE;
  let maxBody = 0;
  const rings: OrbitRing[] = [];
  for (const type of RING_ORDER) {
    const group = byType.get(type);
    if (!group) continue;
    const widest = Math.max(...group.map((n) => bodyRadius(n.records)));
    // The ring must be wide enough for every body to hold its slot.
    const needed = group.reduce((sum, n) => sum + 2 * bodyRadius(n.records) + BODY_GAP, 0) / (2 * Math.PI);
    const r = Math.max(cursor + maxBody + RING_GAP + widest, needed);
    rings.push({ realm, type, x: cx, y: cy, r, count: group.length });
    cursor = r;
    maxBody = widest;
  }
  return { rings, outer: cursor + maxBody };
}

/** Place the bodies: every node on its type's ring, in its sector. Writes
 *  x/y onto the given nodes and returns the suns and rings for the guides. */
export function orbitLayout(graph: { nodes: LayoutNode[]; links: LayoutLink[] }, width: number, height: number): OrbitLayout {
  const byRealm = new Map<string, LayoutNode[]>();
  for (const n of graph.nodes) (byRealm.get(n.realm) ?? byRealm.set(n.realm, []).get(n.realm)!).push(n);
  const counts = new Map([...byRealm].map(([r, ns]) => [r, ns.length]));
  const order = realmOrder(counts);
  // Each system's shape round a provisional centre (0, 0), then packed.
  const shaped = order.map((realm) => {
    const nodes = byRealm.get(realm)!;
    const ranks = sectorRanks(nodes, graph.links);
    const { rings, outer } = ringsOf(realm, nodes, 0, 0);
    for (const ring of rings) {
      const group = nodes.filter((n) => n.type === ring.type).sort((a, b) => ranks.get(a.id)! - ranks.get(b.id)! || a.name.localeCompare(b.name));
      const total = group.reduce((sum, n) => sum + 2 * bodyRadius(n.records) + BODY_GAP, 0);
      let cum = 0;
      for (const n of group) {
        const d = 2 * bodyRadius(n.records) + BODY_GAP;
        const a = -Math.PI / 2 + (2 * Math.PI * (cum + d / 2)) / total;
        cum += d;
        n.x = ring.r * Math.cos(a);
        n.y = ring.r * Math.sin(a);
        n.fx = null;
        n.fy = null;
        n.pinned = false;
      }
    }
    return { realm, nodes, rings, outer, count: nodes.length, legacy: realm === 'legacy' };
  });
  // Pack the suns. Every live system first, compactly: candidates on a
  // phyllotaxis spiral round the centre, and a system takes the candidate
  // that clears every placed system AND grows the bounding box least. Then
  // legacy, on a ring outside them all — the candidate nearest the box.
  type Placed = { realm: string; x: number; y: number; system: number };
  const placed: Placed[] = [];
  const clears = (x: number, y: number, system: number) => placed.every((p) => Math.hypot(p.x - x, p.y - y) >= p.system + system + SYSTEM_GAP);
  // The fit score of an arrangement: the larger of its two overruns of the
  // canvas. The map's fit draws it at 1 / score, so the smallest score is the
  // largest drawing.
  const fitScore = (extra: Placed[]) => {
    const all = [...placed, ...extra];
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const p of all) {
      x0 = Math.min(x0, p.x - p.system); y0 = Math.min(y0, p.y - p.system);
      x1 = Math.max(x1, p.x + p.system); y1 = Math.max(y1, p.y + p.system);
    }
    return Math.max(Math.max(1, x1 - x0) / Math.max(1, width), Math.max(1, y1 - y0) / Math.max(1, height));
  };
  // Candidates: a square lattice (its step clears two of the widest systems)
  // in rings out from the centre, then a phyllotaxis spiral between them.
  const widest = Math.max(...shaped.map((s) => s.outer));
  const step = 2 * widest + SYSTEM_GAP;
  const candidates: [number, number][] = [[0, 0]];
  for (let ring = 1; ring <= 6; ring++) {
    for (let i = -ring; i <= ring; i++) for (let j = -ring; j <= ring; j++) {
      if (Math.max(Math.abs(i), Math.abs(j)) === ring) candidates.push([i * step, j * step]);
    }
  }
  for (let i = 1; i < 240; i++) {
    const a = i * 2.399963229728653; // the golden angle
    const r = step * Math.sqrt(i) * 0.22;
    candidates.push([r * Math.cos(a), r * Math.sin(a)]);
  }
  for (const s of shaped) {
    if (s.legacy) continue;
    let best: { x: number; y: number; score: number } | null = null;
    for (const [x, y] of candidates) {
      if (!clears(x, y, s.outer)) continue;
      const score = fitScore([{ realm: s.realm, x, y, system: s.outer }]);
      if (!best || score < best.score) best = { x, y, score };
    }
    placed.push({ realm: s.realm, x: best!.x, y: best!.y, system: s.outer });
  }
  const legacy = shaped.find((s) => s.legacy);
  if (legacy) {
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const p of placed) {
      x0 = Math.min(x0, p.x - p.system); y0 = Math.min(y0, p.y - p.system);
      x1 = Math.max(x1, p.x + p.system); y1 = Math.max(y1, p.y + p.system);
    }
    // Candidates hug the live arrangement: along each ray from its centre,
    // just past the box the ray leaves — so legacy is outside every live
    // system, and no further than it needs to be.
    const cx = (x0 + x1) / 2, cy = (y0 + y1) / 2, hx = (x1 - x0) / 2, hy = (y1 - y0) / 2;
    let best: { x: number; y: number; score: number } | null = null;
    for (let i = 0; i < 144; i++) {
      const a = (2 * Math.PI * i) / 144;
      const c = Math.cos(a), s = Math.sin(a);
      const edge = Math.min(hx / Math.max(1e-6, Math.abs(c)), hy / Math.max(1e-6, Math.abs(s)));
      for (const extra of [SYSTEM_GAP, SYSTEM_GAP * 1.5, SYSTEM_GAP * 2.5]) {
        const r = edge + legacy.outer + extra;
        const x = cx + r * c, y = cy + r * s;
        if (!clears(x, y, legacy.outer)) continue;
        const score = fitScore([{ realm: legacy.realm, x, y, system: legacy.outer }]);
        if (!best || score < best.score) best = { x, y, score };
      }
    }
    placed.push({ realm: legacy.realm, x: best!.x, y: best!.y, system: legacy.outer });
  }
  // Centre the arrangement in the canvas.
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const p of placed) {
    x0 = Math.min(x0, p.x - p.system); y0 = Math.min(y0, p.y - p.system);
    x1 = Math.max(x1, p.x + p.system); y1 = Math.max(y1, p.y + p.system);
  }
  const dx = width / 2 - (x0 + x1) / 2, dy = height / 2 - (y0 + y1) / 2;
  const layout: OrbitLayout = { suns: [], rings: [] };
  for (const p of placed) {
    const s = shaped.find((q) => q.realm === p.realm)!;
    const x = p.x + dx, y = p.y + dy;
    for (const n of s.nodes) {
      n.x += x;
      n.y += y;
    }
    layout.suns.push({ realm: s.realm, x, y, r: SUN_CORE, system: p.system, count: s.count, legacy: s.legacy });
    for (const ring of s.rings) layout.rings.push({ ...ring, x, y });
  }
  return layout;
}
