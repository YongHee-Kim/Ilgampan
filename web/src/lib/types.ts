// Shapes from docs/api-contract.md and docs/github-like-board.md. Change the contract first, then this file.
// internal/api/shapes_test.go reads this file: keep each union of texts and each field on one line, with
// comments on lines of their own.

export type Status = "open" | "in_progress" | "blocked" | "review" | "closed";
export type Author = "human" | "agent";
export type Verdict = "" | "green" | "amber" | "red";
export type Mark = "" | "pass" | "fail";
export type CommentKind = "note" | "review_request" | "feedback";
export type MediaType = "image" | "video" | "audio" | "other";
/** "human" is the user, "agent" is any agent, and "" is nobody. */
export type Assignee = "" | "human" | "agent";
export type EventKind = "status" | "title" | "assignee" | "label_added" | "label_removed" | "body" | "repo_ref";

export interface Project {
  id: number;
  slug: string;
  name: string;
  repo_tag: string;
  created_at: string;
  counts: Record<Status, number>;
}

/** A label as it is shown on an issue. */
export interface IssueLabel {
  name: string;
  /** "#" and six lowercase hexadecimal digits. */
  colour: string;
  description: string;
}

/** A label of a project. */
export interface Label {
  id: number;
  project_id: number;
  name: string;
  colour: string;
  description: string;
  issue_count: number;
}

export interface IssueSummary {
  /** Unique on the whole board. Only for requests, never shown. */
  id: number;
  /** What people see as #42. Counts from 1 in each project. */
  number: number;
  project_id: number;
  project_slug: string;
  author: Author;
  agent_name: string;
  title: string;
  status: Status;
  /** By name. */
  labels: IssueLabel[];
  assignee: Assignee;
  repo_ref: string;
  created_at: string;
  updated_at: string;
  /** Drafts are not counted. */
  comment_count: number;
  attachment_count: number;
  latest_verdict: Verdict;
  /** "agent" = in the agent inbox; "human" = status is review. */
  waiting_on: "" | "agent" | "human";
}

export interface IssueDetail extends IssueSummary {
  body: string;
  /** Oldest first. */
  comments: Comment[];
  /** By id, without drafts. */
  attachments: Attachment[];
  /** Oldest first. */
  events: IssueEvent[];
  /** Other issues of the project that mention this one as #42. */
  mentioned_in: IssueRef[];
}

/** One change in an issue's history. */
export interface IssueEvent {
  id: number;
  author: Author;
  agent_name: string;
  created_at: string;
  kind: EventKind;
  /**
   * The value before. For labels, the name is in `old` if it was removed, and in `new` if it was added. For `body`,
   * `new` is always empty. For `status`, both are `in_progress` if an agent claimed an issue that already was.
   */
  old: string;
  new: string;
}

/** What is shown of an issue that a text refers to. */
export interface IssueRef {
  id: number;
  number: number;
  project_id: number;
  title: string;
  status: Status;
  project_slug: string;
  labels: IssueLabel[];
  author: Author;
  agent_name: string;
  created_at: string;
  /** Start of the description as plain text, up to 160 characters. */
  excerpt: string;
}

export interface Comment {
  id: number;
  author: Author;
  agent_name: string;
  kind: CommentKind;
  body: string;
  verdict: Verdict;
  review_id: number | null;
  created_at: string;
  /** Empty if never edited. */
  edited_at: string;
  /** True on a review whose agent session gets a message when the user answers. */
  wakes_agent: boolean;
  /** Only filled on review_request. */
  checklist: ChecklistItem[];
}

export interface ChecklistItem {
  id: number;
  position: number;
  text: string;
  sets: string[];
  mark: Mark;
  note: string;
}

export interface Attachment {
  id: number;
  /** null = belongs to the issue body. */
  comment_id: number | null;
  /** `set` and `version` are both empty, or both filled. */
  set: string;
  version: string;
  filename: string;
  ext: string;
  mime_type: string;
  size_bytes: number;
  media_type: MediaType;
  url: string;
  created_at: string;
}

export interface Health {
  status: "ok";
  /** Largest size of one file. */
  max_file_bytes: number;
}

export interface WebPlayer {
  folder: string;
  name: string;
  version: string;
  /** Lowercase, with the dot. */
  extensions: string[];
  entry_url: string;
}

// Request bodies

export interface NewProject {
  slug: string;
  name: string;
  repo_tag?: string;
}

export type ProjectPatch = Partial<Pick<Project, "name" | "repo_tag">>;

