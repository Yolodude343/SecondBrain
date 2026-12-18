# Second Brain

One small program on your computer. It holds your notes, code projects and global rules in one workspace, watches project folders in place, runs the checks you allow, gives AI agents one scoped door with a mandatory pack, and shows everything on a map.

This is version 4.0.1. It runs at the full resolution of your display, up to 4K and beyond.

## Start

Double-click **Start Second Brain.cmd** in the release folder.

The app opens in its own window. The page is at http://127.0.0.1:7777/ if you want the browser too.

If the window does not open, the Microsoft Edge WebView2 runtime is missing. The app opens your browser instead. You can also start it with `SecondBrain.exe --browser`.

The first time, Windows may warn about the file. Click **More info**, then **Run anyway**.

## Stop

Close the app window. The app stops the local server with the window. No copy stays in the background.

If you start it with `--browser` or `--mcp`, close the tab and stop that process (Ctrl+C in its window).

## Workspace

One workspace is one install folder. Version 4 uses this layout:

```
Second_Brain\
  SecondBrain.exe
  Start Second Brain.cmd
  items\        flat notes (.md with labels in the header)
  rules\        global rules, shared with every project, read-only for agents
  projects\     new project folders can live here
  app\          index, plans, log, versions, checks logs, config
  backups\      backup zips
```

- A **project** is any folder watched in place: one inside `projects\` or an external folder that stays where it is.
- One index, one plan list, one log, one Undo stack, one backup. Labels for project files live in the index, so your repositories stay clean in git.
- Notes in `items\` keep their label header. Global rules and project files are plain files.
- The older multi-folder switch is still there; a folder is a full brain of its own. For agent work, use one workspace.

## Projects and global rules

Open **Settings → Projects** to add a project. Give a path and a short lower-case name.

- The app watches the project folder in place. It never moves, renames or copies your files.
- Ignored by default: `.git`, `node_modules`, `vendor`, `dist`, `build`, `out`, `target`, `.next`, `__pycache__`, `venv`, `.venv`, `bin`, `obj`, `coverage`, hidden names, and binary/ignored names. Up to 5000 files per project.
- A text project file can be read and edited up to 8 MB. Binary files are counted but not read.
- Project Markdown and rules keep any frontmatter as plain file text. Only notes in `items\` use the app label header.
- **Remove** stops watching the project. Files stay on disk.

Open **Settings → Global rules → New rule** to add a shared rule in `rules\`.

- Every pack includes the global rules: full text or a marked excerpt when there is room. Every rule is always named, so `read_items` can fetch it inside the pack's top-up budget.
- Agents can read the rules but can never edit them.
- You can edit a rule on the page like any text item.

## Checks

A check is an allowlisted command for one project. Add checks in **Settings → Projects → + Check**: name, command, timeout (default 120 s, most 600 s).

- Agents and the page can only run registered checks by name. There is no free shell tool.
- A run happens in the project folder, with a timeout. The app records the exit code, duration, the workspace revision, the session and scope, and saves the output tail in `app\checks\`.
- Checks may use the network, because you chose the command. The app itself never calls the internet.

## Verified task done

A task can carry a check name. When you add a task, enter an optional check name.

- A task with a check cannot close until `run_check` passed with exit 0 at the current workspace revision.
- Any edit after the check, in the app or outside it (an editor or git), bumps the revision and makes that pass stale.
- **override** closes the task without a pass. Give a short note; an empty note is refused. The override is written to the log.
- On the page, click the circle on a task to check it. If it needs a check, the page offers the override with a note.

## Review agent changes

Every AI session is one **run**. The **Review** button in the top bar shows the open runs.

- See the files each run changed, with a line diff.
- **Revert run** puts back the copies from before the run, removes files the run created, and restores labels changed by the run, including mixed label and edit runs. Undo puts the revert back.
- **Looks good** closes the run. **Needs work** records why it stays open.
- A revert stops and changes nothing if a later run or person edited the same file.

## Connect AI

Open **Settings → Connect AI**. Pick a project, then:

1. **Copy onboarding prompt** and paste it into your AI. It explains the tools, the scope, the pack-first rule and the write rules.
2. Or connect a client: the page detects Claude Desktop (including the Store install), Cursor and VS Code. **Connect** merges a profile into a JSON client config, keeps your other servers, and makes a `.bak` copy first. For a new Claude Desktop install, it creates the config folder first. Claude Code and Codex get a copyable snippet.
3. **Test connection** calls the scoped door once and shows the item, rule and project counts.

Each profile runs the same exe with:

```
SecondBrain.exe --mcp --folder D:\Second_Brain --scope myapp
```

- `--scope` fixes the session to one project plus the read-only global rules. The app refuses every other project, note, rule edit and folder argument.
- A session id is generated for each MCP process. All calls, edits and checks carry the session and scope.
- Profiles without `--scope` cover the whole workspace, and agent sessions are still pack-gated for reads.

### Pasteable AI onboarding section

```
## Working with Second Brain (v4.0.1)

