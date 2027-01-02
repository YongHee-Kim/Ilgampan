// In-memory board that follows docs/api-contract.md and docs/github-like-board.md. Development only.
import type {
  Assignee,
  Attachment,
  Author,
  BoardEvent,
  ChecklistItem,
  Comment,
  CommentKind,
  EventKind,
  IssueDetail,
  IssueEvent,
  IssueLabel,
  IssueRef,
  IssueSummary,
  Label,
  Mark,
  MediaType,
  Project,
  Status,
} from "../src/lib/types.ts";
import { excerpt, mentions, replaceUploads } from "./markdown.ts";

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

/** GitHub's own, from internal/db/migrations/0002_labels_assignee_history.sql. Every project starts with them. */
export const DEFAULT_LABELS: readonly IssueLabel[] = [
  { name: "accessibility", colour: "#f143ab", description: "Barrier affecting people with disabilities" },
  { name: "bug", colour: "#d73a4a", description: "Something isn't working" },
  { name: "documentation", colour: "#0075ca", description: "Improvements or additions to documentation" },
  { name: "duplicate", colour: "#cfd3d7", description: "This issue or pull request already exists" },
  { name: "enhancement", colour: "#a2eeef", description: "New feature or request" },
  { name: "good first issue", colour: "#7057ff", description: "Good for newcomers" },
  { name: "help wanted", colour: "#008672", description: "Extra attention is needed" },
  { name: "invalid", colour: "#e4e669", description: "This doesn't seem right" },
  { name: "question", colour: "#d876e3", description: "Further information is requested" },
  { name: "wontfix", colour: "#ffffff", description: "This will not be worked on" },
];

const STATUSES: readonly unknown[] = ["open", "in_progress", "blocked", "review", "closed"];
export const MAX_UPLOAD_BYTES = 100 * 1024 * 1024;

// The limits in internal/board/text.go and refs.go.
const MAX_NAME = 100;
const MAX_TITLE = 200;
const MAX_REF = 200;
const MAX_LABEL = 50;
const MAX_DESCRIPTION = 200;
const MAX_BODY = 100_000;
const MAX_QUERY = 200;
const MAX_LABELS = 20;
const MAX_PROJECT_LABELS = 100;
const MAX_ATTACHMENTS = 200;
const MAX_REF_NUMBERS = 100;
const MAX_FOUND_REFS = 8;

interface ProjectRow extends Omit<Project, "counts"> {
  /** Only goes up, so that the number of a deleted issue isn't used again. */
  next_issue_number: number;
}
type LabelRow = Omit<Label, "issue_count">;
interface IssueRow {
  id: number;
  /** 1, 2, 3... in each project. */
  number: number;
  project_id: number;
  author: Author;
  agent_name: string;
  title: string;
  status: Status;
  /** Ids, so that a renamed label stays. */
  labels: number[];
  assignee: Assignee;
  /** The user assigned it to an agent, and none has answered yet. */
  handed_over: boolean;
  repo_ref: string;
  body: string;
  created_at: string;
  updated_at: string;
}
interface CommentRow extends Comment {
  issue_id: number;
}
interface EventRow extends IssueEvent {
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
type Actor = Pick<IssueEvent, "author" | "agent_name">;
type IssueChanges = Partial<Pick<IssueRow, "title" | "status" | "labels" | "assignee" | "repo_ref" | "body">>;

const USER: Actor = { author: "human", agent_name: "" };

export class MockStore {
  private projects: ProjectRow[] = [];
  private labels: LabelRow[] = [];
  private issues: IssueRow[] = [];
  private comments: CommentRow[] = [];
  private files: FileRow[] = [];
  private events: EventRow[] = [];
  // Different ranges make a mixed-up id easy to notice.
  private lastId = { project: 0, issue: 0, comment: 10, item: 500, file: 100, label: 1000, event: 5000 };

  /** Replaced while seeding, so that sample data has a history. */
  now: () => Date = () => new Date();
  onEvent: (event: BoardEvent) => void = () => {};

  // Projects

  listProjects(): Project[] {
    return this.projects.map((p) => this.projectView(p)).sort((a, b) => a.name.localeCompare(b.name, "en-GB"));
  }

