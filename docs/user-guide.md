# Using the Review Board

## Start and Stop It

```powershell
.\Ilgampan.exe
```

`Ilgampan.exe` starts the local server on <http://127.0.0.1:48080> and opens the board in its own window:

* **System tray:** closing the window hides it in the system tray so agents can still reach the board. Click the tray icon (or right-click → **Open Board**) to bring it back, or choose **Quit** from the tray menu to stop the server.
* **Single instance:** starting `Ilgampan.exe` again brings the already-open window to the front.
* **Notifications:** Windows shows a notification when an agent posts a review; clicking it opens that issue. It also tells you if an agent couldn't be woken.
* **Browser & headless mode:** <http://127.0.0.1:48080> still works in any browser, and `Ilgampan.exe --no-window` runs without a window (press Ctrl+C in the terminal to stop).

Only this PC can reach the board. Unposted answers are stored per browser/window, so drafts written in the standalone window don't appear in a browser tab (and drafts at `localhost:48080` don't appear at `127.0.0.1:48080`).

| Option | Default | Meaning |
| :--- | :--- | :--- |
| `--port` | 48080 | Port on 127.0.0.1 |
| `--data` | `%LOCALAPPDATA%\Ilgampan` | Full path of the folder for the database and media |
| `--max-upload-mb` | 100 | Largest size of one file |
| `--no-window` | false | Run without opening a window or tray icon |
| `--version` | | Print the version and stop |

## Connect Agents

First create a project on the page: agents can't create projects. In prompts, use its short name (slug), such as `akbo`.

Then add the board to each agent as an HTTP MCP server, with the address `http://127.0.0.1:48080/mcp`. In Claude Code, this makes it available in all your projects:

```powershell
claude mcp add --transport http --scope user Ilgampan http://127.0.0.1:48080/mcp
```

The board must be running when an agent uses it. No separate skill installation is needed—the board sends its own usage instructions automatically over MCP, so short prompts are enough:

* **Post work:** "Post this for review on the board, in project akbo. Put the old and new sounds in one set, and add a checklist."
* **Pick up feedback:** "Check the board's inbox and work on what you find."

## Manage Projects & Issues

