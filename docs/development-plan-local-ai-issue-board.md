# Development Plan: Minimal Local AI Media Review & Issue Board

> **Goal:** Build a small, single-binary board where AI agents post work for review and one person reviews it on the same PC. **Media review is the main purpose**: comparing versions of audio, video and images, and giving feedback tied to an exact moment. Issue tracking exists to support it. Optimised for low agent token usage and a small footprint.

---

## 1. Scope & Assumptions

* **One user, one PC.** The browser, server and all agents run on the same Windows machine.
* **No LAN mode.** The server listens on `127.0.0.1` only, with no option to change this.
* **Agents connect over HTTP MCP only.** There is no stdio mode.
* **Agents pick up feedback in two ways:** when prompted by the user, or by polling. With Orca, a verdict also wakes the session that posted the review (#49). The board never starts new agents.
* **Individual files are small, but a review can hold many.** The first real use is AkboPlayer's listening reviews: about 35 WAV files of up to 10 MB each, in sets of two or three labelled versions. The cap is 100 MB **per file**.
* **The board will replace AkboPlayer's `reviews/open.cmd`,** so it needs that page's checklists and three verdicts. The board doesn't start programs, so a check that needs `akbo.exe` shows its command to copy.

### Related Documents

* [user-guide.md](user-guide.md): how to build, start and use the board, and how to connect agents.
* [github-like-board.md](github-like-board.md): labels, assignees, history, references and the other changes agreed in issue #2.
* [tasks.md](tasks.md): features, tasks, assignments and progress.
* [api-contract.md](api-contract.md): exact JSON shapes and rules shared by the backend and frontend.
* [web-player-contract.md](web-player-contract.md): how to add players for formats browsers don't support, starting with Akbo.
* [archive/development-plan-original.md](archive/development-plan-original.md): the first version of this plan, for reference only.

### Non-Goals (Do NOT Build)

* No user accounts, auth, OAuth or RBAC.
* No Git server integration, cloning, webhooks or PR syncing (only free-text `repo_tag` / `repo_ref` labels).
* No cloud storage drivers. Files stay on local disk.
* No heavy UI component libraries.
* No starting other programs and no transcoding. Custom formats use web players (see [section 9](#9-web-players)).

---

## 2. Tech Stack

| Layer | Choice | Constraints / Notes |
| :--- | :--- | :--- |
| **Backend** | Go 1.25+ (`net/http` stdlib) | Single static binary for Windows. Use stdlib routing patterns, `os.Root` and `http.CrossOriginProtection`. |
| **Database** | `modernc.org/sqlite` | Pure Go, no CGO. Set pragmas in the DSN so they apply to **every** pooled connection (see section 4). |
| **Media** | `http.ServeContent` | HTTP `206` range requests, so video and audio can seek. |
| **Live Updates** | Server-Sent Events (SSE) | `/api/events` pushes changes to the open browser tab. |
| **Agent Interface** | `github.com/modelcontextprotocol/go-sdk/mcp` | Streamable HTTP at `/mcp`, with `Stateless: true`. Tools return compact plain text. |
| **Frontend** | Svelte 5 (Vite SPA, TypeScript) + Tailwind CSS | **Runes only** (`$state`, `$derived`, `$effect`, `$props`). No legacy `let`/`$:` reactivity. |
| **Markdown** | `marked` + `DOMPurify` | Agent-written Markdown must always be sanitised before rendering. |

### CLI Flags

| Flag | Default | Purpose |
| :--- | :--- | :--- |
| `--port` | `8080` | Port on `127.0.0.1`. |
| `--data` | `data` folder beside the executable | Database, media and web players. Never depends on the working directory. Log the resolved path at startup. |
| `--max-upload-mb` | `100` | Maximum size per file, for uploads and MCP attachments. |

---

## 3. Repository Structure

```text
(repo root)
├── cmd/server/main.go         # Flags, wiring, HTTP server
├── internal/
│   ├── db/                    # SQLite init, migrations, queries
│   ├── board/                 # Shared rules: status changes, inbox, attachments
│   ├── api/                   # REST handlers, media serving, SSE hub, request guards
│   └── mcp/                   # MCP server (5 tools returning plain text)
├── web/
│   ├── embed.go               # package web: //go:embed all:dist
│   ├── public/.gitkeep        # Vite copies this into dist on each build
│   ├── dist/.gitkeep          # Committed so a fresh clone compiles
│   ├── package.json
│   ├── vite.config.ts
│   ├── index.html
│   └── src/
│       ├── main.ts
│       ├── app.css
│       ├── App.svelte
│       ├── lib/
│       │   ├── api.ts         # Fetch wrapper + SSE subscriber
│       │   ├── markdown.ts    # marked + DOMPurify + timestamp links
│       │   └── types.ts
│       └── components/
│           ├── Sidebar.svelte
│           ├── IssueList.svelte
│           ├── IssueDetail.svelte
│           ├── CommentComposer.svelte
│           ├── MediaPreview.svelte
│           ├── CompareViewer.svelte
│           └── WebPlayer.svelte
├── .gitignore                 # data/, web/node_modules/, web/dist/* (except .gitkeep)
└── go.mod
```

* The embed directive must live in `web/embed.go`. Go embed patterns cannot contain `..`, so `cmd/server/main.go` cannot reach `web/dist`.
* REST and MCP must both call `internal/board`, so the status rules and SSE broadcasts are the same for each.

---

## 4. Database (SQLite)

### Connection Rules

* Set these in the DSN using `_pragma`, not with a one-off `PRAGMA` statement: `foreign_keys(1)`, `busy_timeout(5000)`, `journal_mode(WAL)`, `synchronous(NORMAL)`.
* Use `_txlock=immediate` so write transactions take the lock up front.
* Track the schema version with `PRAGMA user_version` and apply numbered migrations in order.
* Store timestamps as ISO-8601 UTC `TEXT`.

### Schema (Migration 1)

```sql
CREATE TABLE projects (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    repo_tag    TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);

CREATE TABLE issues (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '', -- Optional, e.g. "claude" or "codex"
    title       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open'
                CHECK (status IN ('open', 'in_progress', 'review', 'closed')),
    repo_ref    TEXT NOT NULL DEFAULT '',
    body        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL            -- Also updated by new comments and attachments
);

CREATE TABLE issue_labels (
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    label       TEXT NOT NULL,           -- Trimmed, lowercase
    PRIMARY KEY (issue_id, label)
) WITHOUT ROWID;

CREATE TABLE comments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'note'
                CHECK (kind IN ('note', 'review_request', 'feedback')),
    body        TEXT NOT NULL,
    verdict     TEXT NOT NULL DEFAULT ''
                CHECK (verdict IN ('', 'green', 'amber', 'red')),
    review_id   INTEGER REFERENCES comments(id) ON DELETE CASCADE, -- The review a verdict answers
    created_at  TEXT NOT NULL,
    CHECK ((verdict = '') = (review_id IS NULL))
);

CREATE TABLE checklist_items (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    comment_id  INTEGER NOT NULL REFERENCES comments(id) ON DELETE CASCADE, -- The review request
    position    INTEGER NOT NULL,        -- 1, 2, 3...
    text        TEXT NOT NULL,
    sets        TEXT NOT NULL DEFAULT '[]', -- JSON array of set names to show beside the item
    mark        TEXT NOT NULL DEFAULT '' CHECK (mark IN ('', 'pass', 'fail')),
    note        TEXT NOT NULL DEFAULT '',
    UNIQUE (comment_id, position)
);

CREATE TABLE attachments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    comment_id  INTEGER REFERENCES comments(id) ON DELETE CASCADE,
    set_name    TEXT NOT NULL DEFAULT '', -- Groups versions to compare, e.g. "strikes C4"
    version     TEXT NOT NULL DEFAULT '', -- Label within the set, e.g. "before", "new", "real piano"
    filename    TEXT NOT NULL,            -- Original name, for display only
    ext         TEXT NOT NULL,            -- Lowercase, including dot
    mime_type   TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    draft       INTEGER NOT NULL DEFAULT 0, -- 1 until the comment it belongs to is posted
    created_at  TEXT NOT NULL,
    CHECK ((set_name = '') = (version = ''))
);

CREATE UNIQUE INDEX idx_attachments_version ON attachments(comment_id, set_name, version)
    WHERE set_name <> '';
CREATE INDEX idx_issues_project_status ON issues(project_id, status);
CREATE INDEX idx_issue_labels_label ON issue_labels(label);
CREATE INDEX idx_comments_issue ON comments(issue_id, id);
CREATE INDEX idx_attachments_issue ON attachments(issue_id);
```

### Media Files

* Store files as `media/{issue_id}/{attachment_id}{ext}`. Never use the original filename on disk.
* Stream each file to a temporary name while enforcing the size limit, then rename it into place.
* Deleting a project cascades in the database but **not on disk**, so remove its media folders afterwards. Windows may refuse to delete a file that is open, so also look for orphaned files at startup. Move them to `orphans/` in the data folder and log it; **never delete them automatically**, because a lost or replaced database would make every file look like an orphan.
* Only one copy of the program may use a data folder at a time.
* Browser uploads for a comment start as drafts, and posting the comment claims them. Agents therefore never see feedback before its screenshots. Delete drafts older than 24 hours at startup.

---

## 5. Review Workflow

| Action | Effect |
| :--- | :--- |
| Agent calls `post_review` | Adds a `review_request` comment and sets status to `review`. |
| User clicks **Approve** | Verdict `green`. Sets status to `closed`. Text and files are optional. |
| User clicks **Approve with follow-ups** | Verdict `amber`. Sets status to `in_progress`. The agent creates follow-up issues, then closes this one. |
| User clicks **Request changes** | Verdict `red`. Sets status to `in_progress`. |
| User adds a normal comment | Adds a `note`. Status is unchanged. |

A verdict is a `feedback` comment linked to the review it answers. It saves the text and all checklist marks and notes together. Only the latest review can receive a verdict, and only while the issue is in `review`. `amber` and `red` need some text, either in the comment or in a checklist note.

### Checklists

A review can include a list of criteria, each naming the sets to compare. The user gives each one a pass or fail and an optional note. Marks aren't compulsory. Unposted answers are kept in the browser, so closing the tab doesn't lose them.

### Agent Inbox

An issue is **waiting on an agent** when the last thing written on it came from the user:

* its latest comment has `author = 'human'`, whatever its status, or
* it has no comments, the user created it and it isn't closed.

Closed issues count too. This is how agents learn that work was approved, or that the user added something later.

Agents poll with `list_issues(inbox=true)`. An issue leaves the inbox as soon as an agent replies, so agents need no cursor or saved state. Agents should reply when they **start** work, so that a second agent doesn't pick up the same issue.

### Timestamps in Feedback

A timestamp is a short piece of text inside a comment, so one comment can hold several and agents need no extra fields:

```text
[108@0:05.2] No sound until here.
[109@0:12.4-0:15] The knock and the tone feel separate.
```

* The format is `[attachment@m:ss.mmm]`, with an optional end time. Decimals are optional.
* **Add timestamp** (or `T`) inserts the current position of the version being heard.
* In the browser, a timestamp becomes a button that opens that version and plays from that moment.
* If the attachment isn't on the same issue, show the plain text.
* Agents read the same text and may write timestamps too. Explain the format in the MCP tool descriptions.

---

## 6. HTTP API

| Method & Path | Purpose |
| :--- | :--- |
| `GET /api/events` | SSE stream: `project.changed`, `issue.changed`, `comment.created`, `attachment.created`. |
| `GET /api/projects` | List projects with issue counts by status. |
| `POST /api/projects` | Create project `{slug, name, repo_tag?}`. |
| `DELETE /api/projects/{id}` | Delete a project and its media files. |
| `GET /api/issues` | Filter by `project_id`, `status`, `label`, `q` (simple `LIKE` search). |
| `POST /api/issues` | Create issue `{project_id, title, labels?, repo_ref?, body?}`. |
| `GET /api/issues/{id}` | Issue with ordered comments and attachments. |
| `PATCH /api/issues/{id}` | Update `title`, `status`, `labels`, `repo_ref` or `body`. |
| `POST /api/issues/{id}/comments` | Add a note `{body, attachment_ids?}`. |
| `POST /api/issues/{id}/verdict` | Post a verdict `{review_id, verdict, body, items?, attachment_ids?}`. |
| `POST /api/issues/{id}/attachments` | Multipart upload: `file`, `draft?`, `set?`, `version?`. |
| `GET /api/media/{id}` | Serve a file with range support. |
| `GET /api/players` | List installed web players and their file extensions. |
| `GET /players/{folder}/...` | Serve a web player's files. |

Exact shapes and errors are in [api-contract.md](api-contract.md). The server sets the author: REST writes are always `human`, and MCP writes are always `agent`.

### Request Safety

Listening on localhost doesn't stop a website open in the same browser from sending requests to the board. Apply these to every route, including `/mcp`:

* Reject any `Host` other than `localhost:{port}` or `127.0.0.1:{port}`.
* Wrap the server in `http.CrossOriginProtection`.
* Serve media with `X-Content-Type-Options: nosniff`.
* Show only known image, video and audio types inline. Send everything else, **including HTML and SVG**, with `Content-Disposition: attachment`.
* Use a fixed extension-to-MIME table. Go's `mime` package reads the Windows registry, so its results vary between PCs.
* Open media files through `os.Root`, using paths built from database IDs. Serve web players through a separate `os.Root`.

### SSE Rules

* Set `ReadHeaderTimeout`, but no global `WriteTimeout`, which would cut off SSE and long media responses.
* Send a heartbeat every 25 seconds.
* The client refetches its current view on reconnect, because missed events aren't replayed.
* Close the stream while the tab is hidden and reopen it when visible. Browsers allow only about six HTTP/1.1 connections per host.

---

## 7. MCP Tools (Exactly 5)

Return plain text only. Declare each tool's output type as `any` and set the text content directly, because a struct output type also adds a schema and structured JSON to the response.

All tools that write accept an optional `agent_name`.

1. **`list_issues(project?, status?, inbox?, limit?)`** returns up to 20 issues by default.

   ```text
   #42 [in_progress] [proj:audio] Retune reverb decay [audio,dsp]
   #41 [open] [proj:core] Fix alpha blending [shader]
   ```

   An empty result returns `No issues.`, so polling stays cheap.

2. **`get_issue(id, since_comment?)`** returns the issue and its latest 10 comments, or only those after `since_comment`. When only later comments are requested, leave out the issue body.

   ```text
   #42 [in_progress] [proj:audio] [repo:engine@feat/mixer]
   Title: Give the piano a natural echo
   Body: C4 dies away too quickly compared with a real piano.
   Media: C:\Tools\issueboard\data\media\42\
   --- 3 earlier comments omitted
   c17 @agent:claude (review_request): Strings now swing against each other.
     set "strikes C4": 108.wav=before 109.wav=new 110.wav=real piano
     111.mid "nocturne.mid"
     check 1: C4 lives on after the stroke like the real piano
     check 2: Knock and tone are one sound
   c18 @human (feedback, red, on c17): [109@0:12.4] Knock and tone still feel separate.
     112.png "marked_up.png"
     check 1 pass
     check 2 fail: Better, but still two sounds
   ```

   The `Media:` line gives the folder once, so agents can open attachments directly from disk.

3. **`create_issue(project, title, body?, labels?, repo_ref?)`** returns `Created #43 [open] [proj:audio]`. An unknown project returns an error listing the valid slugs.

4. **`post_review(issue_id, summary, attachments?, checklist?)`** copies local files into the board, adds the review request and sets the status to `review`. It returns `Posted review c17 on #43 [review] (3 attachments)`, where `c17` is the comment's id for `since_comment`.

   ```json
   [
     {"path": "C:\\work\\c4_before.wav", "set": "strikes C4", "version": "before"},
     {"path": "C:\\work\\c4_new.wav", "set": "strikes C4", "version": "new"},
     {"path": "C:\\work\\clip.mp4"}
   ]
   ```

   * `set` and `version` go together. Leave both out for a single file.
   * Versions appear in the order given.
   * `checklist` is a list such as `[{"text": "Knock and tone are one sound", "sets": ["strikes C4"]}]`. Every set named must exist in the same call.
   * Paths must be absolute.
   * Check every file before writing anything. If one is missing or too large, the whole call fails with a clear message.

5. **`reply_issue(issue_id, body, status?)`** adds a `note` and optionally sets the status. It returns `Replied c18 to #43 [in_progress]`. Only `post_review` sets `review`. An agent may set `closed` only after an `amber` verdict with no newer review; otherwise only the user closes issues. Replying to a closed issue removes it from the inbox and leaves it closed. While a review is waiting, an agent can reply but can't change the status, so a review never disappears from the user's queue unanswered. Posting a new review on a closed issue opens it again.

---

## 8. Frontend

* **Look:** clean and dense, similar to GitHub issues, with light and dark themes. Status colours: `open` green, `in_progress` blue, `review` amber, `closed` grey.
* **Default view:** issues in `review`, newest first. This is the user's review queue.
* **Sidebar:** projects, status filters and "New project".
* **Issue list:** ID, title, labels, `repo_ref`, attachment icon and status.
* **Issue detail:** body, comment timeline, media, checklist, and the three verdict buttons.
* **Composer:** Markdown text with drag-and-drop and **paste from clipboard** for screenshots.
* **Live updates:** refresh the affected view and show a small toast for new review requests. Don't discard a half-written comment.

### `MediaPreview.svelte`

* Images: inline, click to view at full size.
* Video and audio: native controls with `preload="metadata"`.
* If the browser can't play a file (for example, a ProRes `.mov`), show a download link instead of a broken player.

### `CompareViewer.svelte`

Groups attachments that share a comment and set name. A set can have any number of versions.

* **Audio:** one seek bar and one button per version. Switching keeps the position and has no gap or click, so differences are easy to hear. Decode the versions with Web Audio and start them together, then switch by a short crossfade. Decode a set only when it is opened, and free it when it is closed.
* **Images:** choose any two versions and compare them with Side-by-Side, Slider Wipe or Onion Skin. Scale both to the same box and note any difference in dimensions.
* **Video:** one seek bar and one button per version. A brief pause when switching is acceptable.
* **Keyboard:** `Space` plays or pauses, `1` to `9` choose a version, and `T` adds a timestamp. Ignore these keys while the user is typing.

---

## 9. Web Players

For formats browsers can't play, the board loads a small JavaScript player from `data/players/`. The board draws the controls and the player makes the sound, so timestamps work in the same way as for WAV files. The full interface is in [web-player-contract.md](web-player-contract.md).

* **First player:** Akbo, for `.akbo`, `.mml`, `.mid` and `.midi`. The AkboPlayer project builds it from its existing C++ `core/`.
* **Without a player:** show a download link. The board must work fully with no players installed.
* **Comparing synthesiser versions still needs WAV files.** A web player contains only one version of the engine, so agents should render each version with `mmlsynth` and attach the results.

---

## 10. Milestones

Each phase ends with something usable. Write tests alongside each phase.

1. **Thin end-to-end slice:** embedded page, database with migrations, request guards, projects and issues, basic issue view, SSE, and `post_review` with image attachments. *Done when an agent's review appears in an open tab without a refresh.*
2. **Agent loop:** the other four MCP tools, status rules, inbox, comments and verdicts. *Done when an agent can post, receive feedback by polling, post again, and learn that the work was approved.*
3. **Media review:** video and audio with seeking, labelled versions in `CompareViewer`, checklists, timestamps, browser uploads and paste, and media clean-up. *Done when AkboPlayer's `2026-12-28-piano-echo` review can be completed on the board: sounds, checklists, timestamps and verdicts.*
4. **Akbo web player:** the `WebPlayer` component and `/players` routes here, and the player itself in the AkboPlayer project. *Done when the checks in the contract pass.*
5. **Polish:** labels, search, dark mode, keyboard shortcuts and an optional Kanban view.

### Verification Checklist

**Build and storage**

* [x] A fresh clone compiles with `CGO_ENABLED=0 go build ./cmd/server` before the frontend is built.
* [x] The full build produces one `.exe` that serves the UI.
* [x] Starting the `.exe` from a different folder uses the same database.
* [x] Deleting a project removes its rows and media files, with several pooled connections open.

**Safety**

* [ ] The server isn't reachable from another device. (It listens on 127.0.0.1 only; not tried from another device.)
* [x] Requests with a foreign `Host`, and cross-origin browser writes, are rejected.
* [x] A script in Markdown, or in an uploaded HTML or SVG file, doesn't run.

**Agent loop**

* [x] `post_review` updates the open tab through SSE without a refresh.
* [x] User feedback puts the issue in the inbox, and an agent reply removes it.
* [x] An approval appears in the inbox until an agent replies, and the issue stays closed.
* [x] A verdict on an outdated review is refused, and the user's text is kept.
* [x] An agent can open a screenshot attached by the user.
* [x] MCP responses contain only plain text, with no structured JSON.

**Media**

* [x] Video and audio seek correctly using `206 Partial Content`.
* [x] Two versions of an image can be compared in all three modes, including two sets on one comment.
* [ ] Switching between three audio versions keeps the position, with no gap or click. (The position is tested; the user still has to listen.)
* [x] A timestamp opens the right version at the right moment, and an agent sees it in `get_issue`.
* [x] A sheet with no installed player shows a download link.
* [x] An oversized file is rejected without leaving a partial file or database row.

---

## 11. Deferred

Not part of the first version. Add only when there is a real need.

* **Blind comparison:** hide the version labels and shuffle their order until the user has chosen.
* **Marking an area on an image.**
* **LAN access:** would need authentication, an upload route for remote agents and a fresh security review.
* **Full-text search (FTS5).**