  createProject(input: Input): Project {
    onlyFields(input, "slug", "name", "repo_tag");
    const slug = text(input, "slug").trim();
    if (!/^[a-z0-9-]{1,40}$/.test(slug)) {
      throw new HttpError(400, "A slug has 1 to 40 characters: a-z, 0-9 and -.");
    }
    const name = required(input, "name", "project name", MAX_NAME);
    const repoTag = line(input, "repo_tag", "repo tag", MAX_NAME);
    if (this.projects.some((p) => p.slug === slug)) throw new HttpError(409, `The slug "${slug}" is already in use.`);
    const row = {
      id: ++this.lastId.project,
      slug,
      name,
      repo_tag: repoTag,
      created_at: this.stamp(),
      next_issue_number: 1,
    };
    this.projects.push(row);
    for (const label of DEFAULT_LABELS) this.labels.push({ id: ++this.lastId.label, project_id: row.id, ...label });
    this.projectChanged(row.id);
    return this.projectView(row);
  }

  updateProject(id: number, input: Input): Project {
    onlyFields(input, "name", "repo_tag");
    const patch: Partial<ProjectRow> = {};
    if (has(input, "name")) patch.name = required(input, "name", "project name", MAX_NAME);
    if (has(input, "repo_tag")) patch.repo_tag = line(input, "repo_tag", "repo tag", MAX_NAME);
    needsChange(patch);
    const row = this.project(id);
    if (assignChanges(row, patch)) this.projectChanged(id);
    return this.projectView(row);
  }

  deleteProject(id: number) {
    this.project(id);
    for (const issue of this.issues.filter((i) => i.project_id === id)) this.removeIssue(issue.id);
    this.projects = this.projects.filter((p) => p.id !== id);
    this.labels = this.labels.filter((l) => l.project_id !== id);
    this.projectChanged(id);
  }

  // Labels

  listLabels(projectId: number): Label[] {
    this.project(projectId);
    return this.labelsOfProject(projectId).map((l) => this.labelView(l));
  }

  createLabel(projectId: number, input: Input): Label {
    onlyFields(input, "name", "colour", "description");
    const name = labelName(input);
    const row = { name, colour: colour(input), description: line(input, "description", "description", MAX_DESCRIPTION) };
    this.project(projectId);
    const { length } = this.labelsOfProject(projectId);
    if (length >= MAX_PROJECT_LABELS) {
      throw new HttpError(400, `The project has ${length} labels already. The limit is ${MAX_PROJECT_LABELS}.`);
    }
    this.checkLabelName(projectId, name);
    const label = { id: ++this.lastId.label, project_id: projectId, ...row };
    this.labels.push(label);
    this.projectChanged(projectId);
    return this.labelView(label);
  }

  updateLabel(id: number, input: Input): Label {
    onlyFields(input, "name", "colour", "description");
    const patch: Partial<LabelRow> = {};
    if (has(input, "name")) patch.name = labelName(input);
    if (has(input, "colour")) patch.colour = colour(input);
    if (has(input, "description")) patch.description = line(input, "description", "description", MAX_DESCRIPTION);
    needsChange(patch);
    const row = this.label(id);
    if (patch.name !== undefined) this.checkLabelName(row.project_id, patch.name, id);
    if (assignChanges(row, patch)) this.projectChanged(row.project_id);
    return this.labelView(row);
  }

  deleteLabel(id: number) {
    const label = this.label(id);
    for (const issue of this.issues) {
      if (!issue.labels.includes(id)) continue;
      issue.labels = issue.labels.filter((l) => l !== id);
      this.addEvent(issue, USER, "label_removed", label.name, "");
    }
    this.labels = this.labels.filter((l) => l.id !== id);
    this.projectChanged(label.project_id);
  }

  // Issues

