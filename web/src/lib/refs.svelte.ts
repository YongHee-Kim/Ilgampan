// Reactive cache and batched loader for issue references (#42) shown in Markdown and autocomplete.
import { untrack } from "svelte";
import { SvelteMap } from "svelte/reactivity";
import { getRefs } from "./api";
import type { IssueRef } from "./types";

/** The board refuses more than 100 ids in a single /api/refs request. */
export const MAX_REF_BATCH = 100;

/** `IssueRef` when loaded, `null` when confirmed missing, absent when not yet loaded. */
const cache = new SvelteMap<number, IssueRef | null>();
const inFlight = new Map<number, Promise<void>>();

let queued = new Set<number>();
let pendingFlush: Promise<void> | null = null;
let generation = 0;

/** Reads a cached reference reactively. Returns `undefined` while unloaded, or `null` if it does not exist. */
export function getRef(id: number): IssueRef | null | undefined {
  return cache.get(id);
}

/**
 * Loads references for the given issue numbers, deduplicating against cached and in-flight requests,
 * batching calls within the same microtask, and splitting into chunks of at most 100 ids.
 */
export function loadRefs(ids: readonly number[]): Promise<void> {
  const waits: Promise<void>[] = [];
  let needsFlush = false;

  for (const id of ids) {
    if (!Number.isSafeInteger(id) || id < 1) continue;
    // Never subscribe a calling $effect/{@attach} to cache changes just by requesting a load.
    if (untrack(() => cache.has(id))) continue;
    const running = inFlight.get(id);
    if (running) {
      waits.push(running);
      continue;
    }
    queued.add(id);
    needsFlush = true;
  }

  if (needsFlush) {
    if (!pendingFlush) {
      const currentGen = generation;
      pendingFlush = Promise.resolve().then(() => flush(currentGen));
    }
    waits.push(pendingFlush);
  }

  return waits.length ? Promise.all(waits).then(() => {}) : Promise.resolve();
}

async function flush(currentGen: number): Promise<void> {
  const ids = [...queued];
  queued = new Set();
  pendingFlush = null;

  if (!ids.length || currentGen !== generation) return;

  const chunks: number[][] = [];
  for (let i = 0; i < ids.length; i += MAX_REF_BATCH) {
    chunks.push(ids.slice(i, i + MAX_REF_BATCH));
  }

  const promises = chunks.map((chunk) => {
    const task = fetchChunk(chunk, currentGen);
    for (const id of chunk) inFlight.set(id, task);
    return task;
  });

  await Promise.all(promises);
}

async function fetchChunk(chunk: number[], currentGen: number): Promise<void> {
  try {
    const refs = await getRefs({ ids: chunk });
    if (currentGen !== generation) return;
    const found = new Map(refs.map((ref) => [ref.id, ref]));
    for (const id of chunk) {
      cache.set(id, found.get(id) ?? null);
    }
  } catch {
    // Leave uncached on transient failure so a later render or hover can try again.
  } finally {
    if (currentGen === generation) {
      for (const id of chunk) inFlight.delete(id);
    }
  }
}

/** Searches issues for `#` autocomplete, preferring the given project first. */
export async function searchRefs(q: string, projectId?: number, signal?: AbortSignal): Promise<IssueRef[]> {
  const currentGen = generation;
  const query = projectId === undefined ? { q } : { q, project_id: projectId };
  const refs = await getRefs(query, signal);
  if (currentGen === generation && !signal?.aborted) {
    for (const ref of refs) cache.set(ref.id, ref);
  }
  return refs;
}

/** Removes specific cached entries so they will be fetched again when needed. */
export function invalidateRefs(ids: readonly number[]) {
  for (const id of ids) cache.delete(id);
}

/** Clears the cache and pending queues (primarily for tests). */
export function clearRefs() {
  generation++;
  cache.clear();
  inFlight.clear();
  queued = new Set();
  pendingFlush = null;
}
