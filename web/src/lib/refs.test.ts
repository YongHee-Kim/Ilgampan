import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { getRefs } from "./api";
import { clearRefs, getRef, invalidateRefs, loadRefs, MAX_REF_BATCH, searchRefs } from "./refs.svelte";
import type { IssueRef } from "./types";

vi.mock("./api", async (original) => ({
  ...(await original<typeof import("./api")>()),
  getRefs: vi.fn(),
}));

const mockedGetRefs = vi.mocked(getRefs);

/** Of project 3, unless `extra` says otherwise. The id differs from the number, so that a mix-up shows. */
const makeRef = (number: number, extra: Partial<IssueRef> = {}): IssueRef => ({
  id: 1000 + number,
  number,
  project_id: 3,
  title: `Issue ${number}`,
  status: "open",
  project_slug: "board",
  labels: [],
  author: "human",
  agent_name: "",
  created_at: "2026-12-30T10:00:00Z",
  excerpt: `Summary for #${number}`,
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
  it("batches and deduplicates numbers requested in the same tick and caches results", async () => {
    mockedGetRefs.mockResolvedValue([makeRef(1), makeRef(2), makeRef(3)]);

    await Promise.all([loadRefs(3, [1, 2, 1]), loadRefs(3, [2, 3, -1, 0, 1.5])]);

    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
    expect(mockedGetRefs).toHaveBeenCalledWith({ project_id: 3, numbers: [1, 2, 3] });
    expect(getRef(3, 1)?.title).toBe("Issue 1");
    expect(getRef(3, 2)?.title).toBe("Issue 2");
    expect(getRef(3, 3)?.title).toBe("Issue 3");

    // Cached numbers do not trigger another request.
    await loadRefs(3, [1, 2, 3]);
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
  });

  it("deduplicates against in-flight requests across ticks", async () => {
    let resolveFirst!: (refs: IssueRef[]) => void;
    mockedGetRefs
      .mockImplementationOnce(() => new Promise<IssueRef[]>((resolve) => (resolveFirst = resolve)))
      .mockResolvedValueOnce([makeRef(3)]);

    const first = loadRefs(3, [1, 2]);
    // Let the first microtask flush start the HTTP request.
    await Promise.resolve();
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
    expect(mockedGetRefs).toHaveBeenNthCalledWith(1, { project_id: 3, numbers: [1, 2] });

    // Request 2 (in flight) and 3 (new) while first is still pending.
    const second = loadRefs(3, [2, 3]);
    await Promise.resolve();
    expect(mockedGetRefs).toHaveBeenCalledTimes(2);
    expect(mockedGetRefs).toHaveBeenNthCalledWith(2, { project_id: 3, numbers: [3] });

    resolveFirst([makeRef(1), makeRef(2)]);
    await Promise.all([first, second]);

    expect(getRef(3, 1)?.number).toBe(1);
    expect(getRef(3, 2)?.number).toBe(2);
    expect(getRef(3, 3)?.number).toBe(3);
  });

  it("splits requests larger than 100 numbers into chunks of at most 100", async () => {
    mockedGetRefs.mockImplementation(async (query) => {
      if (!("numbers" in query)) return [];
      expect(query.numbers.length).toBeLessThanOrEqual(MAX_REF_BATCH);
      return query.numbers.map((number) => makeRef(number));
    });

    const numbers = Array.from({ length: 245 }, (_, i) => i + 1);
    await loadRefs(3, numbers);

    expect(mockedGetRefs).toHaveBeenCalledTimes(3);
    expect(mockedGetRefs.mock.calls[0][0]).toEqual({ project_id: 3, numbers: numbers.slice(0, 100) });
    expect(mockedGetRefs.mock.calls[1][0]).toEqual({ project_id: 3, numbers: numbers.slice(100, 200) });
    expect(mockedGetRefs.mock.calls[2][0]).toEqual({ project_id: 3, numbers: numbers.slice(200, 245) });
    expect(getRef(3, 1)?.number).toBe(1);
    expect(getRef(3, 100)?.number).toBe(100);
    expect(getRef(3, 245)?.number).toBe(245);
  });

  it("caches missing numbers as null and does not refetch them", async () => {
    mockedGetRefs.mockResolvedValue([makeRef(1)]);

    await loadRefs(3, [1, 999]);
    expect(getRef(3, 1)?.number).toBe(1);
    expect(getRef(3, 999)).toBeNull();

    await loadRefs(3, [999]);
    expect(mockedGetRefs).toHaveBeenCalledTimes(1);
  });

  it("does not cache failures so transient errors can be retried", async () => {
    mockedGetRefs.mockRejectedValueOnce(new Error("offline")).mockResolvedValueOnce([makeRef(7)]);

    await loadRefs(3, [7]);
    expect(getRef(3, 7)).toBeUndefined();

    await loadRefs(3, [7]);
    expect(getRef(3, 7)?.number).toBe(7);
    expect(mockedGetRefs).toHaveBeenCalledTimes(2);
  });

  it("supports invalidating specific numbers", async () => {
    mockedGetRefs.mockResolvedValueOnce([makeRef(5, { title: "Old" })]).mockResolvedValueOnce([makeRef(5, { title: "New" })]);

    await loadRefs(3, [5]);
    expect(getRef(3, 5)?.title).toBe("Old");

    invalidateRefs(3, [5]);
    expect(getRef(3, 5)).toBeUndefined();

    await loadRefs(3, [5]);
    expect(getRef(3, 5)?.title).toBe("New");
  });
});