  listIssues(query: URLSearchParams): IssueSummary[] {
    onlyKnown(query, "filter", "project_id, status, label, assignee or q", ["project_id", "status", "label", "assignee", "q"]);
    const projectId = query.get("project_id");
    const status = query.get("status");
    const assignee = query.get("assignee");
    const label = query.get("label")?.trim().toLowerCase();
    const q = query.get("q")?.trim().toLowerCase();
    if (projectId !== null) positive(projectId, "project_id");
    if (status) checkStatus(status);
    if (assignee) checkAssignee(assignee);
    return this.issues
      .filter((i) => !projectId || i.project_id === Number(projectId))
      .filter((i) => !status || i.status === status)
      .filter((i) => !assignee || i.assignee === assignee)
      .filter((i) => !label || this.labelsOf(i).some((l) => l.name === label))
      .filter((i) => !q || `${i.title}\n${i.body}`.toLowerCase().includes(q))
      .sort((a, b) => b.updated_at.localeCompare(a.updated_at) || b.id - a.id)
      .map((i) => this.summary(i));
  }

  /** With files, `upload:1` in the body stands for the first one. If anything is wrong, nothing is created. */
  createIssue(input: Input, author: Author = "human", agentName = "", files?: readonly NewFile[]): IssueDetail {
    onlyFields(input, "project_id", "title", "body", "labels", "assignee", "repo_ref");
    if (!Number.isSafeInteger(input.project_id) || (input.project_id as number) < 1) {
      throw new HttpError(400, "project_id must be a positive whole number.");
    }
    const projectId = input.project_id as number;
    const row: Omit<IssueRow, "id" | "number" | "created_at" | "updated_at"> = {
      project_id: projectId,
      author,
      agent_name: agentName,
      title: required(input, "title", "title", MAX_TITLE),
      status: "open",
      labels: [],
      // Only the user's own issues go to an agent by default.
      assignee: has(input, "assignee") ? checkAssignee(input.assignee) : author === "human" ? "agent" : "",
      handed_over: false,
      repo_ref: line(input, "repo_ref", "repo ref", MAX_REF),
      body: prose(input, "body", "body"),
    };
    const names = labelNames(input);
    const project = this.project(projectId);
    row.labels = this.labelIds(projectId, names);

    if (files) {
      if (files.length > MAX_ATTACHMENTS) tooMany(files.length, "files", MAX_ATTACHMENTS);
      files.forEach(checkSize);
      const urls = files.map((_, i) => `/api/media/${this.lastId.file + 1 + i}`);
      row.body = replaceUploads(row.body, urls, (name) => {
        throw new HttpError(400, `The description uses ${name}, but there are ${files.length} files.`);
      });
      checkLength(row.body, "body", MAX_BODY);
    }
    const now = this.stamp();
    // Taken last, so that a refused issue doesn't use up a number.
    const number = project.next_issue_number++;
    const issue: IssueRow = { ...row, id: ++this.lastId.issue, number, created_at: now, updated_at: now };
    this.issues.push(issue);
    for (const file of files ?? []) this.insertFile(issue, file, null, false);
    this.issueChanged(issue);
    return this.detail(issue);
  }

  getIssue(id: number): IssueDetail {
    return this.detail(this.issue(id));
  }

  /** By the number that people see. */
  getIssueByNumber(projectSlug: string, number: number): IssueDetail {
    const project = this.projects.find((p) => p.slug === projectSlug);
    if (!project) {
      if (!this.projects.length) throw new HttpError(404, "There are no projects yet. Ask the user to create one on the board.");
      const slugs = this.projects.map((p) => p.slug).sort();
      throw new HttpError(404, `There is no such project. Use one of: ${slugs.join(", ")}.`);
    }
    const row = this.issues.find((i) => i.project_id === project.id && i.number === number);
    if (!row) throw new HttpError(404, `There is no issue #${number} in project "${projectSlug}".`);
    return this.detail(row);
  }

