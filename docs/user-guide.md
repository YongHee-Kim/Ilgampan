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
