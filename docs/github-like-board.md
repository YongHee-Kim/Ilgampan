# Plan: a More GitHub-Like Board

The design for issues #6 to #21 on the board, agreed in #2 on 30/12/2026. The issues say what the user gets; this file says how the parts fit together. Where it differs from [api-contract.md](api-contract.md), this file is newer. Each finished step is moved into the contract.

## Decisions

* **An assignee is User, GPT or nobody.** The API calls them `human`, `agent` and `""`. The page shows "User" and "GPT". A name column is kept for later, always empty for now.
* **Issues that the user creates are assigned to GPT by default.** The user can change that in the form.
* **Labels belong to a project.** Issues can only use labels from their own project.
* **A project's slug can't be changed,** because agents' prompts use it.
* **Only the user** deletes issues, manages labels and projects, and edits their own comments. Agents can set labels and the assignee.
* **Tabs and sorting in the issue list are done by the page.** It already loads all issues in a few milliseconds.

## Database: Migration 2

```sql
CREATE TABLE labels (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    project_id  INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,             -- Trimmed, lowercase
    colour      TEXT NOT NULL,             -- "#d73a4a"
    description TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    UNIQUE (project_id, name)
);

-- issue_labels is rebuilt as (issue_id, label_id), and every existing label is kept.

ALTER TABLE issues ADD COLUMN assignee TEXT NOT NULL DEFAULT ''
    CHECK (assignee IN ('', 'human', 'agent'));
ALTER TABLE issues ADD COLUMN assignee_name TEXT NOT NULL DEFAULT '';
ALTER TABLE issues ADD COLUMN handed_over INTEGER NOT NULL DEFAULT 0; -- See "Agent Inbox"

ALTER TABLE comments ADD COLUMN edited_at TEXT NOT NULL DEFAULT '';

CREATE TABLE issue_events (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    issue_id    INTEGER NOT NULL REFERENCES issues(id) ON DELETE CASCADE,
    author      TEXT NOT NULL CHECK (author IN ('human', 'agent')),
    agent_name  TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL CHECK (kind IN ('status', 'title', 'assignee', 'label_added', 'label_removed')),
    old         TEXT NOT NULL DEFAULT '',
    new         TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL
);
CREATE INDEX idx_issue_events_issue ON issue_events(issue_id, id);
```

* Every project, old or new, gets GitHub's ten default labels: accessibility, bug, documentation, duplicate, enhancement, good first issue, help wanted, invalid, question and wontfix, with GitHub's descriptions and colours.
* A label that is already in use and isn't a default gets a neutral grey and no description.
* Existing issues have no assignee.
* A status change caused by a comment, review or verdict is an event too.

## Agent Inbox

An issue is waiting on an agent if one of these is true:

1. Its latest comment is a verdict by the user, whoever is assigned and whatever its status.
2. It isn't assigned to User, and its latest comment is by the user, or it has no comments, the user created it and it isn't closed. This is the rule from before.
3. The user handed it over (`handed_over = 1`) and it isn't closed.

`handed_over` is set when the user changes the assignee of an existing issue to GPT, and cleared by any comment or review from an agent, or by another assignee. This lets the user hand over an issue that an agent wrote.

## REST

```ts
interface Label { id: number; project_id: number; name: string; colour: string; description: string; issue_count: number }
interface IssueLabel { name: string; colour: string; description: string }

interface IssueSummary { /* as before, and: */ labels: IssueLabel[]; assignee: "" | "human" | "agent" }
interface IssueDetail  { /* as before, and: */ events: IssueEvent[]; mentioned_in: IssueRef[] }
interface Comment      { /* as before, and: */ edited_at: string }   // "" = never

interface IssueEvent {
  id: number; author: Author; agent_name: string; created_at: string;
  kind: "status" | "title" | "assignee" | "label_added" | "label_removed";
  old: string; new: string;               // For labels, the name is in "new" or "old"
}
interface IssueRef {
  id: number; title: string; status: Status; project_slug: string;
  labels: IssueLabel[]; author: Author; agent_name: string; created_at: string;
  excerpt: string;                        // Start of the description as plain text, up to 160 characters
}
```