  updateIssue(id: number, input: Input): IssueDetail {
    onlyFields(input, "title", "status", "labels", "assignee", "repo_ref", "body", "expected_body", "attachment_ids");
    // Check every field before changing any of them.
    const patch: IssueChanges = {};
    if (has(input, "title")) patch.title = required(input, "title", "title", MAX_TITLE);
    if (has(input, "status")) patch.status = checkStatus(input.status);
    if (has(input, "assignee")) patch.assignee = checkAssignee(input.assignee);
    if (has(input, "repo_ref")) patch.repo_ref = line(input, "repo_ref", "repo ref", MAX_REF);
    if (has(input, "body")) patch.body = prose(input, "body", "body");
    const names = has(input, "labels") ? labelNames(input) : null;
    const draftIds = attachmentIds(input);
    if (!Object.keys(patch).length && !names && !draftIds.length) throw new HttpError(400, "There is nothing to change.");

    const row = this.issue(id);
    if (has(input, "expected_body") && text(input, "expected_body") !== row.body) {
      throw new HttpError(409, "The description has changed since you read it. Look at the new one before you change it.");
    }
    if (patch.status === "review" && row.status !== "review") {
      throw new HttpError(400, "Only an agent can start a review, by posting one.");
    }
    if (names) patch.labels = this.labelIds(row.project_id, names);
    const drafts = this.drafts(id, draftIds, null);

    claim(drafts, null);
    if (this.change(row, USER, patch) || drafts.length) this.issueChanged(row);
    return this.detail(row);
  }

  deleteIssue(id: number) {
    const issue = this.issue(id);
    this.removeIssue(id);
    this.onEvent({ type: "issue.deleted", ...this.named(issue) });
  }

  // References

  /** Issues of a project by `numbers`, or the few that match `q`, only of the project if it is given. */
  getRefs(query: URLSearchParams): IssueRef[] {
    onlyKnown(query, "field", "project_id and numbers, or q and project_id", ["project_id", "numbers", "q"]);
    const [projectId, numbers, q] = [query.get("project_id"), query.get("numbers"), query.get("q")];
    if (numbers !== null && q !== null) throw new HttpError(400, "Give either numbers or q, but not both.");
    if (numbers !== null && projectId === null) throw new HttpError(400, "Give project_id with numbers.");
    if (numbers === null && q === null) throw new HttpError(400, "Give project_id and numbers, or q.");
    const project = projectId === null ? 0 : positive(projectId, "project_id");
    const issues = this.issues.filter((i) => !project || i.project_id === project);
    if (numbers !== null) {
      const list = numbers.split(",").map((number) => positive(number, "Each of the numbers"));
      if (list.length > MAX_REF_NUMBERS) tooMany(list.length, "issue numbers", MAX_REF_NUMBERS);
      this.project(project);
      return [...new Set(list)].flatMap((number) => issues.filter((i) => i.number === number)).map((i) => this.refView(i));
    }
    const words = line({ q }, "q", "search text", MAX_QUERY).toLowerCase();
    const byNumber = (i: IssueRow) => words !== "" && String(i.number).startsWith(words);
    // Numbers first, from the lowest, then titles from the newest.
    return issues
      .filter((i) => byNumber(i) || i.title.toLowerCase().includes(words))
      .sort(
        (a, b) =>
          Number(byNumber(b)) - Number(byNumber(a)) || (byNumber(a) ? a.number - b.number || a.id - b.id : b.id - a.id),
      )
      .slice(0, MAX_FOUND_REFS)
      .map((i) => this.refView(i));
  }

  // Comments and verdicts

  addComment(issueId: number, input: Input): Comment {
    onlyFields(input, "body", "attachment_ids");
    const issue = this.issue(issueId);
    const body = prose(input, "body", "comment");
    const drafts = this.drafts(issueId, attachmentIds(input));
    if (!body && !drafts.length) throw new HttpError(400, "Write something or attach a file.");
    const comment = this.insertComment(issue, { author: "human", kind: "note", body });
    claim(drafts, comment.id);
    this.commentCreated(issue, comment);
    return commentView(comment);
  }

