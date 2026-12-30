// In-memory board that follows docs/api-contract.md. Development only.
import type {
  Attachment,
  Author,
  BoardEvent,
  ChecklistItem,
  Comment,
  CommentKind,
  IssueDetail,
  IssueSummary,
  Mark,
  MediaType,
  Project,
  Status,
} from "../src/lib/types.ts";

export class HttpError extends Error {
  readonly status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

const MIME: Record<string, [MediaType, string]> = {
  ".png": ["image", "image/png"],
  ".jpg": ["image", "image/jpeg"],
  ".jpeg": ["image", "image/jpeg"],
  ".gif": ["image", "image/gif"],
  ".webp": ["image", "image/webp"],
  ".avif": ["image", "image/avif"],
  ".mp4": ["video", "video/mp4"],
  ".webm": ["video", "video/webm"],
  ".mov": ["video", "video/quicktime"],
  ".wav": ["audio", "audio/wav"],
  ".mp3": ["audio", "audio/mpeg"],
  ".ogg": ["audio", "audio/ogg"],
  ".flac": ["audio", "audio/flac"],
  ".m4a": ["audio", "audio/mp4"],
};

const STATUSES: readonly unknown[] = ["open", "in_progress", "review", "closed"];
export const MAX_UPLOAD_BYTES = 100 * 1024 * 1024;

type ProjectRow = Omit<Project, "counts">;
interface IssueRow {
  id: number;
  project_id: number;
  author: Author;
  agent_name: string;
  title: string;
  status: Status;
  labels: string[];
  repo_ref: string;
  body: string;
  created_at: string;
  updated_at: string;
}
interface CommentRow extends Comment {
  issue_id: number;
}
interface FileRow extends Attachment {
  issue_id: number;
  draft: boolean;
  data: Buffer;
}

export interface NewFile {
  filename: string;
  data: Buffer;
  set?: string;
  version?: string;
}

type Input = Record<string, unknown>;

export class MockStore {
  private projects: ProjectRow[] = [];
  private issues: IssueRow[] = [];
  private comments: CommentRow[] = [];
  private files: FileRow[] = [];
  // Different ranges make a mixed-up id easy to notice.
  private lastId = { project: 0, issue: 0, comment: 10, item: 500, file: 100 };

  /** Replaced while seeding, so that sample data has a history. */
  now: () => Date = () => new Date();
  onEvent: (event: BoardEvent) => void = () => {};

  // Projects

  listProjects(): Project[] {
    return this.projects.map((p) => this.projectView(p)).sort((a, b) => a.name.localeCompare(b.name, "en-GB"));
  }

  createProject(input: Input): Project {
    const slug = text(input, "slug");
    const name = text(input, "name").trim();
    if (!/^[a-z0-9-]{1,40}$/.test(slug)) {
      throw new HttpError(400, "A slug is 1 to 40 characters: a-z, 0-9 and -.");
    }
    if (!name) throw new HttpError(400, "A project needs a name.");
    if (this.projects.some((p) => p.slug === slug)) throw new HttpError(409, `The slug "${slug}" is already used.`);
    const row = { id: ++this.lastId.project, slug, name, repo_tag: text(input, "repo_tag"), created_at: this.stamp() };
    this.projects.push(row);
    this.onEvent({ type: "project.changed", project_id: row.id });
    return this.projectView(row);
  }

  deleteProject(id: number) {
    this.project(id);
    const gone = new Set(this.issues.filter((i) => i.project_id === id).map((i) => i.id));
    this.projects = this.projects.filter((p) => p.id !== id);
    this.issues = this.issues.filter((i) => !gone.has(i.id));
    this.comments = this.comments.filter((c) => !gone.has(c.issue_id));
    this.files = this.files.filter((f) => !gone.has(f.issue_id));
    this.onEvent({ type: "project.changed", project_id: id });
  }

  // Issues

  listIssues(query: URLSearchParams): IssueSummary[] {
    const projectId = query.get("project_id");
    const status = query.get("status");
    const label = query.get("label")?.trim().toLowerCase();
    const q = query.get("q")?.trim().toLowerCase();
    if (projectId && !/^\d+$/.test(projectId)) throw new HttpError(400, "project_id must be a number.");
    if (status) checkStatus(status);
    return this.issues
      .filter((i) => !projectId || i.project_id === Number(projectId))
      .filter((i) => !status || i.status === status)
      .filter((i) => !label || i.labels.includes(label))
      .filter((i) => !q || `${i.title}\n${i.body}`.toLowerCase().includes(q))
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id)
      .map((i) => this.summary(i));
  }

