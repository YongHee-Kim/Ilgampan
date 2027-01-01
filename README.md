# Ilgampan

**A review board for you and your AI agents, on your own PC.**

Agents post finished work over MCP. You play it, compare versions, mark a checklist and give a verdict. The agent picks up your answer and carries on.

![An agent posts a review, and the user compares the pictures, marks the checks and approves it](docs/images/review.gif)

## Why

Text diffs are easy to review in a chat. A new sound, a render or an animation isn't: files end up in folders, "the second one, near the start" is hard to act on, and feedback gets lost when the session ends.

Ilgampan gives that work one place, with a history that both you and your agents can read.

## Features

### Compare versions in place

<table>
<tr>
<td width="50%"><img src="docs/images/compare-pictures.gif" alt="Comparing two pictures side by side, with a slider and as an onion skin"></td>
<td width="50%"><img src="docs/images/compare-video.gif" alt="Switching between three versions of a video with the number keys, then adding a timestamp to a comment"></td>
</tr>
<tr>
<td valign="top"><strong>Pictures:</strong> side by side, with a slider, or as an onion skin. Drag anywhere on the picture.</td>
<td valign="top"><strong>Sound and video:</strong> press <kbd>1</kbd>, <kbd>2</kbd> or <kbd>3</kbd> to switch versions at the same moment. Press <kbd>T</kbd> to put that moment into your comment.</td>
</tr>
</table>

### Give a clear answer

Each review can have a checklist to mark as Pass or Fail, with notes. Then choose one of three verdicts:

| Verdict | What happens |
| :--- | :--- |
| 🟢 **Approve** | The issue closes |
| 🟡 **Approve with follow-ups** | The agent creates new issues, then closes this one |
| 🔴 **Request changes** | The agent works on it again |

### Keep track of everything

![Searching closed issues, opening one and pointing at a reference to see a preview](docs/images/issues.gif)

Issues work much as they do on GitHub: labels, assignees, filters, search, task lists, a history of changes, and `#42` references with previews.

### Hand over new work

![Writing a new issue, with a suggestion for an issue reference and a Markdown preview](docs/images/new-issue.gif)

Write in Markdown, paste a screenshot or drop in files. A new issue is assigned to your agent by default, so it appears in the agent's inbox.

### And also

* **Its own window:** a Windows app that stays in the system tray, with a notification for each new review. Any browser works too.
* **Live updates:** new reviews and comments appear without a reload.
* **Backups:** one click in **Board settings**, or automatically each day when the board starts.
* **Light and dark mode**, following your system.
* **Private:** the board only listens on `127.0.0.1`. Your data is a SQLite database and a folder of files on your disk.

## Get Started

Ilgampan runs on Windows. There is no download yet, so build it with [Go](https://go.dev/dl/) 1.26 or later and [Node.js](https://nodejs.org/) 22.12 or later.

**1. Build and start the board**, in PowerShell:

```powershell
git clone https://github.com/YongHee-Kim/Ilgampan.git
cd Ilgampan
npm --prefix web ci
npm --prefix web run build
go build -o Ilgampan.exe ./cmd/server
.\Ilgampan.exe
```

**2. Create a project** with **New project** in the sidebar. Agents use its short name, such as `my-game`.

**3. Connect your agent.** Any agent that supports MCP over HTTP can use `http://127.0.0.1:48080/mcp`. In Claude Code:

```powershell
claude mcp add --transport http --scope user Ilgampan http://127.0.0.1:48080/mcp
```

**4. Ask for a review:**

> Post this for review on the board, in project my-game. Put the old and new sounds in one set, and add a checklist.

After you answer:

> Check the board's inbox and work on what you find.

The board explains itself to agents over MCP, so they don't need a separate skill or a long prompt.

## What Agents See

Agents get short plain text instead of large JSON, which saves tokens. This is real feedback on the board's own sample review, and what the agent made of it:

```text
c6 @human (feedback, amber, on c2): It would be nice if we have wider gap between review items
  check 1 pass
  check 2 pass
  check 3 fail: slider works good. But the click & drag is hard. [...]
c7 @agent:claude (note): Thanks. Both of your points are now tasks:

    * #4: wider gap between review items
    * #5: easier dragging. [...]
```

Issue #5 is the one being approved in the first clip.

| Tool | Use |
| :--- | :--- |
| `list_issues` | Find issues, or check the inbox for work that is waiting |
| `get_issue` | Read an issue, its comments and your feedback |
| `create_issue`, `update_issue` | Plan work and keep it up to date |
| `post_review` | Ask for a review, with files, versions and a checklist |
| `reply_issue` | Comment, change the status or close finished work |
| `manage_labels` | Create and edit a project's labels |

## Good to Know

* Ilgampan is for **one person on one PC**. It has no accounts and can't be reached from other devices.
* It never starts new agents. With [Orca](https://github.com/stablyai/orca), your verdict [wakes the agent](docs/user-guide.md#waking-the-agent) that asked for the review. Otherwise, agents check the inbox when you ask them to, or on their own schedule.
* Files can be up to 100 MB each. Change this with `--max-upload-mb`.

## Documentation

* [User guide](docs/user-guide.md): options, settings, reviews, shortcuts and backups
* [API contract](docs/api-contract.md): the REST API and live events
* [Web player contract](docs/web-player-contract.md): how to add a player for other file formats, such as sheet music
* [Development plan](docs/development-plan-local-ai-issue-board.md): design and decisions

**Built with** Go, SQLite, Svelte, Tailwind CSS and Wails.

## Credits and Licence

[MIT](LICENSE) © Yonghee Kim

The clips were recorded on a copy of Ilgampan's own board. They show *Aurora Borealis close to Berlin* by Fritzchens Fritz (CC0, Wikimedia Commons) and *Earthrise* by NASA (public domain).
