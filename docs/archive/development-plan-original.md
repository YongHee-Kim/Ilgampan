# Development Plan: Minimal Local AI Issue & Review Board

> **Goal:** Build a bloat-free, single-binary, GitHub-style project and issue board for managing multiple projects and communicating with AI/GPT development agents locally or over a LAN. Optimized for **minimal memory footprint**, **minimal agent token usage**, and **rich local media previews** (video, audio, image diffs, and custom `.exe` players).

---

## 1. Tech Stack & Constraints (Mandatory)

| Layer | Choice | Constraints / Notes |
| :--- | :--- | :--- |
| **Backend** | Go (`net/http` stdlib) | Single static binary compiling cleanly on Windows (and Linux/macOS). No heavy web frameworks (optional `chi` router only if needed; prefer Go 1.22+ `net/http` routing patterns). Embed built frontend via `//go:embed`. |
| **Database** | `modernc.org/sqlite` | **Pure Go** (no CGO required). Configure `journal_mode=WAL`, `synchronous=NORMAL`, `busy_timeout=5000`, `foreign_keys=ON`. Enable `FTS5` if full-text search is added. |
| **Media Streaming** | `http.ServeContent` | Native HTTP `206 Partial Content` range requests so local videos/audio seek and scrub instantly over LAN. |
| **Custom Players** | `handlers.json` + `os/exec` | Support both `launch` (native `.exe` on host) and `transcode_stdout` (piping decoded audio/video to browser). |
| **Live Updates** | Server-Sent Events (SSE) | Lightweight push channel (`/api/events`) for real-time review requests, status changes, and comments. |
| **Agent Interface** | Official Go MCP SDK (`github.com/modelcontextprotocol/go-sdk/mcp`) + terse REST | Expose minimal tools returning **compact plain-text/Markdown** instead of verbose JSON to minimize token usage. Support both STDIO and Streamable HTTP. |
| **Frontend UI** | **Svelte 5** (Vite SPA) + **Tailwind CSS** | **Strictly use Svelte 5 runes** (`$state`, `$derived`, `$effect`, `$props`). Do **NOT** use legacy Svelte 4 `let`/`$:` reactivity syntax. Build to `web/dist` and embed into the Go binary. |

### Non-Goals (Do NOT Build)

* No user accounts, auth, OAuth, or RBAC (local/LAN single-user tool).
* No Git server integration, cloning, webhooks, or PR syncing (only optional free-text `repo_tag` / `repo_ref` labels).
* No cloud storage drivers (S3, GCS, etc.)—strictly local disk under `./data/media/`.
* No heavy UI component libraries that bloat the bundle; use clean Tailwind utility styles inspired by GitHub's issue/project density.

---

## 2. Repository Structure

```text
issueboard/
├── cmd/
│   └── server/
│       └── main.go            # Entry point, CLI flags, HTTP server, embedded UI
├── internal/
│   ├── db/
│   │   └── db.go              # modernc.org/sqlite init, WAL pragmas, migrations, CRUD
│   ├── api/
│   │   ├── api.go             # Thin REST handlers for UI & scripts
│   │   ├── media.go           # Multipart uploads, http.ServeContent streaming
│   │   └── sse.go             # Server-Sent Events hub & broadcast helpers
│   ├── handlers/
│   │   └── registry.go        # handlers.json loader + safe os/exec runner (.exe support)
│   └── mcp/
│       └── server.go          # Go MCP SDK server (5 terse tools returning Markdown)
├── web/                       # Svelte 5 + Vite + Tailwind CSS SPA
│   ├── package.json
│   ├── vite.config.ts
│   ├── index.html
│   └── src/
│       ├── main.ts
│       ├── app.css
│       ├── App.svelte
│       ├── lib/
│       │   ├── api.ts         # Fetch wrapper + SSE subscriber
│       │   └── types.ts       # Shared TypeScript interfaces
│       └── components/
│           ├── Sidebar.svelte        # Project switcher & status filters
│           ├── IssueList.svelte      # GitHub-style dense issue list / board toggle
│           ├── IssueDetail.svelte    # Issue body, status, repo tag, comment timeline
│           ├── CommentComposer.svelte# Reply / feedback form + drag-and-drop media
│           ├── MediaPreview.svelte   # Video, audio, custom .exe trigger
│           └── ImageDiffViewer.svelte# Side-by-side, Slider Wipe, Onion Skin modes
├── data/                      # Runtime directory (gitignored)
│   ├── app.db
│   └── media/
│       └── {issue_id}/        # Stored attachments
├── handlers.json              # Optional custom .exe handler definitions
└── go.mod
```