  createIssue(input: Input, author: Author = "human", agentName = ""): IssueDetail {
    if (typeof input.project_id !== "number") throw new HttpError(400, "project_id must be a number.");
    this.project(input.project_id);
    const now = this.stamp();
    const row: IssueRow = {
      id: this.lastId.issue + 1,
      project_id: input.project_id,
      author,
      agent_name: agentName,
      title: title(input),
      status: "open",
      labels: labels(input),
      repo_ref: text(input, "repo_ref"),
      body: text(input, "body"),
      created_at: now,
      updated_at: now,
    };
    this.lastId.issue++;
    this.issues.push(row);
    this.issueChanged(row);
    return this.detail(row);
  }

  getIssue(id: number): IssueDetail {
    return this.detail(this.issue(id));
  }

  updateIssue(id: number, input: Input): IssueDetail {
    const row = this.issue(id);
    // Check every field before changing any of them.
    const patch: Partial<IssueRow> = {};
    if ("title" in input) patch.title = title(input);
    if ("status" in input) patch.status = checkStatus(input.status);
    if (patch.status === "review" && row.status !== "review") throw new HttpError(400, "Only an agent can start a review.");
    if ("labels" in input) patch.labels = labels(input);
    if ("repo_ref" in input) patch.repo_ref = text(input, "repo_ref");
    if ("body" in input) patch.body = text(input, "body");
    if (!Object.keys(patch).length) throw new HttpError(400, "There is nothing to change.");
    Object.assign(row, patch, { updated_at: this.stamp() });
    this.issueChanged(row);
    return this.detail(row);
  }

  // Comments and verdicts

  addComment(issueId: number, input: Input): Comment {
    const issue = this.issue(issueId);
    const body = text(input, "body");
    const drafts = this.drafts(issueId, input);
    if (!body.trim() && !drafts.length) throw new HttpError(400, "Write something or attach a file.");
    const comment = this.insertComment(issue, { author: "human", kind: "note", body });
    claim(drafts, comment.id);
    this.commentCreated(issue, comment);
    return commentView(comment);
  }

  postVerdict(issueId: number, input: Input): IssueDetail {
    const issue = this.issue(issueId);
    const { review_id: reviewId, verdict } = input;
    if (typeof reviewId !== "number") throw new HttpError(400, "review_id must be a number.");
    if (verdict !== "green" && verdict !== "amber" && verdict !== "red") {
      throw new HttpError(400, "The verdict must be green, amber or red.");
    }
    const body = text(input, "body");

    const review = this.latestReview(issueId);
    if (issue.status !== "review") throw new HttpError(409, "This issue is no longer waiting for a review.");
    if (!review || review.id !== reviewId) throw new HttpError(409, "There is a newer review. Check it before you answer.");

    const answers = verdictItems(input);
    const answered = new Set<number>();
    for (const a of answers) {
      if (!review.checklist.some((i) => i.id === a.id)) {
        throw new HttpError(400, `Checklist item ${a.id} isn't part of this review.`);
      }
      if (answered.has(a.id)) throw new HttpError(400, `Checklist item ${a.id} is listed twice.`);
      answered.add(a.id);
    }
    if (verdict !== "green" && !body.trim() && !answers.some((a) => a.note.trim())) {
      throw new HttpError(400, "Say what needs to change, in the comment or in a checklist note.");
    }
    const drafts = this.drafts(issueId, input);

    for (const a of answers) Object.assign(review.checklist.find((i) => i.id === a.id)!, a);
    const comment = this.insertComment(issue, { author: "human", kind: "feedback", body, verdict, review_id: review.id });
    claim(drafts, comment.id);
    issue.status = verdict === "green" ? "closed" : "in_progress";
    this.commentCreated(issue, comment);
    this.issueChanged(issue);
    return this.detail(issue);
  }

  // Attachments

  addAttachment(issueId: number, file: NewFile, draft = false): Attachment {
    const issue = this.issue(issueId);
    const taken = this.files.some(
      (f) => f.issue_id === issueId && !f.draft && f.comment_id === null && f.set && f.set === file.set && f.version === file.version,
    );
    if (!draft && taken) throw new HttpError(400, `The issue already has version "${file.version}" of the set "${file.set}".`);
    const row = this.insertFile(issue, file, null, draft);
    if (!draft) {
      issue.updated_at = row.created_at;
      this.onEvent({ type: "attachment.created", project_id: issue.project_id, issue_id: issue.id });
    }
    return fileView(row);
  }

  media(id: number): { attachment: Attachment; data: Buffer } {
    const row = this.files.find((f) => f.id === id);
    if (!row) throw new HttpError(404, "File not found.");
    return { attachment: fileView(row), data: row.data };
  }

  // What agents do over MCP

