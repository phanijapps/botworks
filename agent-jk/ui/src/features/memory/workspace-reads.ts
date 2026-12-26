import type { BrowseResult } from '../../shared/api/client';

export const PAGE_SIZE = 12;

type Read<T> = BrowseResult<T> & { loadedAt?: number };
type Pending = { controller: AbortController; promise: Promise<Read<unknown>>; readers: number };
const aborted = { ok: false, aborted: true, error: '' } as const;

/** Successful snapshots live only as long as the workspace. Pending reads
 * share a wire request, but each caller owns its cancellation. */
export class WorkspaceReads {
  private values = new Map<string, Read<unknown>>();
  private pending = new Map<string, Pending>();

  clear() {
    for (const entry of this.pending.values()) entry.controller.abort();
    this.pending.clear();
    this.values.clear();
  }

  get<T>(operation: string, params: unknown, signal: AbortSignal, fetch: (wire: AbortSignal) => Promise<BrowseResult<T>>): Promise<Read<T>> {
    if (signal.aborted) return Promise.resolve(aborted);
    const key = JSON.stringify([operation, params]);
    const saved = this.values.get(key);
    if (saved) {
      this.values.delete(key);
      this.values.set(key, saved);
      return Promise.resolve(saved as Read<T>);
    }
    let entry = this.pending.get(key);
    if (!entry) {
      const controller = new AbortController();
      const promise = fetch(controller.signal).then((res) => {
        if (controller.signal.aborted) return aborted;
        if (!res.ok) return res;
        const value = { ...res, loadedAt: Date.now() };
        this.values.set(key, value);
        if (this.values.size > 24) this.values.delete(this.values.keys().next().value!);
        return value;
      }).finally(() => {
        if (this.pending.get(key)?.controller === controller) this.pending.delete(key);
      });
      entry = { controller, promise, readers: 0 };
      this.pending.set(key, entry);
    }
    const shared = entry;
    shared.readers += 1;
    return new Promise((resolve, reject) => {
      const release = () => {
        signal.removeEventListener('abort', cancel);
        shared.readers -= 1;
        if (!shared.readers && this.pending.get(key) === shared) {
          this.pending.delete(key);
          shared.controller.abort();
        }
      };
      const cancel = () => { release(); resolve(aborted); };
      signal.addEventListener('abort', cancel, { once: true });
      void shared.promise.then((res) => {
        if (!signal.aborted) { release(); resolve(res as Read<T>); }
      }, (error) => {
        if (!signal.aborted) { release(); reject(error); }
      });
    });
  }
}
