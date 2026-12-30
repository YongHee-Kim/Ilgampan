// @vitest-environment node
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import type { IssueDetail, IssueRef, IssueSummary, Label } from "../src/lib/types.ts";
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

it("serves projects, labels and references", async () => {
  const project = await (await send("PATCH", "/api/projects/1", { repo_tag: "piano" })).json();
  expect(project).toMatchObject({ id: 1, repo_tag: "piano" });
  const made = await send("POST", "/api/projects/1/labels", { name: "New", colour: "#ABCDEF" });
  expect(made.status).toBe(201);
  const label = (await made.json()) as Label;
  expect(label).toMatchObject({ name: "new", colour: "#abcdef", issue_count: 0 });
  expect((await send("POST", "/api/projects/1/labels", { name: "new", colour: "#000000" })).status).toBe(409);
  expect(await (await send("PATCH", `/api/labels/${label.id}`, { name: "newer" })).json()).toMatchObject({ name: "newer" });
  const list = (await (await send("GET", "/api/projects/1/labels")).json()) as Label[];
  expect(list.find((l) => l.id === label.id)?.name).toBe("newer");
  const gone = await send("DELETE", `/api/labels/${label.id}`);
  expect([gone.status, await gone.text()]).toEqual([204, ""]);
  expect((await send("DELETE", `/api/labels/${label.id}`)).status).toBe(404);

  const refs = async (query: string) => (await (await send("GET", `/api/refs?${query}`)).json()) as IssueRef[];
  expect((await refs("project_id=1&numbers=2,1")).map((r) => [r.project_id, r.number])).toEqual([[1, 2], [1, 1]]);
  expect((await refs("q=echo&project_id=1"))[0].title).toMatch(/echo/);
  expect(await refs("q=echo&project_id=2")).toEqual([]);
  for (const bad of ["", "?ids=1", "?numbers=1", "?project_id=1&numbers=x"]) {
    expect((await send("GET", `/api/refs${bad}`)).status, bad).toBe(400);
  }
  expect((await send("GET", "/api/refs?project_id=99&numbers=1")).status).toBe(404);
});

it("finds an issue by project and number, or by id", async () => {
  const get = async (path: string) => (await (await send("GET", `/api/issues/${path}`)).json()) as IssueDetail;
  const [piano, shader] = [await get("piano-synth/1"), await get("shader-lab/1")];
  expect([piano, shader]).toMatchObject([
    { number: 1, project_slug: "piano-synth" },
    { number: 1, project_slug: "shader-lab" },
  ]);
  expect(piano.id).not.toBe(shader.id);
  expect(await get(String(shader.id))).toEqual(shader);

  // A slug that looks like an id.
  const project = await (await send("POST", "/api/projects", { slug: "1", name: "One" })).json();
  const made = (await (await send("POST", "/api/issues", { project_id: project.id, title: "In 1" })).json()) as IssueDetail;
  expect(await get("1/1")).toEqual(made);

  const refused = async (path: string) => {
    const res = await send("GET", `/api/issues/${path}`);
    return [res.status, (await res.json()).error];
  };
  expect(await refused("piano-synth/99")).toEqual([404, 'There is no issue #99 in project "piano-synth".']);
  expect(await refused("nope/1")).toEqual([404, "There is no such project. Use one of: 1, piano-synth, shader-lab."]);
  expect(await refused("piano-synth/x")).toEqual([400, "The issue number must be a positive whole number."]);
  expect(await refused("piano-synth/0")).toEqual([400, "The issue number must be a positive whole number."]);
});

