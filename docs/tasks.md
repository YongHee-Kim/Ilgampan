# Features & Tasks

The orchestrator (the main Claude session) owns this file and the other documents. Subagents build, test and report back. The orchestrator checks each result before marking it done.

**Status:** `ready` · `running` · `done` · `waiting` (needs an earlier task) · `blocked` (needs the user) · `later` (postponed by the user)

## Overview

| Task | Feature | What | Effort | Needs | Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| T01 | F1 Backend | Database, migrations and queries | high | | done |
| T02 | F1 Backend | Board rules: status, verdicts, inbox, attachments | high | T01 | done |
| T03 | F1 Backend | Server, request guards, SSE and embedded UI | high | | done |
| T04 | F1 Backend | REST handlers, uploads and media serving | high | T02, T03 | done |
| T05 | F2 Agents | MCP server with 5 tools | medium | T02, T03 | done |
| T06 | F3 Frontend | Project setup, types, API client, mock server, app shell | medium | | done |
| T07 | F3 Frontend | Sidebar, issue list, issue detail, composer | medium | T06 | done |
| T08 | F3 Frontend | Safe Markdown and timestamps | medium | T06 | done |
| T09 | F4 Media review | Media preview and `CompareViewer` | high | T06 | done |
| T10 | F4 Media review | Checklist and verdict panel | medium | T07, T09 | running |
| T11 | F5 Web players | Player loading and `WebPlayer`, tested with a dummy player | medium | T13 | later |
| T12 | F5 Web players | Akbo browser build, in the AkboPlayer project | high | T13, Emscripten | later |
| T13 | F6 Release | End-to-end and safety tests of the real program | high | T04, T05, T10 | waiting |
| T14 | F6 Release | Search, keyboard help and visual polish | low | T13 | waiting |
| T15 | F6 Release | Move AkboPlayer's reviews to the board | medium | T13 | blocked |

T12 waits until the board is stable; the user decided this on 29/12/2026. T11 waits with it, because nothing else needs it. Until then, agents attach WAV files rendered by `mmlsynth`.

T15 changes AkboPlayer's own rules and tools, so it starts only after the user has used the board and agrees.

### Why These Effort Levels

* **High:** mistakes are hard to see or costly: data rules, request safety, audio timing and final testing.
* **Medium:** well-defined work with a clear contract.
* **Low:** small changes that are easy to check.

## Notes for Later Tasks

* **T10:** keep unposted comments as well as verdicts. Today, going to another page loses a half-written comment. Save the details of uploaded drafts with the text, and cope with drafts that have expired.
* **T11:** remove the `GET /api/players` stub in `internal/api/routes.go` when adding the real route.
* **T13:** connect a real agent client, and stop the program with Ctrl+C in a real console. Try timestamps with real sound, a real oversized file, and a pass using only the keyboard.
* **T14:** in the issue list, hide the last verdict while a newer review is waiting. "Changes requested" beside "In review" is confusing.

## File Ownership

Each task changes only its own files, so tasks can run at the same time. If a task needs a change elsewhere, it reports that instead of making it.

| Task | Files |
| :--- | :--- |
| T01 | `go.mod`, `go.sum`, `internal/db/` |
| T02 | `internal/board/` |
| T03 | `cmd/server/`, `web/embed.go`, `internal/events/`, `internal/api/{server,guard,sse}*.go` |
| T04 | Other files in `internal/api/`, and the wiring in `cmd/server/main.go` |
| T05 | `internal/mcp/`, `go.mod`, `go.sum` |
| T06 | `.gitignore`, everything in `web/` except `embed.go` |
| T07 | `web/src/App.svelte`, `web/src/components/{Sidebar,IssueList,IssueDetail,CommentComposer}*` |
| T08 | `web/src/lib/{markdown,timestamps}*`, `web/src/components/MarkdownView*` |
| T09 | `web/src/lib/playback*`, `web/src/lib/audio/`, `web/src/components/{Attachments,MediaPreview,CompareViewer,ImageCompare}*` |
| T10 | `web/src/components/{ReviewPanel,Checklist}*`, `web/src/lib/drafts*` |
| T11 | `internal/api/players*`, `web/src/components/WebPlayer*`, `web/src/lib/players*` |

## Rules for Every Task

* Follow the [plan](development-plan-local-ai-issue-board.md) and the [API contract](api-contract.md). Report gaps rather than guessing.
* Write tests with the code. Report the commands you ran and their real results.
* Use only the dependencies named in the plan or the task.
* Don't commit, push, install system software or change other repositories.
* Never write to `E:\Depot\AkboPlayer`. Reading it is fine.