describe("two projects that both have a #1", () => {
  const inProject = (project_id: number, number: number) =>
    makeRef(number, { id: project_id * 100 + number, project_id, title: `Project ${project_id} #${number}` });
  beforeEach(() => {
    mockedGetRefs.mockImplementation(async (query) =>
      "numbers" in query ? query.numbers.map((number) => inProject(query.project_id, number)) : [],
    );
  });

  it("are asked for apart, also in the same tick, and don't collide", async () => {
    await Promise.all([loadRefs(3, [1, 2]), loadRefs(4, [1]), loadRefs(3, [2, 5])]);
    expect(mockedGetRefs.mock.calls).toEqual([
      [{ project_id: 3, numbers: [1, 2, 5] }],
      [{ project_id: 4, numbers: [1] }],
    ]);
    expect(getRef(3, 1)?.title).toBe("Project 3 #1");
    expect(getRef(4, 1)?.title).toBe("Project 4 #1");
    expect(getRef(4, 2)).toBeUndefined();
  });

  it("don't wait for each other's requests", async () => {
    const first = loadRefs(3, [1]);
    await Promise.resolve(); // Now it is in flight.
    await Promise.all([first, loadRefs(4, [1])]);
    expect(mockedGetRefs).toHaveBeenCalledTimes(2);
    expect(getRef(4, 1)?.project_id).toBe(4);
  });

  it("are split into chunks for each project", async () => {
    const numbers = Array.from({ length: 101 }, (_, i) => i + 1);
    await Promise.all([loadRefs(3, numbers), loadRefs(4, numbers.slice(0, 60))]);
    const sizes = mockedGetRefs.mock.calls.map(([q]) => "numbers" in q && [q.project_id, q.numbers.length]);
    expect(sizes).toEqual([[3, 100], [3, 1], [4, 60]]);
  });

  it("are invalidated apart, and one that is missing here may exist there", async () => {
    mockedGetRefs.mockImplementation(async (query) => ("numbers" in query && query.project_id === 4 ? [inProject(4, 1)] : []));
    await Promise.all([loadRefs(3, [1]), loadRefs(4, [1])]);
    expect(getRef(3, 1)).toBeNull();
    invalidateRefs(3, [1]);
    expect(getRef(3, 1)).toBeUndefined();
    expect(getRef(4, 1)?.title).toBe("Project 4 #1");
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
    expect(getRef(3, 14)?.title).toBe("Issue references");
  });

  it("caches each result under its own project", async () => {
    mockedGetRefs.mockResolvedValue([makeRef(1), makeRef(1, { id: 7, project_id: 4, title: "Other" })]);
    await searchRefs("1");
    expect([getRef(3, 1)?.title, getRef(4, 1)?.title]).toEqual(["Issue 1", "Other"]);
  });

  it("omits project_id when undefined", async () => {
    mockedGetRefs.mockResolvedValue([]);
    await searchRefs("42");
    expect(mockedGetRefs).toHaveBeenCalledWith({ q: "42" }, undefined);
  });
});