  postReview(
    issueId: number,
    summary: string,
    files: NewFile[] = [],
    checklist: { text: string; sets?: string[] }[] = [],
    agentName = "",
  ): Comment {
    const issue = this.issue(issueId);
    if (!summary.trim() && !files.length) throw new HttpError(400, "Write a summary or attach a file.");
    checkReview(files, checklist);
    const comment = this.insertComment(issue, {
      author: "agent",
      agent_name: agentName,
      kind: "review_request",
      body: summary,
      checklist: checklist.map((c, i) => ({
        id: ++this.lastId.item,
        position: i + 1,
        text: c.text,
        sets: [...new Set(c.sets)],
        mark: "",
        note: "",
      })),
    });
    for (const f of files) this.insertFile(issue, f, comment.id, false);
    issue.status = "review";
    this.commentCreated(issue, comment);
    this.issueChanged(issue);
    return commentView(comment);
  }

  agentReply(issueId: number, body: string, status?: Status, agentName = ""): Comment {
    const issue = this.issue(issueId);
    if (!body.trim()) throw new HttpError(400, "A reply needs a body.");
    if (status === "review") throw new HttpError(400, "Only post_review sets review.");
    if (status === "closed" && issue.status !== "closed") {
      const last = this.commentsOf(issueId).findLast((c) => c.verdict || c.kind === "review_request");
      if (last?.verdict !== "amber") throw new HttpError(400, "Only the user closes issues, except after amber.");
    }
    const comment = this.insertComment(issue, { author: "agent", agent_name: agentName, kind: "note", body });
    const changed = status !== undefined && issue.status !== "closed" && status !== issue.status;
    if (changed) issue.status = status;
    this.commentCreated(issue, comment);
    if (changed) this.issueChanged(issue);
    return commentView(comment);
  }

  /** What the real server does at startup with drafts older than 24 hours. Here, age doesn't matter. */
  expireDrafts() {
    this.files = this.files.filter((f) => !f.draft);
  }

  // Helpers

  private stamp(): string {
    return this.now().toISOString().replace(/\.\d+Z$/, "Z");
  }

  private project(id: number): ProjectRow {
    const row = this.projects.find((p) => p.id === id);
    if (!row) throw new HttpError(404, "Project not found.");
    return row;
  }

  private issue(id: number): IssueRow {
    const row = this.issues.find((i) => i.id === id);
    if (!row) throw new HttpError(404, "Issue not found.");
    return row;
  }

  private commentsOf(issueId: number): CommentRow[] {
    return this.comments.filter((c) => c.issue_id === issueId);
  }

  private latestReview(issueId: number): CommentRow | undefined {
    return this.commentsOf(issueId).findLast((c) => c.kind === "review_request");
  }

  private insertComment(
    issue: IssueRow,
    fields: { author: Author; kind: CommentKind; body: string } & Partial<Comment>,
  ): CommentRow {
    const row: CommentRow = {
      agent_name: "",
      verdict: "",
      review_id: null,
      checklist: [],
      ...fields,
      id: ++this.lastId.comment,
      issue_id: issue.id,
      created_at: this.stamp(),
    };
    this.comments.push(row);
    issue.updated_at = row.created_at;
    return row;
  }

  private insertFile(issue: IssueRow, file: NewFile, commentId: number | null, draft: boolean): FileRow {
    const set = file.set?.trim() ?? "";
    const version = file.version?.trim() ?? "";
    if (!set !== !version) throw new HttpError(400, "Give both a set and a version, or neither.");
    if (file.data.length > MAX_UPLOAD_BYTES) throw new HttpError(413, "The file is larger than the limit of 100 MB.");
    const ext = /\.[^./\\]+$/.exec(file.filename)?.[0].toLowerCase() ?? "";
    const [mediaType, mimeType] = MIME[ext] ?? ["other", "application/octet-stream"];
    const id = ++this.lastId.file;
    const row: FileRow = {
      id,
      comment_id: commentId,
      set,
      version,
      filename: file.filename,
      ext,
      mime_type: mimeType,
      size_bytes: file.data.length,
      media_type: mediaType,
      url: `/api/media/${id}`,
      created_at: this.stamp(),
      issue_id: issue.id,
      draft,
      data: file.data,
    };
    this.files.push(row);
    return row;
  }

  /** Checks `attachment_ids` without claiming anything yet. */
  private drafts(issueId: number, input: Input): FileRow[] {
    const ids = input.attachment_ids ?? [];
    if (!Array.isArray(ids)) throw new HttpError(400, "attachment_ids must be a list.");
    const rows = [...new Set(ids)].map((id) => {
      const row = this.files.find((f) => f.id === id && f.issue_id === issueId && f.draft);
      if (!row) throw new HttpError(400, "An attachment isn't a draft on this issue. It may have been posted already, or removed after 24 hours. Attach the file again.");
      return row;
    });
    const versions = rows.filter((r) => r.set).map((r) => JSON.stringify([r.set, r.version]));
    if (new Set(versions).size < versions.length) throw new HttpError(400, "Two files have the same set and version.");
    return rows;
  }

