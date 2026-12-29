import type {
  Attachment,
  BoardEvent,
  Comment,
  IssueDetail,
  IssueFilter,
  IssuePatch,
  IssueSummary,
  NewComment,
  NewIssue,
  NewProject,
  NewVerdict,
  Project,
  UploadOptions,
  WebPlayer,
} from "./types";

/** `status` is the HTTP status, or 0 if the board couldn't be reached. */
export class ApiError extends Error {
  readonly status: number;

  constructor(status: number, message: string) {
    super(message);
    this.name = "ApiError";
    this.status = status;
  }
}

async function request<T>(method: string, path: string, body?: unknown, signal?: AbortSignal): Promise<T> {
  const init: RequestInit = { method, signal };
  if (body instanceof FormData) {
    init.body = body; // The browser sets the multipart boundary.
  } else if (body !== undefined) {
    init.body = JSON.stringify(body);
    init.headers = { "Content-Type": "application/json" };
  }

  let res: Response;
  try {
    res = await fetch(path, init);
  } catch (err) {
    if (signal?.aborted) throw err;
    throw new ApiError(0, "Can't reach the board. Check that it is running.");
  }

  if (!res.ok) throw new ApiError(res.status, await errorMessage(res));
  if (res.status === 204) return undefined as T;
  try {
    return (await res.json()) as T;
  } catch (err) {
    if (signal?.aborted) throw err;
    throw new ApiError(res.status, "The board sent a reply that couldn't be read.");
  }
}

async function errorMessage(res: Response): Promise<string> {
  try {
    const data: unknown = await res.json();
    if (data && typeof data === "object" && "error" in data && typeof data.error === "string" && data.error) {
      return data.error;
    }
  } catch {
    // Not JSON, so use the general message.
  }
  return `The request failed (${res.status}).`;
}

// Projects

export const listProjects = (signal?: AbortSignal) =>
  request<Project[]>("GET", "/api/projects", undefined, signal);

export const createProject = (input: NewProject) => request<Project>("POST", "/api/projects", input);

export const deleteProject = (id: number) => request<void>("DELETE", `/api/projects/${id}`);

// Issues

export function listIssues(filter: IssueFilter = {}, signal?: AbortSignal): Promise<IssueSummary[]> {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  const suffix = query.size ? `?${query}` : "";
  return request("GET", `/api/issues${suffix}`, undefined, signal);
}

export const createIssue = (input: NewIssue) => request<IssueDetail>("POST", "/api/issues", input);

export const getIssue = (id: number, signal?: AbortSignal) =>
  request<IssueDetail>("GET", `/api/issues/${id}`, undefined, signal);

export const updateIssue = (id: number, patch: IssuePatch) =>
  request<IssueDetail>("PATCH", `/api/issues/${id}`, patch);

export const addComment = (issueId: number, input: NewComment) =>
  request<Comment>("POST", `/api/issues/${issueId}/comments`, input);

/** Rejects with a 409 ApiError if a newer review exists. Keep the user's text when that happens. */
export const postVerdict = (issueId: number, input: NewVerdict) =>
  request<IssueDetail>("POST", `/api/issues/${issueId}/verdict`, input);

// Media

export function uploadAttachment(
  issueId: number,
  file: File,
  options: UploadOptions = {},
  signal?: AbortSignal,
): Promise<Attachment> {
  const form = new FormData();
  if (options.draft) form.set("draft", "1");
  if (options.set) form.set("set", options.set);
  if (options.version) form.set("version", options.version);
  form.set("file", file, file.name);
  return request("POST", `/api/issues/${issueId}/attachments`, form, signal);
}

export const mediaUrl = (attachmentId: number) => `/api/media/${attachmentId}`;

export const listPlayers = (signal?: AbortSignal) =>
  request<WebPlayer[]>("GET", "/api/players", undefined, signal);

// Live updates

export interface EventListenerSet {
  onEvent?: (event: BoardEvent) => void;
  /** Events may have been missed, so refetch whatever is on screen. */
  onReconnect?: () => void;
}

const EVENT_TYPES = ["project.changed", "issue.changed", "comment.created", "attachment.created"] as const;
const RETRY_MS = 3000;

const subscribers = new Set<EventListenerSet>();
let source: EventSource | null = null;
let retryTimer: ReturnType<typeof setTimeout> | undefined;
let mayHaveMissedEvents = false;

/**
 * Listens for live updates until the returned function is called.
 *
 * All subscribers share one connection, because browsers allow only about six
 * per host. It closes while the tab is hidden.
 */
export function subscribeEvents(listeners: EventListenerSet): () => void {
  // A copy, so that subscribing the same object twice counts as two.
  const entry = { ...listeners };
  subscribers.add(entry);
  if (subscribers.size === 1) {
    mayHaveMissedEvents = document.hidden;
    document.addEventListener("visibilitychange", onVisibilityChange);
    if (!document.hidden) openStream();
  }
  return () => {
    if (!subscribers.delete(entry) || subscribers.size > 0) return;
    document.removeEventListener("visibilitychange", onVisibilityChange);
    closeStream();
  };
}

function onVisibilityChange() {
  if (document.hidden) {
    closeStream();
    mayHaveMissedEvents = true;
  } else if (!source) {
    openStream();
  }
}

function openStream() {
  closeStream();
  const stream = new EventSource("/api/events");
  source = stream;

  stream.addEventListener("open", () => {
    if (stream !== source) return;
    if (mayHaveMissedEvents) for (const s of [...subscribers]) s.onReconnect?.();
    mayHaveMissedEvents = false;
  });

  stream.addEventListener("error", () => {
    if (stream !== source) return;
    mayHaveMissedEvents = true;
    // The browser retries a dropped connection, but gives up after an HTTP error.
    if (stream.readyState === EventSource.CLOSED) {
      closeStream();
      retryTimer = setTimeout(openStream, RETRY_MS);
    }
  });

  for (const type of EVENT_TYPES) {
    stream.addEventListener(type, (message) => {
      if (stream !== source) return;
      const event = { type, ...JSON.parse((message as MessageEvent<string>).data) } as BoardEvent;
      for (const s of [...subscribers]) s.onEvent?.(event);
    });
  }
}

function closeStream() {
  clearTimeout(retryTimer);
  source?.close();
  source = null;
}
