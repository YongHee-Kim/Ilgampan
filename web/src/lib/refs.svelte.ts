// Reactive cache and batched loader for issue references (#42) shown in Markdown and autocomplete.
import { untrack } from "svelte";
import { SvelteMap } from "svelte/reactivity";
import { getRefs } from "./api";
import type { IssueRef } from "./types";

/** The board refuses more than 100 numbers in a single /api/refs request. */
export const MAX_REF_BATCH = 100;

/** Each project counts from 1, so a number alone doesn't name an issue. */
const keyOf = (projectId: number, number: number) => `${projectId}:${number}`;

/** `IssueRef` when loaded, `null` when confirmed missing, absent when not yet loaded. */
const cache = new SvelteMap<string, IssueRef | null>();
const inFlight = new Map<string, Promise<void>>();

/** Numbers to ask for, by project. */
let queued = new Map<number, Set<number>>();
let pendingFlush: Promise<void> | null = null;
let generation = 0;

/** Reads a cached reference reactively. Returns `undefined` while unloaded, or `null` if it does not exist. */
export function getRef(projectId: number, number: number): IssueRef | null | undefined {
  return cache.get(keyOf(projectId, number));
}

/**
 * Loads references to issues of a project, deduplicating against cached and in-flight requests, batching calls
 * within the same microtask, and splitting each project's numbers into chunks of at most 100.
 */
export function loadRefs(projectId: number, numbers: readonly number[]): Promise<void> {
  const waits: Promise<void>[] = [];
  let needsFlush = false;

  for (const number of numbers) {
    if (!Number.isSafeInteger(number) || number < 1) continue;
    const key = keyOf(projectId, number);
    // Never subscribe a calling $effect/{@attach} to cache changes just by requesting a load.
    if (untrack(() => cache.has(key))) continue;
    const running = inFlight.get(key);
    if (running) {
      waits.push(running);
      continue;
    }
    const wanted = queued.get(projectId);
    if (wanted) wanted.add(number);
    else queued.set(projectId, new Set([number]));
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
  if (currentGen !== generation) return;
  const batches = queued;
  queued = new Map();
  pendingFlush = null;

  const tasks: Promise<void>[] = [];
  for (const [projectId, wanted] of batches) {
    const numbers = [...wanted];
    for (let i = 0; i < numbers.length; i += MAX_REF_BATCH) {
      const chunk = numbers.slice(i, i + MAX_REF_BATCH);
      const task = fetchChunk(projectId, chunk, currentGen);
      for (const number of chunk) inFlight.set(keyOf(projectId, number), task);
      tasks.push(task);
    }
  }
  await Promise.all(tasks);
}

async function fetchChunk(projectId: number, chunk: number[], currentGen: number): Promise<void> {
  try {
    const refs = await getRefs({ project_id: projectId, numbers: chunk });
    if (currentGen !== generation) return;
    const found = new Map(refs.map((ref) => [ref.number, ref]));
    for (const number of chunk) {
      cache.set(keyOf(projectId, number), found.get(number) ?? null);
    }
  } catch {
    // Leave uncached on transient failure so a later render or hover can try again.
  } finally {
    if (currentGen === generation) {
      for (const number of chunk) inFlight.delete(keyOf(projectId, number));
    }
  }
}

/** Searches issues for `#` autocomplete, only those of the project if one is given. */
export async function searchRefs(q: string, projectId?: number, signal?: AbortSignal): Promise<IssueRef[]> {
  const currentGen = generation;
  const query = projectId === undefined ? { q } : { q, project_id: projectId };
  const refs = await getRefs(query, signal);
  if (currentGen === generation && !signal?.aborted) {
    for (const ref of refs) cache.set(keyOf(ref.project_id, ref.number), ref);
  }
  return refs;
}

/** Removes specific cached entries so they will be fetched again when needed. */
export function invalidateRefs(projectId: number, numbers: readonly number[]) {
  for (const number of numbers) cache.delete(keyOf(projectId, number));
}

/** Clears the cache and pending queues (primarily for tests). */
export function clearRefs() {
  generation++;
  cache.clear();
  inFlight.clear();
  queued = new Map();
  pendingFlush = null;
}
