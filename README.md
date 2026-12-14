# Second Brain

One small program on your computer. It watches one folder, labels text files, gives AI agents small task-sized packs, and shows everything on a map.

This is version 2.1.0.

## Start

Double-click **Start Second Brain.lnk**.

The page opens in your browser at http://127.0.0.1:7777/.

The first time, Windows may warn about the file. Click **More info**, then **Run anyway**.

A black window also opens. It shows the folder and the address. Keep it open: it is the program.

## Stop

Close the black window.

## The screen

Three columns: **Plans**, **Map** (or **Today**), and **Item**.

The top bar has the counts, the detail cap, the agent light, **Today**, **Settings**, and one **Undo** button.

- Click a plan task: the map keeps the items the task needs and dims the rest.
- Click a node: the right column fills with the item.
- Click **2 unsorted**: the map shows only the items with no project.
- Press **Esc** or **×** to close the item panel.

## Drop files

Drag files from Explorer onto the page.

- Up to 20 files at once, 8 MB each.
- The app **copies** each file into `items\`. Your original file stays where it was.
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

## Ctrl+K

Press **Ctrl+K** to jump.

- Type a name, a title, a label, a plan or a task. Body text is searched too.
- Use the arrows and **Enter**.
- Actions: new note, Today, rescan, settings.
- It does not run agent tools.

## Today

The **Today** button shows one view:

- active tasks and open plans;
- files the app knows but cannot find;
- items with no project;
- the last 12 changes;
- the last packs, their tokens, and whether they were enough.

Click a row to jump to it.

## Plans

The **Plans** column has **+**. Type a title. The app makes the plan note and opens it so you can file it. Add tasks with an agent.

Open a plan and press **Remove plan**. The plan record goes; the note stays in `items\` as a note. **Undo** brings the plan back.

Agents can make and remove plans: `create_plan`, `remove_plan`.

## Settings

The **Settings** button holds:

- **Theme**: light or dark.
- **Detail cap**: 100 to 50000 tokens of text per pack.
- **Hide finished plans**: off at first. The **×** on a finished plan hides it even when this is off. The note and its tasks stay; Undo brings the plan back.
- **Show hidden plans**: see the hidden ones again.
- **Folder**: change the data folder.
- **Back up now**: one zip of `items\` and `app\` in `backups\`.
- **Data health**: the index, the previous index, missing files, plans without notes, saved copies, undo, and the newest backup.

## AI agents

Add this command as an MCP server in your agent client:

```
D:\SecondBrain\SecondBrain.exe --mcp
```

It speaks MCP on stdin and stdout. Only one copy runs. If the page is already open, the agent talks to that copy.

There are 19 tools. New in 2.1: `remove_plan` and `add_label_value`. `pack_feedback` gives a pack id and says whether the pack was enough; the Packs table in Today shows the evidence.

## Obsidian

Open `D:\SecondBrain` as a vault. `app\` is excluded in Obsidian's settings, and `.versions` starts with a dot, so Obsidian hides it.

## If something is wrong

- The page does not open: open http://127.0.0.1:7777/ yourself.
- "Port 7777 is used": another program has it. Close that program, or set another port in `app\config.json`.
- The folder is wrong: open **Settings** and change it.
- A file changed outside the app: press **Rescan**. The app saves the outer change and adds it to Undo.
- Start again with an empty index: copy the whole folder first, then close the program and delete `app\index.json`. The files in `items\` are not touched, but this also deletes every plan and its tasks.

## What it never does

- It never moves or renames a file.
- It never cuts a title to fit a pack.
- It never writes over a file without saving a copy first.
- It never sends your files to the internet.

## Back up

Use **Settings → Back up now**. The zip goes to `backups\`.

You can also copy the whole folder to another drive. The files in `items\` are plain text, and you can read them without the app.