it("edits a comment, and deletes an issue with an event", async () => {
  const issue = (await (await send("POST", "/api/issues", { project_id: 1, title: "Short life" })).json()) as IssueDetail;
  expect(issue.assignee).toBe("agent");
  const comment = await (await send("POST", `/api/issues/${issue.id}/comments`, { body: "One" })).json();
  const edited = await send("PATCH", `/api/comments/${comment.id}`, { body: "Two" });
  expect(edited.status).toBe(200);
  expect(await edited.json()).toMatchObject({ body: "Two", edited_at: expect.stringMatching(/Z$/) });

  const stream = await fetch(`${base}/api/events`);
  const reader = stream.body!.pipeThrough(new TextDecoderStream()).getReader();
  expect((await send("DELETE", `/api/issues/${issue.id}`)).status).toBe(204);
  let text = "";
  while (!text.includes("issue.deleted")) text += (await reader.read()).value;
  expect(text).toContain(`event: issue.deleted\ndata: {"project_id":1,"project_slug":"piano-synth","issue_id":${issue.id},"issue_number":${issue.number}}\n\n`);
  await reader.cancel();
  expect((await send("GET", `/api/issues/${issue.id}`)).status).toBe(404);
});

describe("a new issue as a form", () => {
  type Part = [name: string, value: string | File];
  const post = (parts: Part[]) => {
    const form = new FormData();
    for (const [name, value] of parts) form.append(name, value);
    return fetch(`${base}/api/issues`, { method: "POST", body: form });
  };
  const count = async () => ((await (await send("GET", "/api/issues")).json()) as IssueSummary[]).length;
  const issue = (body = ""): Part => ["issue", JSON.stringify({ project_id: 1, title: "With files", body, labels: ["bug"] })];
  const picture: Part = ["file", new File([new Uint8Array([0, 13, 10, 255])], "é shot.png")];

  it("takes the files in order and fills in their addresses", async () => {
    const res = await post([issue("![b](upload:2) ![a](upload:1)"), picture, ["file", new File(["text"], "log.txt")]]);
    expect(res.status).toBe(201);
    const made = (await res.json()) as IssueDetail;
    const [a, b] = made.attachments;
    expect(made.body).toBe(`![b](${b.url}) ![a](${a.url})`);
    expect([a, b]).toMatchObject([{ filename: "é shot.png", size_bytes: 4 }, { filename: "log.txt" }]);
    expect(await (await fetch(base + b.url)).text()).toBe("text");
    expect((await post([issue()])).status).toBe(201); // Files are optional.
  });

  it.each<[string, Part[], RegExp]>([
    ["file first", [picture, issue()], /"issue" must come first/],
    ["issue twice", [issue(), issue()], /"issue" is there twice/],
    ["issue after a file", [issue(), picture, issue()], /"issue" is there twice/],
    ["unknown field", [issue(), ["draft", "1"], picture], /Unknown field "draft"/],
    ["file as text", [issue(), ["file", "x"]], /must be a file with a name/],
    ["bad JSON", [["issue", "{"], picture], /valid JSON/],
    ["not an object", [["issue", "[]"], picture], /JSON object/],
    ["unknown JSON field", [["issue", '{"project_id":1,"title":"x","status":"open"}']], /unknown field "status"/],
    ["unknown label", [["issue", '{"project_id":1,"title":"x","labels":["no"]}'], picture], /no label "no"/],
    ["upload:2 of 1", [issue("![](upload:2)"), picture], /uses upload:2, but there are 1 files/],
    ["upload:0", [issue("![](upload:0)"), picture], /uses upload:0/],
  ])("refuses %s, and creates nothing", async (_name, parts, message) => {
    const before = await count();
    const res = await post(parts);
    expect(res.status).toBe(400);
    expect((await res.json()).error).toMatch(message);
    expect(await count()).toBe(before);
  });

  it("refuses a form that can't be read", async () => {
    const headers = { "Content-Type": "multipart/form-data; boundary=x" };
    const res = await fetch(`${base}/api/issues`, { method: "POST", body: "not a form", headers });
    expect(res.status).toBe(400);
    expect((await res.json()).error).toMatch(/valid form/);
  });
});

it("leaves other paths to Vite", async () => {
  expect(await (await send("GET", "/src/main.ts")).text()).toBe("next");
});
