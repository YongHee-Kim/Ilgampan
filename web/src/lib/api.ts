import type {
  Attachment,
  BackupStatus,
  BoardEvent,
  Comment,
  CommentEdit,
  GlobalSettings,
  Health,
  IssueDetail,
  IssueFilter,
  IssuePatch,
  IssueRef,
  IssueSummary,
  Label,
  LabelPatch,
  MigrationStatus,
  NewComment,
  NewIssue,
  NewLabel,
  NewProject,
  NewVerdict,
  Project,
  ProjectPatch,
  RefQuery,
  UpdateStatus,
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

export const updateProject = (id: number, patch: ProjectPatch) =>
  request<Project>("PATCH", `/api/projects/${id}`, patch);

export const deleteProject = (id: number) => request<void>("DELETE", `/api/projects/${id}`);

export const openProjectRepo = (id: number) => request<void>("POST", `/api/projects/${id}/open-repo`);

// Global settings

export const getSettings = (signal?: AbortSignal) => request<GlobalSettings>("GET", "/api/settings", undefined, signal);

export const updateSettings = (data_dir: string) => request<GlobalSettings>("PATCH", "/api/settings", { data_dir });

export const openSettingsPath = (target: "data" | "db" | "media" | "source" | "dest" | "backup" | "last_backup") =>
  request<void>("POST", "/api/settings/open", { target });

export const pickDataFolder = () => request<{ path: string; cancelled: boolean }>("POST", "/api/settings/pick-folder");

export const startDataMigration = (input: { data_dir?: string; reset?: boolean }) =>
  request<MigrationStatus>("POST", "/api/settings/migrate", input);

export const getDataMigration = () => request<MigrationStatus>("GET", "/api/settings/migrate");

export const updateBackupSettings = (input: {
  backup_dir?: string;
  auto_backup?: boolean;
  backup_retention?: number;
}) => request<GlobalSettings>("PATCH", "/api/settings/backup", input);

export const startBackupNow = (backup_dir?: string) =>
  request<BackupStatus>("POST", "/api/settings/backup/run", backup_dir ? { backup_dir } : {});

export const getBackupStatus = () => request<BackupStatus>("GET", "/api/settings/backup/status");

export const getUpdate = (signal?: AbortSignal) => request<UpdateStatus>("GET", "/api/update", undefined, signal);
/** Asks GitHub for the latest release. */
export const checkForUpdate = () => request<UpdateStatus>("POST", "/api/update/check");
/** Downloads the release that the last check found, and restarts the board. */
export const installUpdate = () => request<UpdateStatus>("POST", "/api/update/install");

export const openLocalFile = (path: string) => request<void>("POST", "/api/open-local-file", { path });

// Labels

export const listLabels = (projectId: number, signal?: AbortSignal) =>
  request<Label[]>("GET", `/api/projects/${projectId}/labels`, undefined, signal);

export const createLabel = (projectId: number, input: NewLabel) =>
  request<Label>("POST", `/api/projects/${projectId}/labels`, input);

/** The change shows on every issue that has the label. */
export const updateLabel = (id: number, patch: LabelPatch) => request<Label>("PATCH", `/api/labels/${id}`, patch);

export const deleteLabel = (id: number) => request<void>("DELETE", `/api/labels/${id}`);

// Issues

export function listIssues(filter: IssueFilter = {}, signal?: AbortSignal): Promise<IssueSummary[]> {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(filter)) {
    if (value !== undefined && value !== "") query.set(key, String(value));
  }
  const suffix = query.size ? `?${query}` : "";
  return request("GET", `/api/issues${suffix}`, undefined, signal);
}

/**
 * With files, everything goes in one request, so that an agent never sees half an issue. In the description,
 * `upload:1` as the address of a link or picture stands for the first file.
 */
export async function createIssue(
  input: NewIssue,
  files: readonly File[] = [],
  signal?: AbortSignal,
): Promise<IssueDetail> {
  if (!files.length) return request("POST", "/api/issues", input, signal);
  await checkSizes(files, signal);
  const form = new FormData();
  form.append("issue", JSON.stringify(input)); // The board needs it before the files.
  for (const file of files) form.append("file", file, file.name);
  return request("POST", "/api/issues", form, signal);
}

/** By the number that people see. All other requests take the issue's internal id. */
export const getIssue = (projectSlug: string, number: number, signal?: AbortSignal) =>
  request<IssueDetail>("GET", `/api/issues/${projectSlug}/${number}`, undefined, signal);

export const getIssueById = (id: number, signal?: AbortSignal) =>
  request<IssueDetail>("GET", `/api/issues/${id}`, undefined, signal);