---

## 3. Database Schema (SQLite)

Keep the schema minimal (4 core tables). Use `INTEGER PRIMARY KEY AUTOINCREMENT` and ISO-8601 UTC timestamps (`TEXT`).

```sql
CREATE TABLE IF NOT EXISTS projects (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    repo_tag    TEXT NOT NULL DEFAULT '', -- Optional label e.g. "my-game/core"
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS issues (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    status      TEXT NOT NULL DEFAULT 'open'
                CHECK (status IN ('open', 'in_progress', 'review', 'closed')),
    labels      TEXT NOT NULL DEFAULT '', -- Comma-separated terse tags e.g. "audio,bug"
    repo_ref    TEXT NOT NULL DEFAULT '', -- Optional branch/commit tag e.g. "feat/mixer"
    body        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS comments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    kind        TEXT NOT NULL DEFAULT 'note'
                CHECK (kind IN ('note', 'review_request', 'feedback')),
    body        TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS attachments (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    comment_id  INTEGER REFERENCES comments(id) ON DELETE SET NULL,
    role        TEXT NOT NULL DEFAULT 'media'
                CHECK (role IN ('media', 'diff_before', 'diff_after')),
    filename    TEXT NOT NULL,            -- Original sanitized filename
    rel_path    TEXT NOT NULL,            -- Relative to data/media/
    mime_type   TEXT NOT NULL DEFAULT 'application/octet-stream',
    ext         TEXT NOT NULL,            -- Lowercase extension including dot e.g. ".mp4"
    size_bytes  INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_issues_project_status ON issues(project_id, status);
CREATE INDEX IF NOT EXISTS idx_comments_issue ON comments(issue_id);
CREATE INDEX IF NOT EXISTS idx_attachments_issue ON attachments(issue_id);
```

---

## 4. Custom `.exe` Handler Registry (`handlers.json`)

The backend loads `handlers.json` at startup (optional; gracefully ignored if missing). It supports two execution modes for custom file extensions (e.g. proprietary audio formats):

```json
{
  ".myaudio": {
    "mode": "launch",
    "cmd": "C:\\tools\\custom_player.exe",
    "args": ["{{file}}"]
  },
  ".myaudio_stream": {
    "mode": "transcode_stdout",
    "cmd": "C:\\tools\\custom_decoder.exe",
    "args": ["--to-wav", "--stdout", "{{file}}"],
    "content_type": "audio/wav"
  }
}
```

### Security & Reliability Rules for `handlers.registry`

* Never pass strings through a shell (`cmd.exe /c` or `sh -c`). Always invoke `exec.Command(cmd, expandedArgs...)` directly.
* Replace only `{{file}}` with the verified absolute path inside `data/media/` (check `filepath.Clean` + prefix validation to prevent path traversal).
* **`launch` mode:** Starts the process detached (`cmd.Start()` + background `cmd.Wait()` goroutine so zombies are reaped). Returns HTTP `200 {"launched": true}`.
* **`transcode_stdout` mode:** Uses `exec.CommandContext(r.Context(), ...)` so killing the browser tab aborts the decoder process immediately. Streams `Stdout` directly to `http.ResponseWriter` with the configured `Content-Type`.

