# API Contract

Exact shapes shared by the Go backend, the Svelte frontend and the mock server. The [plan](development-plan-local-ai-issue-board.md) explains why; this file defines what. If the two disagree, stop and ask the orchestrator.

## Conventions

* JSON uses `snake_case`. Every field is always present. Empty text is `""` and empty lists are `[]`, never `null`. Only fields marked `| null` can be null.
* Times are ISO-8601 UTC, such as `2026-12-29T21:30:00Z`.
* Errors return `{"error": "Readable message"}` with 400 (invalid), 403 (refused origin or host), 404 (not found), 409 (out of date), 413 (too large) or 500 (a fault in the board, or a full disk or read-only data folder, which the message names). An unknown `/api` address or method returns 404.
* Creating returns 201 with the full object. Updating returns 200 with the full object. Deleting returns 204.

## Types

```ts
type Status = "open" | "in_progress" | "review" | "closed";
type Author = "human" | "agent";
type Verdict = "" | "green" | "amber" | "red";
type Assignee = "" | "human" | "agent";
type EventKind = "status" | "title" | "assignee" | "label_added" | "label_removed";

interface Project {
  id: number; slug: string; name: string; repo_tag: string; created_at: string;
  counts: Record<Status, number>;
}

interface IssueLabel {
  name: string; colour: string; description: string;
}

interface Label {
  id: number; project_id: number; name: string; colour: string; description: string;
  issue_count: number;
}

interface IssueSummary {
  id: number; number: number; project_id: number; project_slug: string;
  author: Author; agent_name: string;
  title: string; status: Status; labels: IssueLabel[]; assignee: Assignee; repo_ref: string;
  created_at: string; updated_at: string;
  comment_count: number; attachment_count: number;   // Drafts are not counted
  latest_verdict: Verdict;
  waiting_on: "" | "agent" | "human";                // See below
}

interface IssueDetail extends IssueSummary {
  body: string;
  comments: Comment[];        // Oldest first
  attachments: Attachment[];  // By id, without drafts
  events: IssueEvent[];       // Oldest first
  mentioned_in: IssueRef[];   // Other issues in the same project that mention this one as #42
}

interface IssueEvent {
  id: number; author: Author; agent_name: string; created_at: string;
  kind: EventKind; old: string; new: string;         // For labels, name is in old or new. For body, new is empty
                                                     // For status, both are in_progress if an agent claimed the issue
}

interface IssueRef {
  id: number; project_id: number; number: number;
  title: string; status: Status; project_slug: string;
  labels: IssueLabel[]; author: Author; agent_name: string; created_at: string;
  excerpt: string;            // Start of the description as plain text, up to 160 characters
}

interface Comment {
  id: number; author: Author; agent_name: string;
  kind: "note" | "review_request" | "feedback";
  body: string; verdict: Verdict; review_id: number | null;
  created_at: string; edited_at: string;             // "" if never edited
  wakes_agent: boolean;       // Only true on a review_request whose agent gave its session
  checklist: ChecklistItem[]; // Only on review_request
}

interface ChecklistItem {
  id: number; position: number; text: string; sets: string[];
  mark: "" | "pass" | "fail"; note: string;
}

interface Attachment {
  id: number; comment_id: number | null;  // null = belongs to the issue body
  set: string; version: string;           // Both empty, or both filled
  filename: string; ext: string; mime_type: string; size_bytes: number;
  media_type: "image" | "video" | "audio" | "other";
  url: string;                            // "/api/media/{id}"
  created_at: string;
}

interface WebPlayer {
  folder: string; name: string; version: string;
  extensions: string[];                   // Lowercase, with the dot
  entry_url: string;                      // "/players/{folder}/player.js"
}
```

## Endpoints