  /** Only for the user's own notes. The issue's place in the inbox stays. */
  editComment(id: number, input: Input): Comment {
    onlyFields(input, "body", "attachment_ids");
    if (!has(input, "body")) throw new HttpError(400, 'The field "body" is missing. Send the whole text of the comment.');
    const body = prose(input, "body", "comment");
    const draftIds = attachmentIds(input);
    const comment = this.comments.find((c) => c.id === id);
    if (!comment) throw new HttpError(404, `There is no comment ${id}.`);
    if (comment.author !== "human") throw new HttpError(400, "Only your own comments can be edited, not an agent's.");
    if (comment.verdict) throw new HttpError(400, "A verdict can't be edited. Add a comment instead.");
    const issue = this.issue(comment.issue_id);
    const drafts = this.drafts(issue.id, draftIds, id);
    if (!body && !drafts.length && !this.files.some((f) => f.comment_id === id)) {
      throw new HttpError(400, "Write something or attach a file.");
    }
    if (body !== comment.body || drafts.length) {
      claim(drafts, id);
      comment.body = body;
      issue.updated_at = comment.edited_at = this.stamp();
      this.issueChanged(issue);
    }
    return commentView(comment);
  }

  postVerdict(issueId: number, input: Input): IssueDetail {
    const issue = this.issue(issueId);
    onlyFields(input, "review_id", "verdict", "body", "items", "attachment_ids");
    const { review_id: reviewId, verdict } = input;
    if (typeof reviewId !== "number") throw new HttpError(400, "review_id must be a number.");
    if (verdict !== "green" && verdict !== "amber" && verdict !== "red") {
      throw new HttpError(400, "The verdict must be green, amber or red.");
    }
    const body = prose(input, "body", "comment");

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
    const drafts = this.drafts(issueId, attachmentIds(input));

    for (const a of answers) Object.assign(review.checklist.find((i) => i.id === a.id)!, a);
    const comment = this.insertComment(issue, { author: "human", kind: "feedback", body, verdict, review_id: review.id });
    claim(drafts, comment.id);
    this.change(issue, USER, { status: verdict === "green" ? "closed" : "in_progress" });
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
      this.onEvent({ type: "attachment.created", ...this.named(issue) });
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
    this.change(issue, { author: "agent", agent_name: agentName }, { status: "review" });
    this.commentCreated(issue, comment);
    this.issueChanged(issue);
    return commentView(comment);
  }

  /** `more` may have `labels`, which replace the whole list, and `assignee`. */
  agentReply(issueId: number, body: string, status?: Status, agentName = "", more: Input = {}): Comment {
    onlyFields(more, "labels", "assignee");
    const issue = this.issue(issueId);
    const patch: IssueChanges = {};
    if (has(more, "assignee")) patch.assignee = checkAssignee(more.assignee);
    if (has(more, "labels")) patch.labels = this.labelIds(issue.project_id, labelNames(more));
    if (!body.trim()) throw new HttpError(400, "A reply needs a body.");
    if (status === "review") throw new HttpError(400, "Only post_review sets review.");
    if (status === "closed" && issue.status !== "closed") {
      const last = this.commentsOf(issueId).findLast((c) => c.verdict || c.kind === "review_request");
      if (last?.verdict !== "amber") throw new HttpError(400, "Only the user closes issues, except after amber.");
    }
    const comment = this.insertComment(issue, { author: "agent", agent_name: agentName, kind: "note", body });
    if (status !== undefined && issue.status !== "closed") patch.status = status;
    const changed = this.change(issue, { author: "agent", agent_name: agentName }, patch);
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
    if (!row) throw new HttpError(404, `There is no project ${id}.`);
    return row;
  }

  private label(id: number): LabelRow {
    const row = this.labels.find((l) => l.id === id);
    if (!row) throw new HttpError(404, `There is no label ${id}.`);
    return row;
  }

  /** By name. */
  private labelsOfProject(projectId: number): LabelRow[] {
    return this.labels.filter((l) => l.project_id === projectId).sort(byName);
  }

  /** By name. */
  private labelsOf(issue: IssueRow): IssueLabel[] {
    return this.labels
      .filter((l) => issue.labels.includes(l.id))
      .sort(byName)
      .map(({ name, colour, description }) => ({ name, colour, description }));
  }

  private checkLabelName(projectId: number, name: string, except?: number) {
    if (this.labels.some((l) => l.project_id === projectId && l.name === name && l.id !== except)) {
      throw new HttpError(409, `The project already has a label "${name}".`);
    }
  }