You have Second Brain MCP tools for this workspace. Use them for every read,
search, edit and label in the workspace instead of file or shell tools.

Workspace: D:\Second_Brain
Your scope: project `myapp` (plus the shared, read-only global rules).
Files outside this scope are refused by the app.

How to work:
1. Call `get_scope` first. It shows your project, its checks, the global rules
   and the number of stale files.
2. Call `ask_for_pack` with your need (and plan/task when you have one) before
   you read or edit. The pack has the global rules, full text or a marked
   excerpt of matching items, titles for weak matches, and a pack id. Treat
   the pack as your reading list.
3. `read_items` is only a top-up. You can read only items named in the current
   pack or declared by its task, inside the pack's top-up budget (2x the
   pack's detail cap). When the budget is spent, call `ask_for_pack` again
   with a new need. `search_scope` returns names and one-line snippets only.
4. Edit with `update_item` (whole body, up to 8 MB), `apply_patch` (small exact
   old/new edits) or `create_file` (new project file). Keep to your scope.
   Global rules (`rules/...`) are read-only.
5. Label with `label_item` and `add_label_value`. Mark an outdated file with
   `flag_needs_review`; clear it with `mark_reviewed` or by editing the file.
6. For plans: `list_plans`, `get_plan`, `add_task` (set `check` for code tasks),
   `start_task`, `run_check`, `check_task`, `report_progress`. A task with a
   check closes only after `run_check` passes at the current revision;
   `check_task` with `override: true` and a note closes it without a pass and
   logs the override.
7. Before you finish, call `list_stale` if you touched linked files, run the
   relevant checks, and report what changed, what passed, and what still needs
   work.
8. Every change is versioned and undoable. The user can review or revert a
   whole run on the page.