---

## 5. HTTP API Contract

### Core Endpoints

| Method & Path | Purpose |
| :--- | :--- |
| `GET /api/events` | SSE stream pushing JSON events: `issue.created`, `issue.updated`, `comment.created`, `attachment.created`. |
| `GET /api/projects` | List all projects with issue counts by status. |
| `POST /api/projects` | Create project `{slug, name, repo_tag?}`. |
| `DELETE /api/projects/{id}` | Delete project (cascades). |
| `GET /api/issues` | Query params: `project_id`, `status`, `label`, `q`. Returns compact issue list. |
| `POST /api/issues` | Create issue `{project_id, title, status?, labels?, repo_ref?, body?}`. |
| `GET /api/issues/{id}` | Issue detail with ordered `comments[]` and `attachments[]` (plus handler capability flags per attachment). |
| `PATCH /api/issues/{id}` | Update `title`, `status`, `labels`, `repo_ref`, or `body`. |
| `POST /api/issues/{id}/comments` | Add comment `{author, kind, body}`. |
| `POST /api/issues/{id}/attachments` | Multipart upload (`file`, optional `comment_id`, optional `role`: `media` \| `diff_before` \| `diff_after`). |
| `GET /api/media/{id}` | Serves file via `http.ServeContent` (supports HTTP `206` range requests for video/audio scrubbing). |
| `GET /api/media/{id}/stream` | Runs `transcode_stdout` handler for the attachment extension and pipes output to browser. |
| `POST /api/media/{id}/open` | Runs `launch` handler for the attachment extension on the host machine. |
| `GET /api/handlers` | Returns configured extensions and their modes so the UI knows when to show "Play with Custom App" or inline stream controls. |

---

## 6. Low-Token MCP Server Design

Mount the MCP server in **two modes** controlled by CLI flag:

* `--mcp-stdio`: Runs MCP over stdin/stdout (for local desktop agents).
* `--mcp-http` (default enabled at `/mcp`): Streamable HTTP endpoint on the same server port (for LAN agents).

### Tools (Exactly 5)

All tools return **terse, structured plain-text/Markdown**—never raw JSON dumps.

1. **`list_issues(project?, status?, limit?)`** Output format:

   ```text
   #42 [review] [proj:audio] retune reverb decay [audio,dsp]
   #41 [in_progress] [proj:core] fix alpha blending [shader]
   ```
2. **`get_issue(id, include_comments?)`** Output format:

   ```text
   #42 [review] [proj:audio] [repo:engine@feat/mixer]
   Title: Retune reverb decay on preset 3
   Body: Tail sounds muddy around 200Hz.
   ---
   @agent (review_request): Updated envelope curve.
     [att:108] after_clip.myaudio (custom:launch)
     [att:109] spec_before.png (diff_before) | [att:110] spec_after.png (diff_after)
   @human (feedback): Still muddy at 200Hz, trim decay by 15%.
   ```
3. **`create_issue(project_slug, title, body?, labels?, repo_ref?)`** Returns: `Created #43 [open] [proj:audio]`
4. **`post_review(issue_id, summary, attachment_paths?)`** Sets issue status to `review`, adds an `@agent (review_request)` comment, attaches any provided local file paths (copies or registers them in `data/media/{issue_id}/`), and broadcasts SSE so the user's browser tab updates live. Returns: `Posted review on #43 [status:review] (2 attachments)`
5. **`reply_issue(issue_id, body, status?, author?)`** Appends comment (defaults `author=agent`, `kind=note`) and optionally updates status. Returns: `Replied to #43 [status:in_progress]`

---

## 7. Svelte 5 Frontend Specification

