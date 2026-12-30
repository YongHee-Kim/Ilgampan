// @vitest-environment node
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { afterAll, beforeAll, expect, it } from "vitest";
import type { IssueDetail, IssueSummary } from "../src/lib/types.ts";
import { createMockHandler } from "./server.ts";
import { MAX_UPLOAD_BYTES } from "./store.ts";

let server: Server;
let base: string;

beforeAll(async () => {
  const handler = createMockHandler();
  server = createServer((req, res) => handler(req, res, () => res.writeHead(200).end("next")));
  await new Promise<void>((done) => server.listen(0, "127.0.0.1", done));
  base = `http://127.0.0.1:${(server.address() as AddressInfo).port}`;
});
afterAll(() => {
  server.closeAllConnections();
  server.close();
});

const send = (method: string, path: string, body?: unknown) =>
  fetch(base + path, { method, body: body === undefined ? undefined : JSON.stringify(body) });

async function reviewIssue(): Promise<IssueDetail> {
  const list = (await (await send("GET", "/api/issues?status=review&label=dsp")).json()) as IssueSummary[];
  return (await send("GET", `/api/issues/${list[0].id}`)).json();
}

it("gives its file limit, and the board's words for a file over it", async () => {
  expect(await (await send("GET", "/api/health")).json()).toEqual({ status: "ok", max_file_bytes: MAX_UPLOAD_BYTES });
  const res = await fetch(`${base}/api/issues/1/attachments`, {
    method: "POST",
    body: new Uint8Array(MAX_UPLOAD_BYTES + 2 * 1024 * 1024),
  });
  expect(res.status).toBe(413);
  expect(await res.json()).toEqual({ error: "The file is larger than the limit of 100 MB." });
});

it("serves byte ranges", async () => {
  const wav = (await reviewIssue()).attachments.find((a) => a.ext === ".wav")!;
  const get = (range?: string) => fetch(base + wav.url, { headers: range ? { Range: range } : {} });
  const whole = Buffer.from(await (await get()).arrayBuffer());
  expect(whole.length).toBe(wav.size_bytes);

  const part = await get("bytes=100-199");
  expect(part.status).toBe(206);
  expect(part.headers.get("content-range")).toBe(`bytes 100-199/${whole.length}`);
  expect(Buffer.from(await part.arrayBuffer())).toEqual(whole.subarray(100, 200));

  expect(Buffer.from(await (await get("bytes=-10")).arrayBuffer())).toEqual(whole.subarray(-10));
  expect((await get(`bytes=${whole.length}-`)).status).toBe(416);
});

it("sends unknown types as downloads", async () => {
  const midi = (await reviewIssue()).attachments.find((a) => a.ext === ".mid")!;
  const res = await fetch(base + midi.url);
  expect(res.headers.get("content-type")).toBe("application/octet-stream");
  expect(res.headers.get("content-disposition")).toContain("attachment");
  await res.arrayBuffer();
});

it("accepts a multipart draft and claims it", async () => {
  const { id } = await reviewIssue();
  const form = new FormData();
  form.set("draft", "1");
  form.set("file", new File([new Uint8Array([0, 13, 10, 255])], "é shot.png"));
  const res = await fetch(`${base}/api/issues/${id}/attachments`, { method: "POST", body: form });
  expect(res.status).toBe(201);
  const draft = await res.json();
  expect(draft).toMatchObject({ filename: "é shot.png", size_bytes: 4, comment_id: null });
  const posted = await send("POST", `/api/issues/${id}/comments`, { body: "", attachment_ids: [draft.id] });
  expect(posted.status).toBe(201);
});

it("returns readable errors", async () => {
  const issue = await reviewIssue();
  const old = issue.comments.find((c) => c.kind === "review_request")!;
  const verdict = await send("POST", `/api/issues/${issue.id}/verdict`, { review_id: old.id, verdict: "green", body: "" });
  expect(verdict.status).toBe(409);
  expect((await verdict.json()).error).toMatch(/newer review/);
  expect((await send("POST", "/api/projects", { slug: "shader-lab", name: "X" })).status).toBe(409);
  expect((await send("POST", "/api/projects", { slug: "Bad Slug", name: "X" })).status).toBe(400);
  expect((await send("GET", "/api/issues/9999")).status).toBe(404);
  expect((await send("GET", "/api/issues?status=nope")).status).toBe(400);
  expect((await fetch(`${base}/api/issues`, { method: "POST", body: "{" })).status).toBe(400);
});

it("streams events when an agent posts a review", async () => {
  const stream = await fetch(`${base}/api/events`);
  expect(stream.headers.get("content-type")).toBe("text/event-stream");
  const reader = stream.body!.pipeThrough(new TextDecoderStream()).getReader();
  const { id } = await reviewIssue();
  expect((await send("POST", "/mock/post-review", { issue_id: id })).status).toBe(201);
  let text = "";
  while (!text.includes("issue.changed")) text += (await reader.read()).value;
  expect(text).toMatch(/event: comment\.created\ndata: \{.*"kind":"review_request"\}\n\n/);
  await reader.cancel();
});

it("leaves other paths to Vite", async () => {
  expect(await (await send("GET", "/src/main.ts")).text()).toBe("next");
});