Start now with `get_scope`, then `ask_for_pack`.
```

The page generates this text with your real workspace path and scope.

## The agent door

The agent door is MCP on stdin and stdout. Use the full path to `SecondBrain.exe`:

```
D:\Second_Brain\SecondBrain.exe --mcp --folder D:\Second_Brain --scope myapp
```

There are 29 tools:

- Scope and find: `get_scope`, `search_scope`, `list_stale`, `list_labels`, `list_projects`, `list_plans`, `get_plan`.
- Read: `ask_for_pack`, `read_items`, `handoff`, `pack_feedback`, `read_item_versions`.
- Edit: `update_item`, `apply_patch`, `create_file`, `file_item`, `label_item`, `add_label_value`, `mark_reviewed`, `flag_needs_review`.
- Plans and checks: `create_plan`, `remove_plan`, `add_task`, `start_task`, `check_task`, `remove_task`, `report_progress`, `run_check`.
- `list_folders` (legacy multi-folder view; a scoped agent gets its scope view instead).

`preview_pack` is a page-only helper for Settings → Pack preview. It is not in the agent tool list, and the app refuses it for a scoped or session agent.

### Pack plus capped top-up

The pack is the read door, not a suggestion:

- `read_items` only returns items named in the current pack or declared by its task, and only inside the pack's top-up budget (2× the pack's detail cap). Every read is logged.
- When the budget is spent, the agent must call `ask_for_pack` with a new need. A new pack opens a new budget.
- `search_scope` returns names and one-line snippets only.
- `list_stale`, `get_scope`, labels and plan views never return file bodies.
- In a scoped profile the app, not the model, refuses out-of-scope reads, edits, labels and checks. The strongest guarantee is the MCP-only profile: if the model has no file or shell tool, it cannot go around the door.

### Packs

1. Global rules, shared and read-only: full text or a marked excerpt when there is room. Every rule is always named, even when the cap leaves no room for its text.
2. The task's declared items, the project, and high matches: full text if it fits the cap, or a clearly marked first-part excerpt.
3. Other matches: title and one line.
4. Items with no match: counted only, not listed.

- Parked items never send text.
- A pack says **why** each item matched. It never hides that something exists.
- The detail cap is 100 to 200,000 tokens.
- A file over 64 KB no longer stops at 64 KB: the page edits up to 8 MB, and a large document in a pack comes as a marked excerpt. `read_items` returns the full text inside the top-up budget.
- `pack_feedback` takes the pack id and says whether the pack was enough.

### Handoff

An agent that comes back after a long gap calls `handoff`. In scope it gets the plan progress, the current and next task, declared items, changes since a time or pack, open decisions and questions, the global rule names, and the needs-update list.

### Preview

Open **Settings → Pack preview**, type a need, and see the items and token count before an agent asks. A preview writes no log line. Only the page can use it.

## Needs update (outdated files)

- A file is stale when a file it links to changed after it was last edited or reviewed, or when someone marked it for review.
- Agents see stale files in scope with `list_stale` and in `handoff`, and can mark one with `flag_needs_review` or clear it with `mark_reviewed`. Editing a file also clears its mark.
- On the page, open an item to see the **Needs update** banner and **Mark reviewed**. **Flag for review** sets it by hand. **Today** has a Needs update card.

## Drop files

Drag files from Explorer onto the page.

- Up to 20 files at once, 8 MB each.
- The app **copies** each file into the active folder's `items\`. Your original file stays where it was.
- A name that is taken gets `-2`, never an overwrite.

## Labels

Every item has a project, kind, area and stage. The **+** next to a field adds a new value to that list. An agent can use `add_label_value`.

- Notes in `items\` keep labels in a header at the top. Header keys: `project`, `kind`, `area`, `stage`, `from`, `link`.
- Project files, rules and binary files keep labels in the index only.
- `link` accepts note names, project files (`myapp/src/main.go`) and rules (`rules/style.md`).
- **Parked** (`stage: parked`) sends no text in a pack.

## Edit text

Open an item and type in the box. Press **Save text** or **Ctrl+S**.

- Text files up to **8 MB** edit in the page. The old 64 KB cutoff is gone.
- The old copy is saved first. **History** shows every copy; **Restore** puts one back; **Undo** reverts the last change.
- If a file changed outside the app, the save is refused. Press **Rescan**, then try again.
- For project files, outside edits are indexed quietly (no undo flood). Your editor and git stay in charge of the repo.

## Plans

The **Plans** column has **+**. Type a title. The app makes the plan note and opens it so you can file it.

- **+ Task**: add a task, the items it needs and an optional check name.
- Click the circle on a task to check it. Tasks with a check need a passing run at the current revision, or an override with a note.
- Click **×** on a task to remove it.
- **Remove plan**: the plan record goes; the note stays as a note. **Undo** brings the plan back.

## Map

The middle panel is a node map.

- Each large group is one **project** by default. Its nodes are its **kinds**.
- Click a group node to go in. The map then shows that group's sub-groups, or its files.
- Use **by** and **then** to change the two sorts. **← Back**, breadcrumb and **Backspace** go up. Drag to move, wheel or +/− to zoom, **Fit** shows all.
- New items pulse. A gold ring marks items a selected task needs. Missing files have a dashed ring.

## Ctrl+K

Press **Ctrl+K** to jump: item names, titles, labels, plans, tasks and body text; actions for a new note, Today, rescan and settings. It does not run agent tools.

## Today

The **Today** button shows active tasks, open plans, decisions, questions, **Needs update**, **Agent changes**, missing files, unsorted items, the last 12 changes, and the last 20 packs with a token summary.

## Settings

- **Theme**: light or dark.
- **Detail cap**: 100 to 200,000 tokens per pack.
- **Pack preview**: see a pack before an agent asks.
- **Projects**: add or remove projects and their checks.
- **Global rules**: list, open, create.
- **Connect AI**: onboarding prompt, client profiles, config writer, connection test.
- **Folders**: legacy multi-folder list.
- **Hide finished plans**, **Show hidden plans**.
- **Back up now**: one zip of `items\`, `rules\`, `projects\` inside the workspace, and `app\`, in `backups\`.
- **Data health**: index, config, missing files, plans, projects, rules, saved copies, undo and backups.

## Resolution

The app window is DPI aware and uses the real pixels of the monitor. The page has wider layouts for 1440p, 4K and scaled 4K displays. The window remembers its position, size and maximized flag, and never opens larger than the screen's work area.

## Download

Get the zip from the [v4.0.1 release](https://github.com/Yolodude343/SecondBrain/releases/tag/v4.0.1). It holds the exe, this README and a start file. The release page also has the SHA-256.

## If something is wrong

- The window does not open: install the WebView2 runtime, or start with `--browser`.
- "Port 7777 is used": another program has it. Close that program, or set another port in `app\config.json`.
- A file changed outside the app: press **Rescan**.
- A project scope is refused: add the project in **Settings → Projects** with that exact lower-case name, or fix `--scope` in the MCP profile.
- A task will not close: run its check with `run_check` at the current revision, or use an override with a note.
- A run revert stops: a later change touched the same file. Revert or fix that change first.
- Start again with an empty index: copy the whole folder first, then close the program and delete `app\index.json`. Files are not touched, but plans and tasks are lost.

## What it never does

- It never moves, renames or copies a project file.
- It never cuts a title to fit a pack.
- It never writes over a file without saving a copy first.
- It never sends your files to the internet. It answers only on localhost and only a same-origin page.
- It never gives an agent a shell tool. It runs only the check commands you register for a project.

## Back up

Use **Settings → Back up now**. The zip goes to `backups\`. You can also copy the whole folder to another drive. Notes, rules and project files are plain files you can read without the app.

## Development status

Version 4.0.1. Built and tested with Go tests and `node --check`. See `freebuff.md` for the handover.
