import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  ApiError,
  deleteProject,
  getIssue,
  listIssues,
  mediaStatus,
  postVerdict,
  subscribeEvents,
  uploadAttachment,
} from "./api";

afterEach(() => vi.unstubAllGlobals());

const stubFetch = (reply: () => Promise<Response>) => {
  const mock = vi.fn((_url: string, _init?: RequestInit) => reply());
  vi.stubGlobal("fetch", mock);
  return mock;
};

describe("requests", () => {
  it("carries the status and server message in ApiError", async () => {
    stubFetch(async () => Response.json({ error: "There is a newer review." }, { status: 409 }));
    const err = await postVerdict(1, { review_id: 2, verdict: "green", body: "" }).catch((e) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 409, message: "There is a newer review." });
  });

  it("copes with an error that isn't JSON", async () => {
    stubFetch(async () => new Response("<h1>Bad gateway</h1>", { status: 502 }));
    await expect(getIssue(1)).rejects.toMatchObject({ status: 502, message: "The request failed (502)." });
  });

  it("reports an unreachable board as status 0", async () => {
    stubFetch(async () => Promise.reject(new TypeError("Failed to fetch")));
    await expect(getIssue(1)).rejects.toMatchObject({ name: "ApiError", status: 0 });
  });

  it("passes an abort through unchanged", async () => {
    const abort = new AbortController();
    abort.abort();
    stubFetch(async () => Promise.reject(abort.signal.reason));
    await expect(getIssue(1, abort.signal)).rejects.toMatchObject({ name: "AbortError" });
  });

  it("accepts an empty 204 reply", async () => {
    stubFetch(async () => new Response(null, { status: 204 }));
    await expect(deleteProject(1)).resolves.toBeUndefined();
  });

  it("sends only the filters that are set", async () => {
    const fetch = stubFetch(async () => Response.json([]));
    await listIssues({ project_id: 2, status: undefined, q: "a&b" });
    expect(fetch.mock.calls[0][0]).toBe("/api/issues?project_id=2&q=a%26b");
  });

  /** A board that takes files of up to `limit` bytes, or doesn't say if it is null. */
  const stubBoard = (limit: () => number | null) => {
    const mock = vi.fn(async (url: string, _init?: RequestInit) => {
      if (url !== "/api/health") return Response.json({}, { status: 201 });
      return Response.json(limit() === null ? { status: "ok" } : { status: "ok", max_file_bytes: limit() });
    });
    vi.stubGlobal("fetch", mock);
    const sent = () => mock.mock.calls.filter(([url]) => url !== "/api/health");
    return { sent };
  };
  const bytes = (size: number) => new File([new Uint8Array(size)], "take.wav");

  it("refuses a file over the board's limit without sending it", async () => {
    let limit = 1 << 20;
    const { sent } = stubBoard(() => limit);
    await expect(uploadAttachment(7, bytes((1 << 20) + 1))).rejects.toMatchObject({
      status: 413,
      message: "The file is larger than the limit of 1 MB.",
    });
    limit = 1000;
    await expect(uploadAttachment(7, bytes(1001))).rejects.toThrow("The file is larger than the limit of 1000 bytes.");
    expect(sent()).toHaveLength(0);
    await uploadAttachment(7, bytes(1000));
    expect(sent()).toHaveLength(1);
  });

  it("goes by the limit that the board has now, not one from before a restart", async () => {
    let limit = 10;
    const { sent } = stubBoard(() => limit);
    await expect(uploadAttachment(7, bytes(20))).rejects.toMatchObject({ status: 413 });
    limit = 30;
    await uploadAttachment(7, bytes(20));
    limit = 10;
    await expect(uploadAttachment(7, bytes(20))).rejects.toMatchObject({ status: 413 });
    expect(sent()).toHaveLength(1);
  });

  it("uploads as before if the board doesn't give its limit", async () => {
    const { sent } = stubBoard(() => null);
    await uploadAttachment(7, bytes(20));
    expect(sent()).toHaveLength(1);
    stubFetch(async () => Promise.reject(new TypeError("Failed to fetch")));
    await expect(uploadAttachment(7, bytes(20))).rejects.toMatchObject({ status: 0 });
  });

  it("gives the status of a media file, or 0 if the board can't be reached", async () => {
    const fetch = stubFetch(async () => new Response(null, { status: 404 }));
    await expect(mediaStatus("/api/media/3")).resolves.toBe(404);
    expect(fetch.mock.calls[0]).toMatchObject(["/api/media/3", { method: "HEAD" }]);
    stubFetch(async () => Promise.reject(new TypeError("Failed to fetch")));
    await expect(mediaStatus("/api/media/3")).resolves.toBe(0);
  });

  it("uploads multipart data and lets the browser set the content type", async () => {
    const { sent } = stubBoard(() => 100);
    await uploadAttachment(7, new File(["x"], "shot.png"), { draft: true });
    const init = sent()[0][1]!;
    const form = init.body as FormData;
    expect(form.get("draft")).toBe("1");
    expect((form.get("file") as File).name).toBe("shot.png");
    expect(form.has("set")).toBe(false);
    expect(init.headers).toBeUndefined();
  });
});

