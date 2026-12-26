import { test } from 'node:test';
import assert from 'node:assert/strict';
import { WorkspaceReads } from '../../src/features/memory/workspace-reads.ts';

const ok = (value: string) => ({ ok: true as const, value });

test('identical active reads share one request; aborting one reader leaves the other running', async () => {
  const reads = new WorkspaceReads();
  let starts = 0;
  let wire: AbortSignal | undefined;
  let finish!: (value: ReturnType<typeof ok>) => void;
  const fetch = (signal: AbortSignal) => {
    starts++;
    wire = signal;
    return new Promise<ReturnType<typeof ok>>((resolve) => { finish = resolve; });
  };
  const first = new AbortController();
  const next = new AbortController();
  const a = reads.get('edge', ['r1', 20], first.signal, fetch);
  const b = reads.get('edge', ['r1', 20], next.signal, fetch);
  assert.equal(starts, 1);
  first.abort();
  assert.equal((await a).ok, false);
  assert.equal(wire?.aborted, false);
  finish(ok('edge'));
  const snapshot = await b;
  assert.ok(snapshot.loadedAt);
  assert.deepEqual(await reads.get('edge', ['r1', 20], next.signal, fetch), snapshot);
  assert.equal(starts, 1);
});

test('clearing or cancelling prevents a late result from warming the cache', async () => {
  const reads = new WorkspaceReads();
  for (const cancel of ['clear', 'last reader'] as const) {
    let finish!: (value: ReturnType<typeof ok>) => void;
    const first = new AbortController();
    const a = reads.get('detail', cancel, first.signal, () => new Promise<ReturnType<typeof ok>>((resolve) => { finish = resolve; }));
    if (cancel === 'clear') reads.clear();
    else first.abort();
    finish(ok('stale'));
    assert.equal((await a).ok, false);
    const fresh = await reads.get('detail', cancel, new AbortController().signal, async () => ok('fresh'));
    assert.ok(fresh.ok);
    assert.equal(fresh.value, 'fresh');
  }
});

test('errors are not stored and the oldest successful snapshot is evicted at 24 entries', async () => {
  const reads = new WorkspaceReads();
  const signal = new AbortController().signal;
  const read = (id: number) => reads.get('record', id, signal, async () => ok(String(id)));
  for (let i = 0; i < 24; i++) await read(i);
  await read(0); // touch it so 1 is now the oldest
  await read(24);
  const error = { ok: false as const, aborted: false, error: 'retry' };
  assert.deepEqual(await reads.get('record', 1, signal, async () => error), error);
  assert.ok((await read(1)).ok);
  const kept = await reads.get('record', 0, signal, async () => error);
  assert.ok(kept.ok);
  assert.equal(kept.value, '0');
});
