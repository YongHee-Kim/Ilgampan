// HTTP layer for the mock board: routing, JSON, multipart, ranges and SSE.
import type { IncomingMessage, ServerResponse } from "node:http";
import type { BoardEvent, Health, Status } from "../src/lib/types.ts";
import { landscape, seededStore, strikes } from "./seed.ts";
import { HttpError, MAX_UPLOAD_BYTES, positive, type MockStore, type NewFile } from "./store.ts";

const HEARTBEAT_MS = 25_000;
const MULTIPART_ALLOWANCE = 1024 * 1024;

type Input = Record<string, unknown>;
export type MockHandler = (req: IncomingMessage, res: ServerResponse, next: () => void) => void;

export function createMockHandler(): MockHandler {
  const streams = new Set<ServerResponse>();
  let store: MockStore;

  function broadcast({ type, ...data }: BoardEvent) {
    for (const res of streams) res.write(`event: ${type}\ndata: ${JSON.stringify(data)}\n\n`);
  }
  function reset() {
    store = seededStore();
    store.onEvent = broadcast;
  }
  reset();

  async function handle(req: IncomingMessage, res: ServerResponse, url: URL): Promise<void> {
    const path = url.pathname;
    const route = `${req.method} ${path.replace(/\/\d+(?=\/|$)/, "/:id")}`;
    const id = Number(/\/(\d+)(?=\/|$)/.exec(path)?.[1]);

    // By project slug and number. A slug can look like an id, so this comes before the routes with one.
    const named = req.method === "GET" && /^\/api\/issues\/([^/]+)\/([^/]+)$/.exec(path);
    if (named) return json(res, 200, store.getIssueByNumber(named[1], positive(named[2], "The issue number")));

    switch (route) {
      case "GET /api/health":
        return json(res, 200, { status: "ok", max_file_bytes: MAX_UPLOAD_BYTES } satisfies Health);
      case "GET /api/projects":
        return json(res, 200, store.listProjects());
      case "POST /api/projects":
        return json(res, 201, store.createProject(await readJson(req)));
      case "PATCH /api/projects/:id":
        return json(res, 200, store.updateProject(id, await readJson(req)));
      case "DELETE /api/projects/:id":
        store.deleteProject(id);
        return noContent(res);
      case "GET /api/projects/:id/labels":
        return json(res, 200, store.listLabels(id));
      case "POST /api/projects/:id/labels":
        return json(res, 201, store.createLabel(id, await readJson(req)));
      case "PATCH /api/labels/:id":
        return json(res, 200, store.updateLabel(id, await readJson(req)));
      case "DELETE /api/labels/:id":
        store.deleteLabel(id);
        return noContent(res);
      case "GET /api/issues":
        return json(res, 200, store.listIssues(url.searchParams));
      case "POST /api/issues":
        return json(res, 201, isForm(req) ? await createWithFiles(store, req) : store.createIssue(await readJson(req)));
      case "GET /api/issues/:id":
        return json(res, 200, store.getIssue(id));
      case "PATCH /api/issues/:id":
        return json(res, 200, store.updateIssue(id, await readJson(req)));
      case "DELETE /api/issues/:id":
        store.deleteIssue(id);
        return noContent(res);
      case "POST /api/issues/:id/comments":
        return json(res, 201, store.addComment(id, await readJson(req)));
      case "PATCH /api/comments/:id":
        return json(res, 200, store.editComment(id, await readJson(req)));
      case "POST /api/issues/:id/verdict":
        return json(res, 200, store.postVerdict(id, await readJson(req)));
      case "POST /api/issues/:id/attachments":
        return json(res, 201, await upload(store, id, req));
      case "GET /api/refs":
        return json(res, 200, store.getRefs(url.searchParams));
      case "GET /api/media/:id":
      case "HEAD /api/media/:id":
        return sendMedia(store, id, req, res);
      case "GET /api/players":
        return json(res, 200, []);
      case "GET /api/events":
        return openStream(res);

      // Development only: do what an agent would do over MCP.
      case "POST /mock/post-review":
        return json(res, 201, simulateReview(store, await readJson(req)));
      case "POST /mock/reply": {
        const { issue_id, body = "Starting now.", status, ...more } = await readJson(req);
        const issueId = Number(issue_id);
        store.agentReply(issueId, String(body), status as Status | undefined, "mock-agent", more);
        return json(res, 201, store.getIssue(issueId));
      }
      case "POST /mock/expire-drafts":
        store.expireDrafts();
        return noContent(res);
      case "POST /mock/reset":
        reset();
        for (const p of store.listProjects()) broadcast({ type: "project.changed", project_id: p.id });
        return noContent(res);
      default:
        throw new HttpError(404, "Not found.");
    }
  }

  function openStream(res: ServerResponse) {
    res.writeHead(200, { "Content-Type": "text/event-stream", "Cache-Control": "no-cache" });
    res.write(": connected\n\n");
    const heartbeat = setInterval(() => res.write(": heartbeat\n\n"), HEARTBEAT_MS);
    streams.add(res);
    res.on("close", () => {
      clearInterval(heartbeat);
      streams.delete(res);
    });
  }

  return (req, res, next) => {
    const url = new URL(req.url ?? "/", "http://localhost");
    if (!/^\/(api|mock|players)\//.test(url.pathname)) return next();
    // The mock's own source files are served by Vite, not by these routes.
    if (url.pathname.startsWith("/mock/") && req.method === "GET") return next();
    handle(req, res, url).catch((err: unknown) => {
      if (res.headersSent) return void res.destroy();
      if (err instanceof HttpError) return json(res, err.status, { error: err.message });
      console.error("[mock]", err);
      json(res, 500, { error: "The mock server failed. See its console." });
    });
  };
}

/**
 * Uses the given issue, or creates one if `issue_id` is left out. For another review than the usual one, give
 * `sound_sets` (names) and `checklist` (`{text, sets}[]`).
 */
function simulateReview(store: MockStore, input: Input) {
  let issueId = Number(input.issue_id);
  if (input.issue_id === undefined) {
    const project = store.listProjects()[0];
    if (!project) throw new HttpError(400, "Create a project first.");
    const title = String(input.title ?? "Simulated agent review");
    issueId = store.createIssue({ project_id: project.id, title }, "agent", "mock-agent").id;
  }
  const usual = [
    { text: "The new version sounds closer to the real piano", sets: ["strikes C4"] },
    { text: "The light is warmer", sets: ["evening light"] },
  ];
  store.postReview(
    issueId,
    String(input.summary ?? "A new version is ready to compare."),
    Array.isArray(input.sound_sets) ? input.sound_sets.flatMap((set) => strikes(String(set))) : [...strikes(), ...landscape()],
    Array.isArray(input.checklist) ? input.checklist : usual,
    "mock-agent",
  );
  return store.getIssue(issueId);
}

function json(res: ServerResponse, status: number, body: unknown) {
  res.writeHead(status, { "Content-Type": "application/json" }).end(JSON.stringify(body));
}

function noContent(res: ServerResponse) {
  res.writeHead(204).end();
}

async function readBody(req: IncomingMessage, limit: number): Promise<Buffer> {
  const chunks: Buffer[] = [];
  let size = 0;
  // Read to the end even when too large, so that the browser sees the reply.
  for await (const chunk of req as AsyncIterable<Buffer>) {
    size += chunk.length;
    if (size <= limit) chunks.push(chunk);
    else chunks.length = 0;
  }
  if (size > limit) throw new HttpError(413, "The file is larger than the limit of 100 MB.");
  return Buffer.concat(chunks);
}

async function readJson(req: IncomingMessage): Promise<Input> {
  return parseJson((await readBody(req, MULTIPART_ALLOWANCE)).toString("utf8") || "{}");
}

function parseJson(raw: string): Input {
  let value: unknown;
  try {
    value = JSON.parse(raw);
  } catch {
    throw new HttpError(400, "The request isn't valid JSON.");
  }
  if (value && typeof value === "object" && !Array.isArray(value)) return value as Input;
  throw new HttpError(400, "The request must be a JSON object.");
}

const isForm = (req: IncomingMessage) => /^multipart\/form-data\s*(?:;|$)/i.test(req.headers["content-type"] ?? "");

async function readForm(req: IncomingMessage, limit: number): Promise<FormData> {
  const body = await readBody(req, limit);
  try {
    const headers = { "Content-Type": req.headers["content-type"] ?? "" };
    return await new Response(new Uint8Array(body), { headers }).formData();
  } catch {
    throw new HttpError(400, "The upload isn't a valid form, or it stopped early. Try again.");
  }
}

/** A new issue as a form: `issue` as JSON, and then its files. */
async function createWithFiles(store: MockStore, req: IncomingMessage) {
  // The limit is for each file, and the store checks it.
  const [first, ...rest] = [...(await readForm(req, Infinity))];
  if (!first) throw new HttpError(400, 'Send the issue as JSON, in the field "issue".');
  const [name, issue] = first;
  if (name !== "issue") throw new HttpError(400, `The field "issue" must come first, not "${name}".`);
  const input = parseJson(typeof issue === "string" ? issue : await issue.text());
  const files: NewFile[] = [];
  for (const [field, file] of rest) {
    if (field === "issue") throw new HttpError(400, 'The field "issue" is there twice.');
    if (field !== "file") throw new HttpError(400, `Unknown field "${field}". Use issue, then file.`);
    if (typeof file === "string" || !file.name) throw new HttpError(400, 'The field "file" must be a file with a name.');
    files.push({ filename: file.name, data: Buffer.from(await file.arrayBuffer()) });
  }
  return store.createIssue(input, "human", "", files);
}

async function upload(store: MockStore, issueId: number, req: IncomingMessage) {
  const form = await readForm(req, MAX_UPLOAD_BYTES + MULTIPART_ALLOWANCE);
  const file = form.get("file");
  if (!file || typeof file === "string") throw new HttpError(400, "Attach a file.");
  const field = (name: string) => {
    const value = form.get(name);
    return typeof value === "string" ? value : "";
  };
  return store.addAttachment(
    issueId,
    {
      filename: file.name,
      data: Buffer.from(await file.arrayBuffer()),
      set: field("set"),
      version: field("version"),
    },
    field("draft") === "1",
  );
}

function sendMedia(store: MockStore, id: number, req: IncomingMessage, res: ServerResponse) {
  const { attachment, data } = store.media(id);
  res.setHeader("Content-Type", attachment.mime_type);
  res.setHeader("X-Content-Type-Options", "nosniff");
  res.setHeader("Accept-Ranges", "bytes");
  if (/^\.html?$/.test(attachment.ext)) {
    // As the board does, so that a file can't act as the user.
    res.setHeader("Content-Type", "text/html");
    res.setHeader("Content-Security-Policy", "sandbox allow-scripts allow-forms allow-modals allow-downloads allow-popups");
  } else if (attachment.media_type === "other") {
    res.setHeader("Content-Disposition", `attachment; filename*=UTF-8''${encodeURIComponent(attachment.filename)}`);
  }

  let [start, end] = [0, data.length - 1];
  const range = /^bytes=(\d*)-(\d*)$/.exec(req.headers.range ?? "");
  if (range && (range[1] || range[2])) {
    if (range[1]) {
      start = Number(range[1]);
      if (range[2]) end = Math.min(end, Number(range[2]));
    } else {
      start = Math.max(0, data.length - Number(range[2]));
    }
    if (start > end) {
      res.writeHead(416, { "Content-Range": `bytes */${data.length}` }).end();
      return;
    }
    res.statusCode = 206;
    res.setHeader("Content-Range", `bytes ${start}-${end}/${data.length}`);
  }
  res.setHeader("Content-Length", end - start + 1);
  res.end(req.method === "HEAD" ? undefined : data.subarray(start, end + 1));
}