export interface NewLabel {
  name: string;
  colour: string;
  description?: string;
}

export type LabelPatch = Partial<Pick<Label, "name" | "colour" | "description">>;

/** What the server can filter by. */
export interface IssueFilter {
  project_id?: number;
  status?: Status;
  /** Empty means any, so nobody can't be asked for. */
  assignee?: Assignee;
  label?: string;
  q?: string;
}

export type IssueSort = "updated" | "newest" | "oldest" | "comments";
export type IssueTab = "open" | "closed";
export type AssigneeFilter = "human" | "agent" | "none";

/** What the address of an issue list can say. The page itself applies `tab`, `sort` and the assignee "none". */
export interface IssueListQuery {
  project_id?: number;
  tab?: IssueTab;
  status?: Status;
  assignee?: AssigneeFilter;
  label?: string;
  sort?: IssueSort;
  q?: string;
}

export interface NewIssue {
  project_id: number;
  title: string;
  body?: string;
  /** Names that the project has. */
  labels?: string[];
  /** An agent if left out. */
  assignee?: Assignee;
  repo_ref?: string;
}

export interface IssuePatch {
  title?: string;
  status?: Status;
  /** Names that the project has. Replaces the whole list. */
  labels?: string[];
  assignee?: Assignee;
  repo_ref?: string;
  body?: string;
  /** Drafts that become files of the description. */
  attachment_ids?: number[];
  /** The description that the page read. The answer is a 409 if it has changed since. */
  expected_body?: string;
}

export interface NewComment {
  body: string;
  attachment_ids?: number[];
}

export interface CommentEdit {
  /** The whole text. It may be empty only if the comment has files. */
  body: string;
  /** More drafts for the comment. */
  attachment_ids?: number[];
}

/** Issues of a project by number (up to 100), or the few that match a text, only of the project if it is given. */
export type RefQuery = { project_id: number; numbers: number[] } | { q: string; project_id?: number };

export interface VerdictItem {
  id: number;
  mark: Mark;
  note: string;
}

export interface NewVerdict {
  review_id: number;
  verdict: Exclude<Verdict, "">;
  body: string;
  items?: VerdictItem[];
  attachment_ids?: number[];
}

export interface UploadOptions {
  /** True for a file that belongs to a comment not yet posted. */
  draft?: boolean;
  set?: string;
  version?: string;
}

// Server-sent events

export type BoardEvent =
  | { type: "project.changed"; project_id: number }
  | { type: "issue.changed"; project_id: number; project_slug: string; issue_id: number; issue_number: number }
  | { type: "issue.deleted"; project_id: number; project_slug: string; issue_id: number; issue_number: number }
  | { type: "attachment.created"; project_id: number; project_slug: string; issue_id: number; issue_number: number }
  | { type: "comment.created"; project_id: number; project_slug: string; issue_id: number; issue_number: number; kind: CommentKind };

export interface FileTypeStat {
  count: number;
  bytes: number;
}

export interface StorageStats {
  db_bytes: number;
  media_bytes: number;
  orphans_bytes: number;
  webview_bytes: number;
  total_bytes: number;
  total_files: number;
  project_count: number;
  issue_count: number;
  by_type: Record<MediaType, FileTypeStat>;
}

export interface GlobalSettings {
  data_dir: string;
  default_data_dir: string;
  configured_data_dir: string;
  db_path: string;
  media_dir: string;
  overridden_by_flag: boolean;
  restart_required: boolean;
  backup_dir: string;
  auto_backup: boolean;
  backup_retention: number;
  last_backup_at: string;
  last_backup_path: string;
  stats: StorageStats;
}

export interface BackupStatus {
  state: "idle" | "running" | "done" | "error";
  dest_dir: string;
  total_files: number;
  copied_files: number;
  total_bytes: number;
  copied_bytes: number;
  current_file: string;
  error?: string;
}

export interface UpdateStatus {
  version: string;
  /** False for a copy that was built on this PC. */
  can_update: boolean;
  /** Empty until a check finds a release. */
  latest: string;
  notes_url: string;
  available: boolean;
  state: "idle" | "downloading" | "restarting" | "error";
  downloaded: number;
  total: number;
  error: string;
}

export interface MigrationStatus {
  state: "idle" | "running" | "done" | "error";
  source_dir: string;
  dest_dir: string;
  total_files: number;
  copied_files: number;
  total_bytes: number;
  copied_bytes: number;
  current_file: string;
  error?: string;
}
