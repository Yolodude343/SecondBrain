# Second Brain app — agreed definition, version 1

Status: **draft, second pass.** Changed after your notes on the size cap and on file editing. Not a build plan.

Decided with you: Windows · text and Markdown only · our own app over a plain folder · no AI sorting · agent access by MCP · version 1 proves "inbox → task pack" · Obsidian may open the same folder · **agents may edit files**.

---

## 1. In one paragraph

A small program on your computer. It watches one folder. You drop text files in, and each one gets labels from fixed lists. An AI agent connects to the program and asks for "a pack for the task I am on". It gets exactly the things it needs, in layers, so nothing is hidden and nothing is wasted. The agent reads and edits those files as it works, and checks off tasks in the shared plans. A visual map shows everything, so you can see it and fix it.

## 2. Rules the app may never break

1. **Files never move.** Sorting means adding labels, not relocating. A file you drop in stays in the same path forever.
2. **The folder is yours.** Plain text, readable without the app, in a folder you choose. Delete the app and you lose nothing.
3. **Local only.** No account, no cloud, no network calls, no tracking, no auto-update download.
4. **Nothing is hidden, and nothing is wasted.** A pack never hides the fact that more exists. The size cap limits **how much detail is sent**, never **whether the agent knows something is there**. Titles are always sent; they are cheap.
5. **No loss, ever.** Every edit keeps the older version. Every action can be undone. A delete keeps a full copy before the file goes. A pack never replaces the truth with a guess.
6. **Agents may edit files.** An agent changes a file as it works, so the folder is a living record, not a snapshot. Every such change is versioned and can be undone.
7. **The app never edits your words on its own.** It only writes the label header at the top, and only when a label changes.
8. **Obsidian may open the same folder.** Agreed. A second free view and a real editor, at no cost. The app must not block it.

## 3. Where things live

```
SecondBrain\                  <- you pick this folder, any place
  items\                      <- drop files here (flat, no sub-folders)
    login-design.md
    meeting-2026-12-04.md
  app\
    index.json                <- labels, links, plans, tasks
    .versions\                <- every older copy of every file
    log.jsonl                 <- every change, append-only
```