| Request | Body or query | Returns |
| :--- | :--- | :--- |
| `PATCH /api/projects/{id}` | Any of `{name, repo_tag}` | `Project` |
| `GET /api/projects/{id}/labels` | | `Label[]`, by name |
| `POST /api/projects/{id}/labels` | `{name, colour, description?}` | `Label`. 409 if the name exists |
| `PATCH /api/labels/{id}` | Any of `{name, colour, description}` | `Label`. Renaming changes it on every issue |
| `DELETE /api/labels/{id}` | | 204. Removes it from its issues |
| `POST /api/issues` | As before, and `assignee?` (default `agent`) | `IssueDetail` |
| `POST /api/issues` as a form | `issue` (the JSON above), then any number of `file` | `IssueDetail`. See below |
| `PATCH /api/issues/{id}` | As before, and `assignee`, `attachment_ids`, `expected_body` | `IssueDetail` |
| `DELETE /api/issues/{id}` | | 204. Its files are removed from the disk |
| `PATCH /api/comments/{id}` | `{body, attachment_ids?}` | `Comment`. 400 for an agent's comment or a verdict |
| `GET /api/refs` | `ids=1,2,3` (up to 100), or `q` and `project_id?` | `IssueRef[]` |

* **Labels are sent as names:** `labels: ["bug", "ui"]`. An unknown name is a 400 that lists the project's labels.
* **A colour** is `#` and six hexadecimal digits, stored in lowercase.
* **A new issue with files is one request,** so an agent never sees it half finished. In the text, `upload:1` stands for the first file, as in `![shot](upload:1)`. The server replaces it with that file's address. If anything fails, nothing is created.
* **`expected_body`:** 409 if the description has changed since the page read it. Ticking a task list uses this.
* **`attachment_ids`** claims drafts on the same issue, as for comments.
* **`refs?ids`** leaves out issues that don't exist. **`refs?q`** returns up to 8: numbers that start with `q`, then titles that contain it, with `project_id` first.
* **`mentioned_in`** lists issues whose description or comments mention this one as `#42`, by the same rule that the page uses for links. Code doesn't count.
* **SSE:** `issue.deleted` is new, with the same data as `issue.changed`. Changed labels send `project.changed`.

## Agents (MCP)

* `list_issues` and `get_issue` show `→user` or `→agent` after the status if someone is assigned.
* `list_issues(assignee?)` filters by `user` or `agent`.
* `create_issue(assignee?)`: nobody by default.
* `reply_issue(labels?, assignee?)`: `labels` replaces the whole list.
* An unknown label returns an error that lists the project's labels, so agents don't pay for that list in advance.
* `get_issue` marks edited comments. With `since_comment`, it also names older comments that were edited after that one was posted.
* History isn't shown to agents.

## Page

* **Pictures in the text:** a picture that the text shows isn't listed again below it.
* **References:** `#1` keeps its text and shows a card on pointer or focus. Alone in a list item, it shows the title and status.
* **Labels** show their own colour, adjusted so that the text is readable in light and dark.

## Order of Work

| Wave | Work | Issues |
| :--- | :--- | :--- |
| 1 | Safe upgrades, quick restart, small fixes | #4 #5 #6 #19 #20 #22 #23 #26 |
| 2 | Database, rules, REST and MCP | #7 #8, and the server side of #9 to #18 |
| 2 | Text editor with preview and toolbar | #13 |
| 3 | Issue page, comments, history | #8 #10 #11 #12 #16 #18 |
| 3 | Labels, project settings, issue list | #7 #9 #17 |
| 3 | References, new issue page | #14 #15 |
| 4 | Standalone app | #21 |
