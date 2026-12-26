// The force-directed layout (knowledge-graph D2): d3-force under a small
// renderer-agnostic API. Pure TypeScript — no Svelte, no DOM — so the
// forces, the pin/unpin model and the convergence can be unit-tested.
// The SVG renderer (ForceMap.svelte) reads `nodes` on every tick; the
// same store would feed a canvas or WebGL renderer past the SVG ceiling.
//
// The forces, chosen for a typed knowledge graph rather than a social one:
//   - charge (many-body, Barnes–Hut) spreads nodes apart, weaker for leaves
//     so a hub keeps its satellites close instead of shedding them;
//   - link springs pull endpoints together — shorter for a stated edge
//     (its evidence is firmer) than an inferred one;
//   - collide keeps labels from stacking (a radius from the node's degree);
//   - x/y by TYPE pull each type toward its own point on a ring, so the
//     map reads as clusters of meaning rather than one blob;
//   - center holds the whole graph on the canvas.

import { forceCenter, forceCollide, forceLink, forceManyBody, forceSimulation, forceX, forceY, type Simulation, type SimulationNodeDatum } from 'd3-force';
import { bodyRadius, type GraphNode, type GraphRelationship } from './graph-style.ts';

export type LayoutNode = SimulationNodeDatum & {
  id: string;
  name: string;
  type: string;
  realm: string;
  degree: number;
  records: number;
  /** The dream's marks on the entity (the map's state): records flagged stale, open proposals. */
  stale: number;
  proposed: number;
  /** The renderer reads these on every tick. */
  x: number;
  y: number;
  /** A pinned node stays where the operator dragged it (fx/fy set). */
  pinned: boolean;
};

export type LayoutLink = { source: string | LayoutNode; target: string | LayoutNode; id: string; type: string; basis: string; candidate: boolean };

export type TypePoint = { type: string; x: number; y: number };

/** Points on a ring for each type, in the order the types first appear —
 *  stable for a given graph, so a re-layout does not reshuffle clusters. */
export function typeRing(types: string[], radius: number, cx = 0, cy = 0): TypePoint[] {
  const out: TypePoint[] = [];
  const n = Math.max(1, types.length);
  types.forEach((type, i) => {
    // Start at the top, go clockwise; a lone type sits at the centre.
    const a = -Math.PI / 2 + (2 * Math.PI * i) / n;
    out.push({ type, x: cx + (n === 1 ? 0 : radius * Math.cos(a)), y: cy + (n === 1 ? 0 : radius * Math.sin(a)) });
  });
  return out;
}

/** The node radius from its degree — the map's "hero" sizing. */
export function radiusOf(degree: number): number {
  return 5 + 2.4 * Math.log1p(Math.max(0, degree));
}

/** Spring length by basis: a stated edge is shorter than an inferred one. */
export function linkDistance(basis: string): number {
  switch (basis) {
    case 'stated':
      return 70;
    case 'implied':
      return 95;
    case 'inferred':
      return 130;
    default:
      return 110; // unrecorded / legacy: no evidence either way
  }
}

/** The dominant basis of an edge, from its basis counts. */
export function dominantBasis(basis: Record<string, number> | undefined): string {
  if (!basis) return 'unrecorded';
  let best = 'unrecorded';
  let n = 0;
  for (const [k, v] of Object.entries(basis)) {
    if (v > n) {
      n = v;
      best = k;
    }
  }
  return best;
}

/** Build the layout's nodes and links from the payload. */
export function toLayout(nodes: GraphNode[], edges: GraphRelationship[]): { nodes: LayoutNode[]; links: LayoutLink[] } {
  const layout: LayoutNode[] = nodes.map((n) => ({
    id: n.id,
    name: n.name,
    type: n.type || 'other',
    realm: n.realm || '(none)',
    degree: n.degree_in + n.degree_out,
    records: n.records,
    stale: n.stale_records ?? 0,
    proposed: n.proposed_records ?? 0,
    x: 0,
    y: 0,
    pinned: false,
  }));
  const byId = new Map(layout.map((n) => [n.id, n]));
  const links: LayoutLink[] = [];
  for (const e of edges) {
    const s = byId.get(e.from);
    const t = byId.get(e.to);
    if (!s || !t) continue;
    links.push({ source: s, target: t, id: e.id, type: e.type, basis: dominantBasis(e.basis), candidate: e.candidate ?? false });
  }
  return { nodes: layout, links };
}

export type LayoutOptions = { width: number; height: number; reducedMotion: boolean; charge?: number };