export const updateIssue = (id: number, patch: IssuePatch) =>
  request<IssueDetail>("PATCH", `/api/issues/${id}`, patch);

export const deleteIssue = (id: number) => request<void>("DELETE", `/api/issues/${id}`);

export const addComment = (issueId: number, input: NewComment) =>
  request<Comment>("POST", `/api/issues/${issueId}/comments`, input);

/** Only for the user's own comments, and not for verdicts. */
export const editComment = (id: number, input: CommentEdit) =>
  request<Comment>("PATCH", `/api/comments/${id}`, input);

/** Issues that don't exist are left out. */
export async function getRefs(query: RefQuery, signal?: AbortSignal): Promise<IssueRef[]> {
  if ("numbers" in query) {
    if (!query.numbers.length) return []; // The board refuses an empty list.
    const path = `/api/refs?project_id=${query.project_id}&numbers=${query.numbers.join(",")}`;
    return request("GET", path, undefined, signal);
  }
  const search = new URLSearchParams({ q: query.q });
  if (query.project_id !== undefined) search.set("project_id", String(query.project_id));
  return request("GET", `/api/refs?${search}`, undefined, signal);
}

/** Rejects with a 409 ApiError if a newer review exists. Keep the user's text when that happens. */
export const postVerdict = (issueId: number, input: NewVerdict) =>
  request<IssueDetail>("POST", `/api/issues/${issueId}/verdict`, input);

// Media

export async function uploadAttachment(
  issueId: number,
  file: File,
  options: UploadOptions = {},
  signal?: AbortSignal,
): Promise<Attachment> {
  await checkSizes([file], signal);
  const form = new FormData();
  if (options.draft) form.set("draft", "1");
  if (options.set) form.set("set", options.set);
  if (options.version) form.set("version", options.version);
  form.set("file", file, file.name);
  return request("POST", `/api/issues/${issueId}/attachments`, form, signal);
}

/**
 * Refuses files that are too large before any of them is sent, because the browser would send all of a file
 * before the board could refuse it. The limit is asked for each time, so that a board that was restarted with
 * another one is never judged by the old one.
 */
async function checkSizes(files: readonly File[], signal?: AbortSignal): Promise<void> {
  const limit = await fileLimit(signal);
  if (limit === undefined || files.every((file) => file.size <= limit)) return;
  // The same words as the board's own.
  const size = limit % (1 << 20) === 0 ? `${limit / (1 << 20)} MB` : `${limit} bytes`;
  throw new ApiError(413, `The file is larger than the limit of ${size}.`);
}

let lastFileLimit: number | undefined;

/** The last known upload size limit in bytes, for synchronous checks during drop events. */
export const cachedFileLimit = (): number | undefined => lastFileLimit;

/** The largest file that the board takes, or undefined if it can't say. */
export async function fileLimit(signal?: AbortSignal): Promise<number | undefined> {
  try {
    const health = await request<Health | undefined>("GET", "/api/health", undefined, signal);
    const limit = health?.max_file_bytes;
    if (typeof limit === "number" && limit > 0) {
      lastFileLimit = limit;
      return limit;
    }
    return undefined;
  } catch (err) {
    if (signal?.aborted) throw err;
    return undefined;
  }
}

/** The status that the board gives for a media file, or 0 if it can't be reached. */
export async function mediaStatus(url: string, signal?: AbortSignal): Promise<number> {
  try {
    return (await fetch(url, { method: "HEAD", cache: "no-store", signal })).status;
  } catch {
    return 0;
  }
}

export const mediaUrl = (attachmentId: number) => `/api/media/${attachmentId}`;

export const listPlayers = (signal?: AbortSignal) =>
  request<WebPlayer[]>("GET", "/api/players", undefined, signal);

// Live updates

/** The stream is open, or has dropped, or is closed because the tab is hidden. */
export type Connection = "open" | "lost" | "paused";

export interface EventListenerSet {
  onEvent?: (event: BoardEvent) => void;
  /** Events may have been missed, so refetch whatever is on screen. */
  onReconnect?: () => void;
  onConnection?: (connection: Connection) => void;
}

const EVENT_TYPES = [
  "project.changed",
  "issue.changed",
  "issue.deleted",
  "comment.created",
  "attachment.created",
] as const satisfies readonly BoardEvent["type"][];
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
    for (const s of [...subscribers]) s.onConnection?.("paused");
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
    for (const s of [...subscribers]) s.onConnection?.("open");
    if (mayHaveMissedEvents) for (const s of [...subscribers]) s.onReconnect?.();
    mayHaveMissedEvents = false;
  });

  stream.addEventListener("error", () => {
    if (stream !== source) return;
    mayHaveMissedEvents = true;
    for (const s of [...subscribers]) s.onConnection?.("lost");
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
