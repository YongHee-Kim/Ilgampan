# Using the Review Board

## Build It

Needs Go and Node. In PowerShell, from the repository folder:

```powershell
npm --prefix web ci
npm --prefix web run build
& "C:\Program Files\Go\bin\go.exe" build -o board.exe ./cmd/server
```

Run the last two lines again after any change to the code. Stop the board first, because Windows can't replace a running program.

## Start and Stop It

```powershell
.\board.exe
```

Open <http://127.0.0.1:8080>. Press Ctrl+C in the terminal to stop the board. Only this PC can reach it. Always use the same address: unposted answers written at `localhost:8080` don't appear at `127.0.0.1:8080`.

| Option | Default | Meaning |
| :--- | :--- | :--- |
| `--port` | 8080 | Port on 127.0.0.1 |
| `--data` | `data` beside the program | Full path of the folder for the database and media |
| `--max-upload-mb` | 100 | Largest size of one file |

## Connect Agents

First create a project on the page: agents can't create projects. In prompts, use its short name (slug), such as `akbo`.

Then add the board to each agent as an HTTP MCP server, with the address `http://127.0.0.1:8080/mcp`. In Claude Code, this makes it available in all your projects:

```powershell
claude mcp add --transport http --scope user board http://127.0.0.1:8080/mcp
```

The board must be running when an agent uses it. Agents already know how to use the board from its own instructions, so short prompts are enough:

* **Post work:** "Post this for review on the board, in project akbo. Put the old and new sounds in one set, and add a checklist."
* **Pick up feedback:** "Check the board's inbox and work on what you find."

## Manage Projects & Issues

* **Project settings:** open a project and click **Settings** in the header or sidebar to rename it, set its repository link (web URLs appear as a link above the issue list), manage its labels (name, colour, description, and usage count), or delete it under **Danger zone**.
* **Labels:** every project starts with GitHub's ten default labels. Labels are picked with a searchable picker and shown with readable colours in light and dark mode.
* **Issue list:** use **Open** and **Closed** tabs with counts, plus menus for status, assignee (**User**, **GPT**, or **Unassigned**), label, and sorting. Filters stay in the URL so links and Back work.
* **New issue:** click **New issue** to open the full page with a Markdown editor, **Write**/**Preview** tabs, formatting toolbar, inline picture paste/drop, file attachments, assignee (defaults to **GPT**), label picker, and a saved draft.
* **Issue page:** assignee, labels, status, project, branch, **Mentioned in** links, and **Delete issue** sit in the right side column (below the title on narrow screens). The description uses the same box as comments and supports ticking task-list checkboxes directly.
* **Comments & history:** **Close issue** / **Reopen** sits beside **Comment** and posts any written text first. Your own non-verdict comments can be edited (marked *edited*). Every comment has **Copy link** and **Quote reply**. Changes to status, title, assignee, and labels appear as compact lines in the timeline.
* **Issue references:** issues are numbered separately in each project (`1, 2, 3, ...`, never reused). Type `#` in any editor for issue suggestions. Hovering or focusing `#42` shows a preview card for issue 42 in the same project; a reference alone in a list item expands to show its status and title.

## Review

1. Open an issue under **To review**.
2. Play a set and switch versions with the number keys. The position stays the same.
3. Press `T` to add the current time to your comment.
4. Mark the checks as Pass or Fail, with a note if needed.
5. Choose a verdict, then press **Post review**. Nothing is sent before that, and your unposted answer is kept in this browser. Unposted **files** are deleted when the board starts, if they are more than 24 hours old.

| Verdict | What happens |
| :--- | :--- |
| Approve | The issue closes |
| Approve with follow-ups | The agent creates new issues, then closes this one |
| Request changes | The agent works on it again |

Press `?` on the page for all keyboard shortcuts.

## Back It Up

Stop the board, then copy the whole data folder. The database and the media belong together. Git ignores the default data folder, so committing the repository doesn't back it up.

A new version of the board may need to change the database. It then saves a copy beside it first, such as `board.db.v1-2026-12-30-212818.backup`, and never deletes these copies. To go back to one: stop the board, move `board.db`, `board.db-wal` and `board.db-shm` out of the data folder, copy the backup to `board.db`, and start the older version of the program.
