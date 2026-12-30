import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getRefs } from "./api";
import { clearRefs, getRef, invalidateRefs, loadRefs, MAX_REF_BATCH, searchRefs } from "./refs.svelte";
import type { IssueRef } from "./types";

vi.mock("./api", async (original) => ({
  ...(await original<typeof import("./api")>()),
  getRefs: vi.fn(),
}));

const mockedGetRefs = vi.mocked(getRefs);

const makeRef = (id: number, extra: Partial<IssueRef> = {}): IssueRef => ({
  id,
  title: `Issue ${id}`,
  status: "open",
  project_slug: "board",
  labels: [],
  author: "human",
  agent_name: "",
  created_at: "2026-12-30T10:00:00Z",
  excerpt: `Summary for #${id}`,
  ...extra,
});

beforeEach(() => {
  vi.resetAllMocks();
  clearRefs();
});

afterEach(() => {
  clearRefs();
});

describe("loadRefs", () => {
  it("batches and deduplicates ids requested in the same tick and caches results", async () => {
    mockedGetRefs.mockResolvedValue([makeRef(1), makeRef(2), makeRef(3)]);

    await Promise.all([loadRefs([1, 2, 1]), loadRefs([2, 3, -1, 0, 1.5])]);

    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
    expect(mockedGetRefs).toHaveBeenCalledWith({ ids: [1, 2, 3] });
    expect(getRef(1)?.title).toBe("Issue 1");
    expect(getRef(2)?.title).toBe("Issue 2");
    expect(getRef(3)?.title).toBe("Issue 3");

    // Cached ids do not trigger another request.
    await loadRefs([1, 2, 3]);
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
  });

  it("deduplicates against in-flight requests across ticks", async () => {
    let resolveFirst!: (refs: IssueRef[]) => void;
    mockedGetRefs
      .mockImplementationOnce(() => new Promise<IssueRef[]>((resolve) => (resolveFirst = resolve)))
      .mockResolvedValueOnce([makeRef(3)]);

    const first = loadRefs([1, 2]);
    // Let the first microtask flush start the HTTP request.
    await Promise.resolve();
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
    expect(mockedGetRefs).toHaveBeenNthCalledWith(1, { ids: [1, 2] });

    // Request 2 (in flight) and 3 (new) while first is still pending.
    const second = loadRefs([2, 3]);
    await Promise.resolve();
    expect(mockedGetRefs).toHaveBeenCalledTimes(2);
    expect(mockedGetRefs).toHaveBeenNthCalledWith(2, { ids: [3] });

    resolveFirst([makeRef(1), makeRef(2)]);
    await Promise.all([first, second]);

    expect(getRef(1)?.id).toBe(1);
    expect(getRef(2)?.id).toBe(2);
    expect(getRef(3)?.id).toBe(3);
  });

  it("splits requests larger than 100 ids into chunks of at most 100", async () => {
    mockedGetRefs.mockImplementation(async (query) => {
      if (!("ids" in query)) return [];
      expect(query.ids.length).toBeLessThanOrEqual(MAX_REF_BATCH);
      return query.ids.map((id) => makeRef(id));
    });

    const ids = Array.from({ length: 245 }, (_, i) => i + 1);
    await loadRefs(ids);

    expect(mockedGetRefs).toHaveBeenCalledTimes(3);
    expect(mockedGetRefs.mock.calls[0][0]).toEqual({ ids: ids.slice(0, 100) });
    expect(mockedGetRefs.mock.calls[1][0]).toEqual({ ids: ids.slice(100, 200) });
    expect(mockedGetRefs.mock.calls[2][0]).toEqual({ ids: ids.slice(200, 245) });
    expect(getRef(1)?.id).toBe(1);
    expect(getRef(100)?.id).toBe(100);
    expect(getRef(245)?.id).toBe(245);
  });

  it("caches missing ids as null and does not refetch them", async () => {
    mockedGetRefs.mockResolvedValue([makeRef(1)]);

    await loadRefs([1, 999]);
    expect(getRef(1)?.id).toBe(1);
    expect(getRef(999)).toBeNull();

    await loadRefs([999]);
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
  });

  it("does not cache failures so transient errors can be retried", async () => {
    mockedGetRefs.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce([makeRef(7)]);

    await loadRefs([7]);
    expect(getRef(7)).toBeUndefined();

    await loadRefs([7]);
    expect(getRef(7)?.id).toBe(7);
    expect(mockedGetRefs).toHaveBeenCalledTimes(2);
  });

  it("supports invalidating specific ids", async () => {
    mockedGetRefs.mockResolvedValueOnce([makeRef(5, { title: "Old" })]).mockResolvedValueOnce([makeRef(5, { title: "New" })]);

    await loadRefs([5]);
    expect(getRef(5)?.title).toBe("Old");

    invalidateRefs([5]);
    expect(getRef(5)).toBeUndefined();

    await loadRefs([5]);
    expect(getRef(5)?.title).toBe("New");
  });
});

describe("searchRefs", () => {
  it("queries getRefs with q, optional project_id, and AbortSignal, and warms the cache", async () => {
    const controller = new AbortController();
    const results = [makeRef(14, { title: "Issue references" })];
    mockedGetRefs.mockResolvedValue(results);

    const found = await searchRefs("ref", 3, controller.signal);
    expect(found).toEqual(results);
    expect(mockedGetRefs).toHaveBeenCalledWith({ q: "ref", project_id: 3 }, controller.signal);
    expect(getRef(14)?.title).toBe("Issue references");
  });

  it("omits project_id when undefined", async () => {
    mockedGetRefs.mockResolvedValue([]);
    await searchRefs("42");
    expect(mockedGetRefs).toHaveBeenCalledWith({ q: "42" }, undefined);
  });
});
