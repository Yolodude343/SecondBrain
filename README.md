# Second Brain

One small program on your computer. It watches one folder, labels text files, gives AI agents small task-sized "packs", and shows everything on a map.

This is version 1.0.0.

## Start

Double-click **Start Second Brain.lnk**.

The page opens in your browser at http://127.0.0.1:7777/.

The first time, Windows may warn about the file. Click **More info**, then **Run anyway**.

A black window also opens. It shows the folder and the address. Keep it open: it is the program.

## Stop

Close the black window.

## Where things are

```
D:\SecondBrain\
  SecondBrain.exe          the program
  Start Second Brain.lnk   the shortcut
  README.md                this page
  items\                   drop your text and Markdown files here
  app\index.json           labels, links, plans and tasks
  app\.versions\           every older copy of every file
  app\log.jsonl            every change, one line each
  app\config.json          folder, port, pack size cap, light or dark
```

Do not move files inside `items\`. The app never moves them. It only adds a small header of labels at the top.

## What it never does

- It never moves or renames a file.
- It never cuts a title to fit a pack.
- It never writes over a file without saving a copy first.
- It never sends your files to the internet.

## Undo

One button in the top bar. Each press puts back one change: a label, an edit, a delete, an archive, or a plan step. An edit you make in Obsidian is one change too.

Open **History** in the item panel to see every older copy of that file. **Restore** puts one back. The text it replaces is saved first, and the restore can be undone.

Press **Esc** or the **×** in the item panel to clear the right column.

## AI agents

Add this command as an MCP server in your agent client:

```
D:\SecondBrain\SecondBrain.exe --mcp
```

It speaks MCP on stdin and stdout. Only one copy runs. If the page is already open, the agent talks to that copy.

## Obsidian

Open `D:\SecondBrain` as a vault. `app\` is already excluded in Obsidian's settings, and `.versions` starts with a dot, so Obsidian hides it.

## If something is wrong

- The page does not open: open http://127.0.0.1:7777/ yourself.
- "Port 7777 is used": another program has it. Close that program, or set another port in `app\config.json`.
- The folder is wrong: click the folder name at the top of the page and choose another one.
- Start again with an empty index: copy the whole folder first, then close the program and delete `app\index.json`. The files in `items\` are not touched, but this also deletes every plan and its tasks, because those live in the index.

## Back up

Copy the whole folder to another drive. The files in `items\` are plain text, and you can read them without the app.