  /** Refuses names that the project doesn't have. The error lists those that it has. */
  private labelIds(projectId: number, names: string[]): number[] {
    const known = this.labelsOfProject(projectId);
    return names.map((name) => {
      const label = known.find((l) => l.name === name);
      if (label) return label.id;
      if (!known.length) throw new HttpError(400, `There is no label "${name}", as this project has no labels.`);
      const list = known.map((l) => (l.name.includes(",") ? `"${l.name}"` : l.name)).join(", ");
      throw new HttpError(400, `This project has no label "${name}". Use: ${list}.`);
    });
  }

  /** Changes an issue and adds what really changed to its history. Returns whether anything did. */
  private change(issue: IssueRow, by: Actor, patch: IssueChanges): boolean {
    const before = { ...issue, names: this.labelsOf(issue).map((l) => l.name) };
    const { labels = issue.labels, ...fields } = patch;
    const sameLabels = labels.length === issue.labels.length && labels.every((id) => issue.labels.includes(id));
    if (!assignChanges(issue, fields) && sameLabels) return false;
    if (!sameLabels) issue.labels = labels;
    // Only the user hands issues over. Any other new assignee ends that.
    if (issue.assignee !== before.assignee) issue.handed_over = by.author === "human" && issue.assignee === "agent";
    issue.updated_at = this.stamp();

    for (const kind of ["title", "status", "assignee"] as const) {
      if (issue[kind] !== before[kind]) this.addEvent(issue, by, kind, before[kind], issue[kind]);
    }
    if (issue.body !== before.body) this.addEvent(issue, by, "body", before.body, "");
    if (issue.repo_ref !== before.repo_ref) this.addEvent(issue, by, "repo_ref", before.repo_ref, issue.repo_ref);
    const names = this.labelsOf(issue).map((l) => l.name);
    for (const name of before.names) if (!names.includes(name)) this.addEvent(issue, by, "label_removed", name, "");
    for (const name of names) if (!before.names.includes(name)) this.addEvent(issue, by, "label_added", "", name);
    return true;
  }

  private addEvent(issue: IssueRow, by: Actor, kind: EventKind, old: string, value: string) {
    this.events.push({
      id: ++this.lastId.event,
      issue_id: issue.id,
      ...by,
      created_at: this.stamp(),
      kind,
      old,
      new: value,
    });
  }

  private removeIssue(id: number) {
    this.issues = this.issues.filter((i) => i.id !== id);
    this.comments = this.comments.filter((c) => c.issue_id !== id);
    this.files = this.files.filter((f) => f.issue_id !== id);
    this.events = this.events.filter((e) => e.issue_id !== id);
  }

  private issue(id: number): IssueRow {
    const row = this.issues.find((i) => i.id === id);
    if (!row) throw new HttpError(404, `There is no issue #${id}.`);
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
      edited_at: "",
      wakes_agent: false,
      checklist: [],
      ...fields,
      id: ++this.lastId.comment,
      issue_id: issue.id,
      created_at: this.stamp(),
    };
    this.comments.push(row);
    issue.updated_at = row.created_at;
    if (row.author === "agent") issue.handed_over = false;
    return row;
  }

