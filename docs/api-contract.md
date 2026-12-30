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

interface Project {
  id: number; slug: string; name: string; repo_tag: string; created_at: string;
  counts: Record<Status, number>;
}

interface IssueSummary {
  id: number; project_id: number; project_slug: string;
  author: Author; agent_name: string;
  title: string; status: Status; labels: string[]; repo_ref: string;
  created_at: string; updated_at: string;
  comment_count: number; attachment_count: number;   // Drafts are not counted
  latest_verdict: Verdict;
  waiting_on: "" | "agent" | "human";                // See below
}

interface IssueDetail extends IssueSummary {
  body: string;
  comments: Comment[];        // Oldest first
  attachments: Attachment[];  // By id, without drafts
}

interface Comment {
  id: number; author: Author; agent_name: string;
  kind: "note" | "review_request" | "feedback";
  body: string; verdict: Verdict; review_id: number | null; created_at: string;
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
| `DELETE /api/projects/{id}` | | 204 |
| `GET /api/issues` | `project_id?`, `status?`, `label?`, `q?` | `IssueSummary[]`, latest `updated_at` first |
| `POST /api/issues` | `{project_id, title, body?, labels?, repo_ref?}` | `IssueDetail` |
| `GET /api/issues/{id}` | | `IssueDetail` |
| `PATCH /api/issues/{id}` | Any of `{title, status, labels, repo_ref, body}` | `IssueDetail` |
| `POST /api/issues/{id}/comments` | `{body, attachment_ids?}` | `Comment` |
| `POST /api/issues/{id}/verdict` | See below | `IssueDetail` |
| `POST /api/issues/{id}/attachments` | Multipart: `file`, `draft?` (`1`), `set?`, `version?` | `Attachment` |
| `GET` or `HEAD /api/media/{id}` | | File, with range support. Drafts too |
| `GET /api/players` | | `WebPlayer[]` |
| `GET /api/events` | | SSE stream |
| `GET /api/health` | | `{"status": "ok", "max_file_bytes": 104857600}` |

* `waiting_on` is `agent` if the issue is in the inbox (plan, section 5). Otherwise it is `human` if the status is `review`, or empty. The review queue therefore filters by `status=review`, not by `waiting_on`.
* `latest_verdict` is the last verdict given, even if a newer review is waiting.
* `PATCH` refuses `status: "review"` with 400 unless the issue is already in `review`. Only `post_review` starts a review.
* A slug is 1 to 40 characters: `a-z`, `0-9` and `-`.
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

### SSE

```text
event: comment.created
data: {"project_id": 1, "issue_id": 42}
```

Draft uploads send no event. Project counts change with `issue.changed`, so refetch projects on that too.

Events: `project.changed` (no `issue_id`), `issue.changed`, `comment.created` and `attachment.created`. `comment.created` also has `"kind"`, so the page can show a toast for `review_request`. Heartbeats are SSE comment lines. The client refetches after any event it cares about, and after reconnecting.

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

* `#42` links to that issue.
* `![label](/api/media/108)` shows one of the board's own images. Images from other addresses become links, so reading a comment never contacts another server.
