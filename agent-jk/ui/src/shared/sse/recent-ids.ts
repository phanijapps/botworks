// A bounded "have I seen this id" set: keeps the most recent `cap` ids
// in insertion order and forgets the oldest. The SSE timeline dedupes
// replayed frames by id (workspace-panels G1 F4: the set used to grow
// for as long as a session stayed open). Pure TS — unit-tested in
// tests/unit/recent-ids.test.ts.

export class RecentIds {
  private readonly ids = new Set<string>();
  private readonly cap: number;
  // Erasable TypeScript only (a plain field, no parameter property): this
  // module runs under Node's type stripping in the unit tests.
  constructor(cap: number) {
    if (!(cap > 0)) throw new Error(`RecentIds: cap must be positive, got ${cap}`);
    this.cap = cap;
  }

  /** Record an id; true when it is new, false when it was seen. */
  add(id: string): boolean {
    if (this.ids.has(id)) return false;
    this.ids.add(id);
    if (this.ids.size > this.cap) {
      const oldest = this.ids.values().next().value;
      if (oldest !== undefined) this.ids.delete(oldest);
    }
    return true;
  }

  has(id: string): boolean {
    return this.ids.has(id);
  }

  clear(): void {
    this.ids.clear();
  }

  get size(): number {
    return this.ids.size;
  }
}