  private commentCreated(issue: IssueRow, comment: CommentRow) {
    this.onEvent({
      type: "comment.created",
      project_id: issue.project_id,
      issue_id: issue.id,
      kind: comment.kind,
    });
  }

  private issueChanged(issue: IssueRow) {
    this.onEvent({ type: "issue.changed", project_id: issue.project_id, issue_id: issue.id });
  }

  private projectView(row: ProjectRow): Project {
    const counts: Record<Status, number> = { open: 0, in_progress: 0, review: 0, closed: 0 };
    for (const i of this.issues) if (i.project_id === row.id) counts[i.status]++;
    return { ...row, counts };
  }

  private summary(row: IssueRow): IssueSummary {
    const { body: _, ...fields } = row;
    const comments = this.commentsOf(row.id);
    return {
      ...fields,
      labels: [...row.labels],
      project_slug: this.project(row.project_id).slug,
      comment_count: comments.length,
      attachment_count: this.files.filter((f) => f.issue_id === row.id && !f.draft).length,
      latest_verdict: comments.findLast((c) => c.verdict)?.verdict ?? "",
      waiting_on: waitingOn(row, comments.at(-1)),
    };
  }

  private detail(row: IssueRow): IssueDetail {
    return {
      ...this.summary(row),
      body: row.body,
      comments: this.commentsOf(row.id).map(commentView),
      attachments: this.files.filter((f) => f.issue_id === row.id && !f.draft).map(fileView),
    };
  }
}

/** The inbox rules come first, so a note written during a review still reaches the agent. */
function waitingOn(issue: IssueRow, last: Comment | undefined): IssueSummary["waiting_on"] {
  if (last ? last.author === "human" : issue.author === "human" && issue.status !== "closed") return "agent";
  return issue.status === "review" ? "human" : "";
}

function checkReview(files: NewFile[], checklist: { text: string; sets?: string[] }[]) {
  const versions = new Set<string>();
  const sets = new Set<string>();
  for (const { set = "", version = "" } of files) {
    if (!set) continue;
    const key = JSON.stringify([set, version]);
    if (versions.has(key)) throw new HttpError(400, `Two attachments have the set "${set}" and the version "${version}".`);
    versions.add(key);
    sets.add(set);
  }
  checklist.forEach((item, i) => {
    if (!item.text.trim()) throw new HttpError(400, "A checklist item needs text.");
    const unknown = item.sets?.find((set) => !sets.has(set));
    if (unknown !== undefined) {
      throw new HttpError(400, `Checklist item ${i + 1} names the set "${unknown}", but no attachment in this review has it.`);
    }
  });
}

function claim(files: FileRow[], commentId: number) {
  for (const f of files) {
    f.comment_id = commentId;
    f.draft = false;
  }
}

function commentView({ issue_id: _, ...comment }: CommentRow): Comment {
  return { ...comment, checklist: comment.checklist.map((i): ChecklistItem => ({ ...i, sets: [...i.sets] })) };
}

function fileView({ issue_id: _i, draft: _d, data: _b, ...attachment }: FileRow): Attachment {
  return attachment;
}

function text(input: Input, key: string): string {
  const value = input[key] ?? "";
  if (typeof value !== "string") throw new HttpError(400, `${key} must be text.`);
  return value;
}

function title(input: Input): string {
  const value = text(input, "title").trim();
  if (!value) throw new HttpError(400, "An issue needs a title.");
  return value;
}

function labels(input: Input): string[] {
  const value = input.labels ?? [];
  if (!Array.isArray(value) || value.some((l) => typeof l !== "string")) {
    throw new HttpError(400, "labels must be a list of text.");
  }
  return [...new Set(value.map((l: string) => l.trim().toLowerCase()).filter(Boolean))];
}

function checkStatus(value: unknown): Status {
  if (!STATUSES.includes(value)) throw new HttpError(400, "The status must be open, in_progress, review or closed.");
  return value as Status;
}

function verdictItems(input: Input): { id: number; mark: Mark; note: string }[] {
  const value = input.items ?? [];
  if (!Array.isArray(value)) throw new HttpError(400, "items must be a list.");
  return value.map((item: Input | null) => {
    const { id, mark = "", note = "" } = item ?? {};
    if (typeof id !== "number") throw new HttpError(400, "Each item needs an id.");
    if (mark !== "" && mark !== "pass" && mark !== "fail") throw new HttpError(400, "A mark is pass, fail or empty.");
    if (typeof note !== "string") throw new HttpError(400, "note must be text.");
    return { id, mark, note };
  });
}