- **Unsorted** = a file in `items\` with no `project` label. There is no separate inbox folder to clean out.
- Drop a file in with any tool: Explorer, a download, another app.
- The app notices new files by comparing the folder with `index.json`.
- Obsidian can open `SecondBrain\` as a vault. Same files, same folder, nothing to sync.
- `app\.versions\` starts with a dot, so Obsidian hides it: no 40 copies in the file list, search or graph.

## 4. Labels

One value from each of the first four lists. `from` is set automatically. `link` is optional and can repeat.

| List | Values at start | Notes |
|---|---|---|
| project | yours | required; this is the main sort |
| kind | note, spec, plan, design, code, doc, link, meeting, decision, question, asset | what the thing is. **plan** marks a project plan; the tasks and progress bars come from the plan records |
| area | ui, logic, data, copy, testing, setup | where it belongs in the work |
| stage | idea, draft, agreed, built, parked | how settled it is |
| from | me, agent | automatic |
| link | any item | optional, many |

Rules:
- The app refuses a label that is not on a list. No free typing into labels.
- Adding a new value is one click, and it is saved for next time.
- Changing a label never changes your text.

**Where the labels live:** in a header block at the top of each file, fenced by `---`. It holds one line per label and one line per link. This is now settled, because both you and the agents edit files, and Obsidian shows header fields as proper properties. Nothing below the header is ever touched by the app.

```
---
project: app-builder
kind: design
area: ui
stage: draft
---
(your text starts here, untouched)
```

## 5. Features, version 1

Each one is "done" only when the line under it is true.

**F1. Watch the folder.** Drop a file in `items\`. It appears in the app within 2 seconds as unsorted.
**F2. Label an item.** Choose values from the six lists. Save. The map moves the item on its own.
**F3. Undo.** Any action can be reversed in one click, up to 50 steps back. This includes text edits and deletes.
**F4. Agent read door.** An agent can list labels, list projects, list plans, and ask for a pack.
**F5. Agent write door.** An agent can file a new item, change labels, **edit a file's text**, create a plan, add tasks, start a task, check a task, and report progress.
**F6. Layered pack.** Three layers, always in this order:

| Layer | What is sent | Size |
|---|---|---|
| 1. Needed now | The items the task declared, and close matches: title, one line, path, and full text if it fits | counted |
| 2. Also matching | Title, one line, path | counted |
| 3. Everything else that matches | **Title only**, plus the count and size | nearly free, always included |

The agent never has to guess that something exists. It sees layer 3 and asks for more if it wants it.

**How a pack is chosen.** A matching project counts 2. Each matching kind, area or stage counts 1. One word from the need that appears in the title or the first line counts 1. The same project, or 3 points, goes to layer 1. 2 points go to layer 2. 1 point goes to layer 3. The pack prints the reason on each item, so the agent can see why.

**F7. Size cap limits detail, not knowledge.** Default: 1500 tokens of detail per pack. The agent may ask again with a higher cap. Titles and counts are never cut. A hard safety ceiling of 50000 tokens stops a runaway request, and warns instead of failing silently. The count is real: the o200k token list is inside the exe, and the app counts the pack with it, with no network call.
**F8. Versioned edits.** Every file edit stores the old copy in `app\.versions\`. The agent can read the last 10 versions of any file. You can restore any of them.
**F9. Plans.** Several at once. Each task can name the items it needs.
**F10. Map.** Items are points. Lines are shared labels or explicit links.
**F11. Log.** A list of what each agent did: asked for a pack, read these items, edited this file, changed this label, checked this task.
**F12. Delete.** The item panel has one Delete button. It asks once, saves a full copy in `app\.versions\`, then removes the file from `items\` and its entry from `index.json`. Undo puts the file back.
**F13. Archive.** Archive sets `stage: parked`. A parked item stays in the folder and on the screen, but a pack never sends its text. The pack counts it under "parked", so nothing is silently hidden.
**F14. Dark mode.** A light palette and a dark palette, chosen in the page, saved in `app\config.json`.

**Not in version 1:** AI sorting · full-text search inside items · images and PDFs · previews · backup and export · mobile · drag-and-drop on the map · Obsidian plugin.

## 6. The agent door, exactly

Read tools:

| Tool | Input | Output |
|---|---|---|
| `list_labels` | – | the six lists and their values |
| `list_projects` | – | project names, with item counts |
| `list_plans` | – | plans, progress, current task |
| `get_plan` | plan name | tasks, status, items each task needs |
| `ask_for_pack` | project, need (text), labels (optional), detail cap (optional) | three layers as in F6, a real token count (o200k vocabulary), reason for each pick, a count of what it left out. |
| `read_items` | list of item ids | full text of those items only |
| `read_item_versions` | item id | list of older versions, with times |

Write tools:

| Tool | Input |
|---|---|
| `file_item` | title, text, labels |
| `label_item` | item id, labels, replace or add |
| `update_item` | item id, new text, mode replace or append, short reason |
| `create_plan` | plan name |
| `add_task` | plan, task text, items needed |
| `start_task` | plan, task — marks it as being worked on now |
| `check_task` | plan, task, done or not |
| `report_progress` | plan, task, short note |

How a pack is chosen, in order: the task's declared items first; then items with the same project; then items sharing two or more other labels with the request. Duplicates removed. Every pick carries a one-line reason, so you can see why a wrong item came back.

## 7. The screen

Three columns. Built from your sketch.

```
+------------------+--------------------------------+-------------------+
| PLANS            |  INFORMATION NETWORK           | ITEM              |
|                  |  Arranged by [Project v]       | login-design.md   |
| === project a ===|  then by   [Kind    v]         | labels: [x] [x] + |
| [####----] 4/7   |                                |                   |
| * task 3 (now)   |        o --- o                 | (text)            |
|   task 4         |       /       \\                |  edit  history    |
|   task 5         |      o         o --- o         | used by: task 3   |
|                  |                                | undo  archive  x  |
+------------------+--------------------------------+-------------------+
| top bar:  2 unsorted  |  agent: connected  |  detail cap: 1500     |
+---------------------------------------------------------------------+
```

Changes from your sketch, and why:

1. **"sorted by / subsorted by" are two dropdowns**, not lines of text. Click and the map re-arranges.
2. **A right column for the item**, with an edit view and a history button.
3. **A top bar** with the unsorted count, the agent light, and the detail cap.
4. To fix a wrong group you edit a label chip; the point moves by itself. Dragging comes later.

How it behaves:

- Click a plan task: the map highlights only the items that task needs, and dims the rest.
- Click a point: the right column fills. Change a label in the dropdowns, then click File it.
- Click "2 unsorted": the map shows only unlabelled items, so you can file them fast.
- Click history: see who changed the file, when, and what changed. Restore any version.
- Click Delete: it asks once, keeps a full copy in `app\.versions\`, then removes the file. Undo puts it back.
- Click Archive: it sets `stage: parked`. The item stays on the screen, but no pack sends its text.
- The theme switch: light or dark, saved in `app\config.json`.
- Hover a line: shows which label or link it stands for.
- Empty state: no items yet gives one instruction — "drop a file in items\".

## 8. What "working" means

The app is good only if this test passes on your own files:

1. Drop 20 real files in.
2. Label them in under 10 minutes.
3. Tell an agent: "I am on task 3 of project A. Get me what I need."
4. Check whether it received the right 2–4 items, with no help from you.
5. Let it edit one file and check off one task.
6. Read the log: how many tokens did the pack cost, and can you undo the edit?

Number 6 is the whole point. If a pack costs more than 2000 tokens for a simple task, the sorting is wrong, not the app.

## 9. Still open

- **Folder location.** Decided: a second drive, `D:\SecondBrain`. The app must still ask on first run, because a drive letter can change.
- **Default detail cap.** 1500 tokens is my guess, not a measurement. Tune it after the first real test.
