// Shapes from docs/api-contract.md. Change the contract first, then this file.

export type Status = "open" | "in_progress" | "review" | "closed";
export type Author = "human" | "agent";
export type Verdict = "" | "green" | "amber" | "red";
export type Mark = "" | "pass" | "fail";
export type CommentKind = "note" | "review_request" | "feedback";
export type MediaType = "image" | "video" | "audio" | "other";

export interface Project {
  id: number;
  slug: string;
  name: string;
  repo_tag: string;
  created_at: string;
  counts: Record<Status, number>;
}

export interface IssueSummary {
  id: number;
  project_id: number;
  project_slug: string;
  author: Author;
  agent_name: string;
  title: string;
  status: Status;
  labels: string[];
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

export interface IssueFilter {
  project_id?: number;
  status?: Status;
  label?: string;
  q?: string;
}

export interface NewIssue {
  project_id: number;
  title: string;
  body?: string;
  labels?: string[];
  repo_ref?: string;
}

export type IssuePatch = Partial<
  Pick<IssueDetail, "title" | "status" | "labels" | "repo_ref" | "body">
>;

export interface NewComment {
  body: string;
  attachment_ids?: number[];
}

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
  | { type: "issue.changed"; project_id: number; issue_id: number }
  | { type: "attachment.created"; project_id: number; issue_id: number }
  | { type: "comment.created"; project_id: number; issue_id: number; kind: CommentKind };