/** The simulation with the forces above. `onTick` fires on every step. */
export function createSimulation(graph: { nodes: LayoutNode[]; links: LayoutLink[] }, opts: LayoutOptions, onTick: () => void): Simulation<LayoutNode, LayoutLink> {
  const types = [...new Set(graph.nodes.map((n) => n.type))];
  const ring = typeRing(types, Math.min(opts.width, opts.height) * 0.32, opts.width / 2, opts.height / 2);
  const point = new Map(ring.map((p) => [p.type, p]));
  // Enter at the type's point, with a little jitter so identical starts do not stack.
  for (const n of graph.nodes) {
    const p = point.get(n.type) ?? { x: opts.width / 2, y: opts.height / 2 };
    n.x = p.x + (Math.random() - 0.5) * 24;
    n.y = p.y + (Math.random() - 0.5) * 24;
  }
  const charge = opts.charge ?? -140;
  const sim = forceSimulation<LayoutNode, LayoutLink>(graph.nodes)
    .force('charge', forceManyBody<LayoutNode>().strength((n) => (n.degree === 0 ? charge * 0.45 : charge)).theta(0.9))
    .force('link', forceLink<LayoutNode, LayoutLink>(graph.links).id((n) => n.id).distance((l) => linkDistance(l.basis)).strength(0.6))
    .force('collide', forceCollide<LayoutNode>().radius((n) => Math.max(radiusOf(n.degree), bodyRadius(n.records)) + 14))
    .force('x', forceX<LayoutNode>((n) => point.get(n.type)?.x ?? opts.width / 2).strength(0.06))
    .force('y', forceY<LayoutNode>((n) => point.get(n.type)?.y ?? opts.height / 2).strength(0.06))
    .force('center', forceCenter(opts.width / 2, opts.height / 2).strength(0.05))
    .alphaDecay(0.03)
    .velocityDecay(0.35)
    .on('tick', onTick);
  if (opts.reducedMotion) {
    // Converge before the first paint: no motion at all.
    sim.stop();
    for (let i = 0; i < 300; i++) sim.tick();
    sim.alpha(0);
  } else {
    // Settle MOST of the way synchronously, then let the last stretch animate:
    // d3's timer is throttled in an unfocused or background window, and
    // waiting ~90 timer ticks for alpha to fall below 0.05 took ~10 s there
    // (the map sat unformed and unfitted). 60 synchronous ticks reach the
    // readable shape; the rest plays out visibly when the window is focused.
    sim.stop();
    for (let i = 0; i < 60; i++) sim.tick();
    sim.alpha(0.1).restart();
  }
  return sim;
}

/** Pin a node where the operator dropped it (the simulation keeps it there). */
export function pin(node: LayoutNode, x: number, y: number): void {
  node.fx = x;
  node.fy = y;
  node.pinned = true;
}

/** Release every pinned node (Re-layout). */
export function unpinAll(nodes: LayoutNode[]): void {
  for (const n of nodes) {
    n.fx = null;
    n.fy = null;
    n.pinned = false;
  }
}

/** The bounding box of the nodes, for fit — empty when there are none. */
export function bounds(nodes: LayoutNode[]): { x0: number; y0: number; x1: number; y1: number } | null {
  if (nodes.length === 0) return null;
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const n of nodes) {
    if (n.x === undefined || n.y === undefined) continue;
    x0 = Math.min(x0, n.x);
    y0 = Math.min(y0, n.y);
    x1 = Math.max(x1, n.x);
    y1 = Math.max(y1, n.y);
  }
  return Number.isFinite(x0) ? { x0, y0, x1, y1 } : null;
}

/** The transform that fits a box into a viewport with padding, clamped to
 *  the zoom range: `{ k, x, y }` as d3-zoom spells it. */
export function fitTransform(box: { x0: number; y0: number; x1: number; y1: number }, width: number, height: number, padding = 48, minK = 0.25, maxK = 4): { k: number; x: number; y: number } {
  const bw = Math.max(1, box.x1 - box.x0);
  const bh = Math.max(1, box.y1 - box.y0);
  const k = Math.min(maxK, Math.max(minK, Math.min((width - 2 * padding) / bw, (height - 2 * padding) / bh)));
  return { k, x: width / 2 - (k * (box.x0 + box.x1)) / 2, y: height / 2 - (k * (box.y0 + box.y1)) / 2 };
}

/** A quadratic curve's control point, offset perpendicular to the chord so
 *  opposite edges (A→B and B→A) never overlap. */
export function curveControl(ax: number, ay: number, bx: number, by: number, curvature = 0.18): { cx: number; cy: number } {
  const dx = bx - ax, dy = by - ay;
  const len = Math.hypot(dx, dy) || 1;
  return { cx: (ax + bx) / 2 - (dy / len) * len * curvature, cy: (ay + by) / 2 + (dx / len) * len * curvature };
}

/** Where a chord meets a node's circle, so an edge stops at its rim. */
export function trimToCircle(fromX: number, fromY: number, toX: number, toY: number, r: number): { x: number; y: number } {
  const dx = toX - fromX, dy = toY - fromY;
  const len = Math.hypot(dx, dy) || 1;
  return { x: toX - (dx / len) * r, y: toY - (dy / len) * r };
}