* **Aesthetic:** Clean, dense, GitHub-issue-inspired UI (dark/light neutral palette, clear status badges: `open` green, `in_progress` blue, `review` amber/purple, `closed` gray).
* **Layout:**
  * **Left Sidebar:** Project list (`All Projects`, plus individual projects with `repo_tag` badge), quick status filters, "+ New Project" modal.
  * **Main Pane (List View / Board Toggle):** Dense issue rows showing `#ID`, title, labels, `repo_ref`, attachment icons, and status. Optional compact Kanban view grouped by the 4 statuses.
  * **Issue Detail View:** Header with inline status selector, `repo_ref` badge, Markdown-rendered body, chronological comment timeline highlighting **`review_request`** cards with amber/purple borders and **`feedback`** cards cleanly styled.
* **Rich Media Components:**
  * **`MediaPreview.svelte`:**
    * Video (`.mp4`, `.webm`, `.mov`): native `<video controls preload="metadata">` pointing to `/api/media/{id}`.
    * Audio (`.wav`, `.mp3`, `.ogg`, `.flac`): native `<audio controls preload="metadata">`.
    * Custom extensions (matched via `/api/handlers`):
      * If `launch` mode: shows a prominent **"Open in Custom Player"** button calling `POST /api/media/{id}/open`.
      * If `transcode_stdout` mode: renders native `<audio>`/`<video>` pointing to `/api/media/{id}/stream`.
  * **`ImageDiffViewer.svelte`:**
    * Automatically pairs `diff_before` and `diff_after` attachments on the same comment/issue.
    * Provides 3 instant toggle modes using Svelte 5 `$state`:
      1. **Side-by-Side**
      2. **Slider Wipe** (draggable vertical divider clipping the `after` image)
      3. **Onion Skin** (range slider controlling opacity of `after` overlaid on `before`)
* **Live Updates:** Connect to `/api/events` on app mount using `EventSource`. Automatically refresh the active list/issue when relevant events arrive (with a subtle "New review request" toast).

---

## 8. Implementation Milestones (Build Order)

1. **Phase 1 — Backend Core:** Initialize `go.mod`, implement `internal/db/db.go` (`modernc.org/sqlite` + WAL + schema), and `cmd/server/main.go` serving health check and project/issue REST CRUD.
2. **Phase 2 — Media, SSE & `.exe` Registry:** Add `internal/api/media.go` (`http.ServeContent` + multipart uploads), `internal/api/sse.go`, and `internal/handlers/registry.go` (`handlers.json` with `launch` & `transcode_stdout`).
3. **Phase 3 — MCP Server:** Implement `internal/mcp/server.go` using `github.com/modelcontextprotocol/go-sdk/mcp` with the 5 low-token tools returning compact Markdown. Wire both `--mcp-stdio` and `/mcp` HTTP modes.
4. **Phase 4 — Svelte 5 UI:** Scaffold `web/` with Vite + Svelte 5 + Tailwind CSS. Build Sidebar, IssueList, IssueDetail, CommentComposer (drag-and-drop), MediaPreview, and ImageDiffViewer using strictly Svelte 5 runes.
5. **Phase 5 — Embed & Polish:** Add `//go:embed all:web/dist` into `main.go` with SPA fallback routing, verify single-binary compilation (`go build ./cmd/server`), and test LAN binding (`--addr 0.0.0.0:8080`).

---

## 9. Verification Checklist

* \[ \] `go build ./cmd/server` produces a single executable with zero CGO errors on Windows.
* \[ \] Starting the binary creates `./data/app.db` and `./data/media/` automatically.
* \[ \] Video/audio files seek cleanly in the browser (verify HTTP `206 Partial Content` in DevTools).
* \[ \] Uploading a `diff_before` and `diff_after` image pair triggers the 3-mode `ImageDiffViewer`.
* \[ \] Clicking a custom `.exe` attachment triggers `handlers.json` cleanly without spawning a shell.
* \[ \] Calling `post_review` via MCP updates the open browser tab immediately via SSE with zero manual refresh.
* \[ \] MCP responses contain zero unnecessary JSON boilerplate.