| Request | Body or query | Returns |
| :--- | :--- | :--- |
| `GET /api/projects` | | `Project[]`, by name |
| `POST /api/projects` | `{slug, name, repo_tag?}` | `Project`. 409 if the slug exists |
| `PATCH /api/projects/{id}` | Any of `{name, repo_tag}` | `Project` |
| `DELETE /api/projects/{id}` | | 204 |
| `GET /api/projects/{id}/labels` | | `Label[]`, by name |
| `POST /api/projects/{id}/labels` | `{name, colour, description?}` | `Label`. 409 if the name exists |
| `PATCH /api/labels/{id}` | Any of `{name, colour, description}` | `Label`. Renaming updates every issue |
| `DELETE /api/labels/{id}` | | 204. Removes it from its issues |
| `GET /api/issues` | `project_id?`, `status?`, `assignee?`, `label?`, `q?` | `IssueSummary[]`, latest `updated_at` first |
| `POST /api/issues` | `{project_id, title, body?, labels?, assignee?, repo_ref?}` | `IssueDetail` |
| `POST /api/issues` as a form | `issue` (the JSON above), then any number of `file` | `IssueDetail`. See below |
| `GET /api/issues/{project}/{number}` | | `IssueDetail` |
| `GET /api/issues/{id}` | | `IssueDetail` (by internal `id`) |
| `PATCH /api/issues/{id}` | Any of `{title, status, labels, assignee, repo_ref, body, attachment_ids, expected_body}` | `IssueDetail` |
| `DELETE /api/issues/{id}` | | 204. Its files are removed from the disk |
| `POST /api/issues/{id}/comments` | `{body, attachment_ids?}` | `Comment` |
| `PATCH /api/comments/{id}` | `{body, attachment_ids?}` | `Comment`. 400 for an agent's comment or a verdict |
| `POST /api/issues/{id}/verdict` | See below | `IssueDetail` |
| `POST /api/issues/{id}/attachments` | Multipart: `file`, `draft?` (`1`), `set?`, `version?` | `Attachment` |
| `GET /api/refs` | `project_id` and `numbers=1,2,3` (up to 100), or `q` and `project_id?` | `IssueRef[]` |
| `GET` or `HEAD /api/media/{id}` | | File, with range support. Drafts too |
| `GET /api/players` | | `WebPlayer[]`, by folder, read from the data folder each time |
| `GET` or `HEAD /players/{folder}/{file}` | | A file of a web player |
| `GET /api/update` | | `UpdateStatus`: this version, and the release that the last check found |
| `POST /api/update/check` | | `UpdateStatus`. Asks GitHub for the latest release; 502 if that fails |
| `POST /api/update/install` | | 202 and `UpdateStatus`, then the board restarts. 409 if there is nothing to install or it is a local build |
| `GET /api/events` | | SSE stream |
| `GET /api/health` | | `{"status": "ok", "max_file_bytes": 104857600}` |

* `waiting_on` is `agent` if the issue is in the inbox: either its latest comment is a human verdict, or it is not assigned to `human` and awaits an agent's reply/first answer, or the user handed it over by assigning an existing issue to `agent` (until an agent responds or it closes). Otherwise it is `human` if the status is `review`, or empty. The review queue therefore filters by `status=review`, not by `waiting_on`.
* `latest_verdict` is the last verdict given, even if a newer review is waiting.
* `PATCH /api/issues/{id}` refuses `status: "review"` with 400 unless the issue is already in `review`. Only `post_review` starts a review. `expected_body` alone with nothing else to change returns 400; a mismatched `expected_body` returns 409.
* A slug is 1 to 40 characters: `a-z`, `0-9` and `-`. It cannot be changed after creation.
* Every project starts with GitHub's ten default labels. Labels belong to a project and are sent by name (`labels: ["bug"]`); an unknown label returns 400 listing the valid ones. Colours are `#` and six lowercase hex digits.
* An empty `assignee` query parameter on `GET /api/issues` means no filter (so unassigned issues are not filtered via the server). On `POST /api/issues`, omitting `assignee` defaults to `"agent"`; sending `""` leaves it unassigned.
* On multipart `POST /api/issues`, `issue` must come first. `upload:1` in links or pictures is replaced with the first file's media URL; if anything fails, neither the issue nor any file is kept. In a plain JSON `POST /api/issues`, `upload:N` stays as written.
* `PATCH /api/comments/{id}` requires `body` (even when only adding `attachment_ids`) so adding a file can't accidentally erase comment text.
* Issues are numbered `1, 2, 3, ...` per project (`number`), and numbers are never reused. `GET /api/issues/{id}` and mutation routes (`PATCH`/`DELETE /api/issues/{id}`, comments, verdicts, attachments) still take the internal `id`.
* `GET /api/refs?project_id=P&numbers=1,2,3` leaves out numbers that don't exist, returns 404 for an unknown project, returns 400 if `ids` is passed or `project_id` is missing, and refuses more than 100 numbers. `GET /api/refs?q=` returns up to 8 matches (numbers starting with `q`, then titles containing it, `project_id` first; an unknown `project_id` returns `[]`); an empty `q` returns the newest issues.
* `mentioned_in` lists issues in the same project whose description or comments mention this issue as `#42` (excluding code).
* The page reads `max_file_bytes` before each upload and refuses a larger file itself, in the server's words.
* `q` searches titles and bodies.
* Labels are trimmed, lowercased and without duplicates.
* `body` in a comment may be empty only if it has attachments.
* In an upload, the form fields come before the file; otherwise 400.
* Browsers keep media but check each time that it hasn't changed (`no-cache` with an `ETag`), because ids start again in a new data folder. An impossible range returns 416 as plain text.
* `attachment_ids` must be drafts on the same issue. Posting claims them. 400 if two of them have the same `set` and `version`.