class FakeEventSource extends EventTarget {
  static readonly CLOSED = 2;
  static all: FakeEventSource[] = [];
  readyState = 0;
  constructor(readonly url: string) {
    super();
    FakeEventSource.all.push(this);
  }
  close() {
    this.readyState = 2;
  }
  open() {
    this.readyState = 1;
    this.dispatchEvent(new Event("open"));
  }
  fail(readyState: number) {
    this.readyState = readyState;
    this.dispatchEvent(new Event("error"));
  }
  send(type: string, data: object) {
    this.dispatchEvent(new MessageEvent(type, { data: JSON.stringify(data) }));
  }
}

describe("subscribeEvents", () => {
  let hidden = false;
  let stop: (() => void)[] = [];
  const streams = FakeEventSource.all;
  const setHidden = (value: boolean) => {
    hidden = value;
    document.dispatchEvent(new Event("visibilitychange"));
  };
  const subscribe = () => {
    const listeners = { onEvent: vi.fn(), onReconnect: vi.fn() };
    stop.push(subscribeEvents(listeners));
    return listeners;
  };

  beforeEach(() => {
    hidden = false;
    streams.length = 0;
    vi.useFakeTimers();
    vi.stubGlobal("EventSource", FakeEventSource);
    vi.spyOn(document, "hidden", "get").mockImplementation(() => hidden);
  });
  afterEach(() => {
    stop.forEach((fn) => fn());
    stop = [];
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it("delivers typed events and doesn't ask for a refetch on first connect", () => {
    const a = subscribe();
    streams[0].open();
    streams[0].send("comment.created", { project_id: 1, issue_id: 42, kind: "note" });
    expect(a.onEvent).toHaveBeenCalledExactlyOnceWith({
      type: "comment.created",
      project_id: 1,
      issue_id: 42,
      kind: "note",
    });
    expect(a.onReconnect).not.toHaveBeenCalled();
  });

  it("closes while hidden, then reopens and asks for a refetch", () => {
    const a = subscribe();
    streams[0].open();
    setHidden(true);
    expect(streams[0].readyState).toBe(2);
    vi.advanceTimersByTime(60_000);
    expect(streams).toHaveLength(1);

    setHidden(false);
    expect(streams).toHaveLength(2);
    expect(a.onReconnect).not.toHaveBeenCalled(); // Not until it is connected.
    streams[1].open();
    expect(a.onReconnect).toHaveBeenCalledTimes(1);
  });

  it("waits to connect if the tab starts hidden", () => {
    hidden = true;
    const a = subscribe();
    expect(streams).toHaveLength(0);
    setHidden(false);
    streams[0].open();
    expect(a.onReconnect).toHaveBeenCalledTimes(1);
  });

  it("asks for a refetch every time the browser reconnects", () => {
    const a = subscribe();
    streams[0].open();
    for (const times of [1, 2]) {
      streams[0].fail(0);
      streams[0].open();
      expect(a.onReconnect).toHaveBeenCalledTimes(times);
    }
    expect(streams).toHaveLength(1);
  });

  it("says when the stream drops, opens again, or is closed for a hidden tab", () => {
    const onConnection = vi.fn();
    stop.push(subscribeEvents({ onConnection }));
    streams[0].open();
    streams[0].fail(0);
    streams[0].open();
    setHidden(true);
    expect(onConnection.mock.calls.flat()).toEqual(["open", "lost", "open", "paused"]);
  });

  it("retries when the browser gives up, but not while hidden", () => {
    const a = subscribe();
    streams[0].fail(2);
    vi.advanceTimersByTime(3000);
    expect(streams).toHaveLength(2);
    streams[1].open();
    expect(a.onReconnect).toHaveBeenCalledTimes(1);

    streams[1].fail(2);
    setHidden(true);
    vi.advanceTimersByTime(60_000);
    expect(streams).toHaveLength(2);
  });

  it("shares one connection and closes it after the last subscriber leaves", () => {
    const a = subscribe();
    const b = subscribe();
    expect(streams).toHaveLength(1);
    stop[0]();
    streams[0].send("project.changed", { project_id: 1 });
    expect(a.onEvent).not.toHaveBeenCalled();
    expect(b.onEvent).toHaveBeenCalledTimes(1);
    stop[1]();
    expect(streams[0].readyState).toBe(2);
    setHidden(true);
    setHidden(false);
    expect(streams).toHaveLength(1);
  });
});