  private insertFile(issue: IssueRow, file: NewFile, commentId: number | null, draft: boolean): FileRow {
    const set = file.set?.trim() ?? "";
    const version = file.version?.trim() ?? "";
    if (!set !== !version) throw new HttpError(400, "Give both a set and a version, or neither.");
    checkSize(file);
    const filename = file.filename.split(/[/\\]/).at(-1)!;
    const ext = /\.[^.]+$/.exec(filename)?.[0].toLowerCase() ?? "";
    const [mediaType, mimeType] = MIME[ext] ?? ["other", "application/octet-stream"];
    const id = ++this.lastId.file;
    const row: FileRow = {
      id,
      comment_id: commentId,
      set,
      version,
      filename,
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

  /**
   * Finds drafts to claim, without claiming anything yet. The owner is an existing comment, or null for the
   * description. Leave it out for a new comment, which has no files to compare with.
   */
  private drafts(issueId: number, ids: number[], owner?: number | null): FileRow[] {
    const rows = [...new Set(ids)].map((id) => {
      const row = this.files.find((f) => f.id === id && f.issue_id === issueId && f.draft);
      if (!row) throw new HttpError(400, "An attachment isn't a draft on this issue. It may have been posted already, or removed after 24 hours. Attach the file again.");
      return row;
    });
    if (!rows.length) return rows;
    const others = this.files.filter((f) => f.issue_id === issueId && !f.draft && f.comment_id === owner);
    const versions = [...others, ...rows].filter((f) => f.set).map((f) => JSON.stringify([f.set, f.version]));
    if (new Set(versions).size < versions.length) {
      throw new HttpError(400, "Two attachments have the same set and version.");
    }
    return rows;
  }

  private projectChanged(id: number) {
    this.onEvent({ type: "project.changed", project_id: id });
  }

  private commentCreated(issue: IssueRow, comment: CommentRow) {
    this.onEvent({ type: "comment.created", ...this.named(issue), kind: comment.kind });
  }

  private issueChanged(issue: IssueRow) {
    this.onEvent({ type: "issue.changed", ...this.named(issue) });
  }

  /** How events name an issue. */
  private named({ id, number, project_id }: IssueRow) {
    return { project_id, project_slug: this.project(project_id).slug, issue_id: id, issue_number: number };
  }

  private projectView({ next_issue_number: _, ...row }: ProjectRow): Project {
    const counts: Record<Status, number> = { open: 0, in_progress: 0, blocked: 0, review: 0, closed: 0 };
    for (const i of this.issues) if (i.project_id === row.id) counts[i.status]++;
    return { ...row, counts };
  }

  private labelView(row: LabelRow): Label {
    return { ...row, issue_count: this.issues.filter((i) => i.labels.includes(row.id)).length };
  }

  private refView(row: IssueRow): IssueRef {
    const { id, number, project_id, title, status, author, agent_name, created_at } = row;
    return {
      ...{ id, number, project_id, title, status, author, agent_name, created_at },
      project_slug: this.project(project_id).slug,
      labels: this.labelsOf(row),
      excerpt: excerpt(row.body),
    };
  }

  /** Other issues of the project whose description or comments mention this one, by number. */
  private mentionedIn({ id, number, project_id }: IssueRow): IssueRef[] {
    const mentionsIt = (body: string) => body.includes(`#${number}`) && mentions(body).includes(number);
    return this.issues
      .filter((i) => i.project_id === project_id && i.id !== id)
      .filter((i) => mentionsIt(i.body) || this.commentsOf(i.id).some((c) => mentionsIt(c.body)))
      .map((i) => this.refView(i));
  }

  private summary(row: IssueRow): IssueSummary {
    const { body: _b, handed_over: _h, ...fields } = row;
    const comments = this.commentsOf(row.id);
    return {
      ...fields,
      labels: this.labelsOf(row),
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
      events: this.events.filter((e) => e.issue_id === row.id).map(({ issue_id: _, ...event }) => event),
      mentioned_in: this.mentionedIn(row),
    };
  }
}

/** The inbox rules come first, so a note written during a review still reaches the agent. See inInbox in issues.go. */
function waitingOn(issue: IssueRow, last: Comment | undefined): IssueSummary["waiting_on"] {
  const closed = issue.status === "closed";
  // Agents must hear of every verdict, whoever is assigned.
  if (last?.verdict) return "agent";
  if (issue.assignee !== "human" && (last ? last.author === "human" : issue.author === "human" && !closed)) return "agent";
  if (issue.handed_over && !closed) return "agent";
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

function claim(files: FileRow[], commentId: number | null) {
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

function byName(a: { name: string }, b: { name: string }): number {
  return a.name < b.name ? -1 : a.name > b.name ? 1 : 0;
}

/** Sets the values that differ, and returns whether any did. */
function assignChanges<T extends object>(row: T, patch: Partial<T>): boolean {
  const changed = Object.entries(patch).filter(([key, value]) => row[key as keyof T] !== value);
  Object.assign(row, Object.fromEntries(changed));
  return changed.length > 0;
}

// Checks of what was sent, with the board's own words

/** A field that is undefined counts as missing, because JSON would leave it out. */
const has = (input: Input, key: string) => input[key] !== undefined;

/** The board is strict, so that a mistake is reported rather than ignored. */
function onlyFields(input: Input, ...names: string[]) {
  for (const key of Object.keys(input)) {
    if (!names.includes(key)) throw new HttpError(400, `The request isn't right: unknown field "${key}".`);
    if (input[key] === null) throw new HttpError(400, "The request contains null. Leave a field out instead.");
  }
}

function onlyKnown(query: URLSearchParams, what: string, use: string, names: string[]) {
  for (const key of query.keys()) {
    if (!names.includes(key)) throw new HttpError(400, `Unknown ${what} "${key}". Use ${use}.`);
    if (query.getAll(key).length > 1) throw new HttpError(400, `Give "${key}" only once.`);
  }
}

function needsChange(patch: object) {
  if (!Object.keys(patch).length) throw new HttpError(400, "There is nothing to change.");
}

export function positive(value: string, name: string): number {
  if (!/^[1-9]\d*$/.test(value)) throw new HttpError(400, `${name} must be a positive whole number.`);
  return Number(value);
}

function text(input: Input, key: string): string {
  const value = input[key] ?? "";
  if (typeof value !== "string") throw new HttpError(400, `The field "${key}" has the wrong type.`);
  return value;
}

function checkLength(value: string, name: string, limit: number) {
  const { length } = [...value];
  if (length > limit) throw new HttpError(400, `The ${name} has ${length} characters. The limit is ${limit}.`);
}

function tooMany(count: number, name: string, limit: number): never {
  throw new HttpError(400, `There are ${count} ${name}. The limit is ${limit}.`);
}

function checkSize(file: NewFile) {
  if (file.data.length > MAX_UPLOAD_BYTES) throw new HttpError(413, "The file is larger than the limit of 100 MB.");
}

/** One line, with single spaces. */
function line(input: Input, key: string, name: string, limit: number): string {
  const value = text(input, key).replace(/\s+/g, " ").trim();
  checkLength(value, name, limit);
  return value;
}

function required(input: Input, key: string, name: string, limit: number): string {
  const value = line(input, key, name, limit);
  if (!value) throw new HttpError(400, `The ${name} can't be empty.`);
  return value;
}

/** Markdown, where space at the start has a meaning. */
function prose(input: Input, key: string, name: string): string {
  const value = text(input, key).trimEnd();
  checkLength(value, name, MAX_BODY);
  return value;
}

function labelName(input: Input): string {
  return required(input, "name", "label name", MAX_LABEL).toLowerCase();
}

function colour(input: Input): string {
  const value = text(input, "colour").trim().toLowerCase();
  if (!/^#[0-9a-f]{6}$/.test(value)) {
    throw new HttpError(400, "A colour is # and six hexadecimal digits, such as #d73a4a.");
  }
  return value;
}

function labelNames(input: Input): string[] {
  const value = input.labels ?? [];
  if (!Array.isArray(value)) throw new HttpError(400, 'The field "labels" has the wrong type.');
  const names = value.map((name) => line({ labels: name }, "labels", "label", MAX_LABEL).toLowerCase());
  const tidy = [...new Set(names.filter(Boolean))];
  if (tidy.length > MAX_LABELS) tooMany(tidy.length, "labels", MAX_LABELS);
  return tidy;
}

function attachmentIds(input: Input): number[] {
  const value = input.attachment_ids ?? [];
  if (!Array.isArray(value) || value.some((id) => typeof id !== "number")) {
    throw new HttpError(400, 'The field "attachment_ids" has the wrong type.');
  }
  if (value.length > MAX_ATTACHMENTS) tooMany(value.length, "attachments", MAX_ATTACHMENTS);
  return value;
}

function checkAssignee(value: unknown): Assignee {
  if (value !== "" && value !== "human" && value !== "agent") {
    throw new HttpError(400, "The assignee must be human, agent or empty.");
  }
  return value;
}

function checkStatus(value: unknown): Status {
  if (!STATUSES.includes(value)) throw new HttpError(400, "The status must be open, in_progress, blocked, review or closed.");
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