### Verdict

```json
{
  "review_id": 17,
  "verdict": "red",
  "body": "[109@0:12.4] Knock and tone still feel separate.",
  "items": [{"id": 5, "mark": "fail", "note": "Better, but still two sounds"}],
  "attachment_ids": [112]
}
```

* 409 unless `review_id` is the latest review on the issue and the status is `review`.
* 400 if `amber` or `red` has no `body` and no item with a `note`.
* Items left out keep an empty mark. The verdict, marks, claimed attachments and status are saved in one transaction.
* `green` closes the issue. `amber` and `red` set it to `in_progress`.
* If the review has `wakes_agent`, the board then sends a message to that agent's Orca session. The answer doesn't wait for this and doesn't say whether it worked.

### SSE

```text
event: comment.created
data: {"project_id": 1, "project_slug": "audio", "issue_id": 42, "issue_number": 7, "kind": "review_request"}
```

Draft uploads send no event. Project counts change with `issue.changed`, so refetch projects on that too.

Events: `project.changed` (only `project_id`; omits `project_slug`, `issue_id`, and `issue_number`; also sent when project labels change), `issue.changed`, `issue.deleted` (same shape as `issue.changed`), `comment.created` and `attachment.created`. `comment.created` also has `"kind"`, so the page can show a toast for `review_request`. Heartbeats are SSE comment lines. The client refetches after any event it cares about, and after reconnecting.

## Media Types

| `media_type` | Extensions |
| :--- | :--- |
| `image` | `.png` `.jpg` `.jpeg` `.gif` `.webp` `.avif` |
| `video` | `.mp4` `.webm` `.mov` |
| `audio` | `.wav` `.mp3` `.ogg` `.flac` `.m4a` |
| `other` | Everything else, always sent as a download with `application/octet-stream` |

## Timestamps

`[108@0:05.2]` or `[109@0:12.4-0:15]`: attachment id, `@`, start, and an optional end after it. Minutes may exceed 59, seconds have two digits, and there are up to three decimals. The end must be later than the start; otherwise it stays plain text. Pattern:

```text
\[(\d+)@(\d+):([0-5]\d(?:\.\d{1,3})?)(?:-(\d+):([0-5]\d(?:\.\d{1,3})?))?\]
```

## Markdown

Issue bodies and comments are GitHub-style Markdown. HTML is shown as text. Two additions, which the MCP tool descriptions should mention:

* `#42` links to issue 42 within the same project (`#/issues/{slug}/42`).
* `![label](/api/media/108)` shows one of the board's own images. Images from other addresses become links, so reading a comment never contacts another server.