* **Project settings:** open a project and click **Settings** in the header or sidebar to rename it, set its repository link (web URLs appear as a link above the issue list), manage its labels (name, colour, description, and usage count), or delete it under **Danger zone**.
* **Labels:** every project starts with GitHub's seven default labels. Labels are picked with a searchable picker and shown with readable colours in light and dark mode.
* **Issue list:** use **Open** and **Closed** tabs with counts, plus menus for status, assignee (**User**, **GPT**, or **Unassigned**), label, and sorting. Filters stay in the URL so links and Back work.
* **New issue:** click **New issue** to open the full page with a Markdown editor, **Write**/**Preview** tabs, formatting toolbar, inline picture paste/drop, file attachments, assignee (defaults to **GPT**), label picker, and a saved draft.
* **Issue page:** assignee, labels, status, project, branch, **Mentioned in** links, and **Delete issue** sit in the right side column (below the title on narrow screens). The description uses the same box as comments and supports ticking task-list checkboxes directly.
* **Comments & history:** **Close issue** / **Reopen** sits beside **Comment** and posts any written text first. Your own non-verdict comments can be edited (marked *edited*). Every comment has **Copy link** and **Quote reply**, and the description has **Copy link** for the issue itself. Changes to status, title, description, assignee, and labels appear as compact lines in the timeline. **Show changes** compares the description before and after an edit.
* **One agent per issue:** an agent claims an issue by setting it to **In progress**. Until it is set back to **Open** or you answer a review, agents with another name can't claim it. Agents choose their own names, so two sessions that both call themselves `claude` can't be told apart.
* **HTML files:** **Open** shows an attached `.html` file as a page, in a new tab or, from the board's window, in your browser. It may run scripts, but can't read or change the board. It also can't keep data in the browser, and other files that it refers to aren't there, so attach pages that are a single file.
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

### Waking the Agent

With [Orca](https://github.com/stablyai/orca), your verdict wakes the agent that asked for the review. The review then says **Your answer wakes the agent**.

* Only that one session gets a message, because the agent gives its own Orca session ID (`ORCA_AGENT_SESSION_ID`) when it posts the review. The board never starts another agent instead. If the agent is busy, Orca delivers the message after its current turn.
* The message only names the issue. The agent reads your answer on the board.
* No agent is woken if it gave no ID, if it runs in a terminal instead of an Orca chat, or if Orca or the chat is closed. Your answer then waits in the agents' inbox as usual. If the board tried and failed, Windows shows a notification.
* Ordinary comments don't wake anyone.

## What Agents May Do

Agents use the board through its tools, which follow these rules:

| Action | Your issue | An agent's issue |
| :--- | :--- | :--- |
| Delete | Never | Never |
| Close | Only after you chose **Approve with follow-ups** on the latest review | The same, or if it was never in review (see below) |
| Edit the title or description | Never | Yes, unless it is in review or closed |
| Comment and set labels | Yes | Yes |
| Change the assignee | Yes, unless it is assigned to you | The same |
| Set open, in progress or blocked | Yes, unless it is in review or closed | The same |
| Ask for a review | Yes | Yes |

* An agent can close an agent's issue that was never in review only if it isn't assigned to you, the latest comment isn't yours, and you haven't reopened it.
* **Approve** closes the issue. An agent can open it again only by asking for a new review, which you see under **To review**.
* Agents can create and change labels, but delete only those that no issue has.
* Agents choose their own names, so the board can't tell whether an agent's issue belongs to another agent.
* These rules guide agents; they aren't a lock. The page has no login, so a program on this PC could use it as you do.

## Web Players

A web player lets the board play other kinds of files, with the same seek bar, keys and timestamps as sound. Without one, such files are downloads.

* **To install one,** copy its folder into `players` in the data folder, for example `players/akbo`. It works from the next issue you open, without a restart. To remove it, delete the folder.
* A player can do everything on the board that you can, so install only players that you trust.
* **[Akbo](web-player-contract.md)** plays sheets and MIDI files (`.akbo`, `.mml`, `.mid`, `.midi`). In the AkboPlayer repository, `python tools/build_web.py --install <data folder>` builds and installs it. It always sounds like the version it was built from, so attach WAV or FLAC files to judge a change of the sound itself.

## Where Files Are Saved & Backups

Everything lives in the data folder (`%LOCALAPPDATA%\Ilgampan` by default, or the path chosen in **Board settings** / passed to `--data`):

* **`board.db`** — SQLite database holding projects, issues, comments, checklists, and attachment records.
* **`media/<project>/<issue number>/<attachment-id>.<ext>`** — all uploaded media files and attachments (images, audio, video, and other files), whether uploaded from the UI or attached by an agent.
* **`orphans/`** — any unreferenced files found in `media/` on startup are moved here rather than deleted.
* **`players/<name>/`** — web players, which play files that browsers can't, such as sheet music. See below.
* **`webview/`** — WebView2 browser storage (drafts and UI state) for the standalone window.

To back up the board, stop it first, then copy the whole data folder. The database and the media belong together. Git ignores the default `data/` folder, so committing the repository doesn't back it up.

A new version of the board may need to change the database. It then saves a copy beside it first, such as `board.db.v1-2026-12-30-212818.backup`, and never deletes these copies. To go back to one: stop the board, move `board.db`, `board.db-wal` and `board.db-shm` out of the data folder, copy the backup to `board.db`, and start the older version of the program.

## Update the Board

**Board settings** shows the version. **Check for updates** asks GitHub for the latest release, and **Update and restart** installs it. The board never checks or updates by itself.

* The download must match the checksum published with the release. Only then does it replace `Ilgampan.exe`.
* The board is away for a few seconds and starts again with the same options. If the new version doesn't start, the old one comes back.
* A copy that you built yourself isn't replaced. Get the new code and build it again.

## Build It Yourself

Needs Go and Node. In PowerShell, from the repository folder:

```powershell
npm --prefix web ci
npm --prefix web run build
& "C:\Program Files\Go\bin\go.exe" build -o Ilgampan.exe ./cmd/server
```

Run the last two lines again after any change to the code. Stop the board first, because Windows can't replace a running program.

### Publish a Release

Push a version tag. GitHub then tests, builds and publishes it, and other copies find it with **Check for updates**.

```powershell
git tag v1.0.0
git push origin v1.0.0
```
