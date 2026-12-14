# Second Brain

One small program on your computer. It watches your folders, labels text files, gives AI agents small task-sized packs, and shows everything on a map.

This is version 3.0.0.

## Start

Double-click **Start Second Brain.cmd** in the release folder. In the project folder, **Start Second Brain.lnk** does the same.

The app opens in its own window. The page is at http://127.0.0.1:7777/ if you want the browser too.

If the window does not open, the Microsoft Edge WebView2 runtime is missing. The app opens your browser instead. You can also start it with `SecondBrain.exe --browser`.

The first time, Windows may warn about the file. Click **More info**, then **Run anyway**.

## Stop

Close the app window.

The app stops the local server with the window. No copy stays in the background.

## Folders

A folder is a full brain: its own items, plans, history and log. The top bar switches folders. **Ctrl+1** to **Ctrl+9** does the same.

Open **Settings → Folders** to:

- **Add folder**: pick a folder. The app uses it as a brain. It does not move or copy your files.
- **Rename**: the name is the prefix on screen and in a pack.
- **Forget**: the folder leaves the list. The files stay on disk. Add it again to see them.

The project label still splits work inside one folder. Labels are not rewritten when you add a folder.

## Drop files

Drag files from Explorer onto the page.

- Up to 20 files at once, 8 MB each.
- The app **copies** each file into the active folder's `items\`. Your original file stays where it was.
- A name that is taken gets `-2`, never an overwrite.
- The panel opens so you can label it.

## Labels

Open an item to file it. Every item has a project, kind, area and stage.

The **+** next to a field adds a new value to that list. An agent can use `add_label_value`.

## Edit text

Open an item and type in the box. Press **Save text** or **Ctrl+S**.

- The label header at the top is not shown and is not changed.
- The old copy is saved first. **History** shows every copy; **Restore** puts one back.
- If the file changed outside the app, the save is refused. Press **Rescan**, then try again.
- A file larger than 64 KB opens read-only. **Save** is off; use an outside editor.

**Open in Explorer** selects the file. **Copy path** copies its full path.

## Plans

The **Plans** column has **+**. Type a title. The app makes the plan note and opens it so you can file it.

Open a plan to:

- **+ Task**: add a task. Give it a name and the items it needs, comma separated.
- Click the circle on a task to check it. Click it again to open it.
- Click **×** on a task to remove it.
- **Remove plan**: the plan record goes; the note stays in `items\` as a note. **Undo** brings the plan back.

Plans with work in progress come first and show the next task. Every task change is one Undo step.

## Map

The middle panel is a node map.

- Each large group is one **project** by default. Its nodes are its **kinds**.
- Click a group node to go in. The map then shows that group's sub-groups, or its lone files. Keep clicking until only files are left.
- Use **by** and **then** to change the two sorts. The next layers use the labels that are left.
- Click a file node to open it. Click the centre of a project map to focus it. At a deeper layer, the centre goes back one layer.
- Use the breadcrumb or **← Back** to go up. **Backspace** does the same.
- Drag empty space to move. Use the wheel or **+** / **−** to zoom. **Fit** shows all.
- New items pulse. A gold ring marks items a selected task needs. Missing files have a dashed ring.

## Packs

An agent asks for a pack. The pack has three layers:

1. The task's declared items, the project, and high matches: full text if it fits.
2. Other matches: title and one line.
3. The rest: title only, with counts.

Parked items never send their text.

A pack says **why** each item matched: project, task, name, title, labels or link. The head has a pack id. The agent sends feedback with that id.

### Handoff

An agent that comes back after a long gap calls `handoff`. It gets:

- the plan and its progress;
- the task being worked on, and the next task;
- the items those tasks declare;
- changes since a time or a pack id;
- open decisions and questions.

### Preview

Open **Settings → Pack preview**, type a need, and see the items and token count before an agent asks. A preview writes no log line.

## Ctrl+K

Press **Ctrl+K** to jump.

- Type a name, a title, a label, a plan or a task. Body text is searched too.
- Use the arrows and **Enter**.
- Actions: new note, Today, rescan, settings.
- It does not run agent tools.

## Today

The **Today** button shows one view:

- active tasks and open plans, with the next task on each plan;
- open decisions and questions, linked to the project and the plan with that project;
- files changed since your last visit;
- files the app knows but cannot find;
- items with no project;
- the last 12 changes;
- the last packs, their tokens, and whether they were enough.

Click a row to jump to it.

## Settings

The **Settings** button holds:

- **Theme**: light or dark.
- **Detail cap**: 100 to 50000 tokens of text per pack.
- **Pack preview**: see a pack before an agent asks.
- **Folders**: add, rename, forget.
- **Hide finished plans**: off at first. The **×** on a finished plan hides it even when this is off. The note and its tasks stay; Undo brings the plan back.
- **Show hidden plans**: see the hidden ones again.
- **Back up now**: one zip of every folder's `items\` and `app\` in `backups\`.
- **Data health**: the index, the previous index, missing files, plans without notes, saved copies, undo, and the newest backup.

## AI agents

Use the full path to `SecondBrain.exe` in the folder where you unzipped it. For example:

```
D:\SecondBrain\SecondBrain.exe --mcp
```

It speaks MCP on stdin and stdout. Only one copy runs. If the app is already open, the agent talks to that copy.

There are 22 tools. New in 3.0:

- `list_folders`: every brain folder, with its item count.
- `handoff`: the resume brief for a long gap.
- `preview_pack`: a pack with no log line.
- Every tool takes an optional `folder` name or path. Agents cannot add or remove folders.

`pack_feedback` gives a pack id and says whether the pack was enough. The Packs table in Today shows the evidence.

## Obsidian

Open a brain folder as a vault. `app\` is excluded in Obsidian's settings, and `.versions` starts with a dot, so Obsidian hides it.

## Download

Get the zip from the [v3.0.0 release](https://github.com/Yolodude343/SecondBrain/releases/tag/v3.0.0). It holds the exe, this README and a start file. The release page also has the SHA-256.

## If something is wrong

- The window does not open: install the WebView2 runtime, or start with `--browser`.
- The page does not open: open http://127.0.0.1:7777/ yourself.
- "Port 7777 is used": another program has it. Close that program, or set another port in `app\config.json`.
- A file changed outside the app: press **Rescan**. The app saves the outer change and adds it to Undo.
- A folder is "not open": its drive may be gone, or another copy owns it. Reconnect the drive, close the other copy, then start again.
- Start again with an empty index: copy the whole folder first, then close the program and delete `app\index.json`. The files in `items\` are not touched, but this also deletes every plan and its tasks.

## What it never does

- It never moves or renames a file.
- It never cuts a title to fit a pack.
- It never writes over a file without saving a copy first.
- It never sends your files to the internet.

## Back up

Use **Settings → Back up now**. The zip goes to `backups\` and covers every folder.

You can also copy the whole folder to another drive. The files in `items\` are plain text, and you can read them without the app.
