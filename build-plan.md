# Build plan — version 1

Follows [app-spec.md](app-spec.md), second pass. Seven steps: 0, 0.5, then 1 to 5. Each step ends with something you can look at, and a question for you.

**v1 is finished.** All seven steps are done, the fourteen features in the spec are in, and the exe is version 1.0.0.

The rule for the order: **the pack comes before the pictures.** A beautiful map over a broken pack is a waste of both our time.

---

## Stage 0 — Choose the toolchain — DONE

Goal: one Windows `.exe`, nothing for you to install, no packages to download later.

Result: **Go**, screen built inside the same file. Tested here with a small probe program.

- Windows `.exe`: **5.9 MB**. One file. No runtime, no installer, no packages.
- The Linux build of the same code served its page correctly in a browser request.
- The Windows build was made here, but it was **not opened on Windows**. That is the one thing I cannot do.
- A toolchain had to be installed here (68 MB download, my side, once). Not your side.

## Stage 0.5 — Prepare your computer — DO THIS BEFORE ANY CODE

Goal: find out now if something is missing on your computer, not at Stage 5.

The coding tool sends you a short list of steps, in plain words, with the exact words you see on your screen. It then **waits for your yes** before it writes any code. If a step needs an administrator password, it says so and says why.

What it must check with you:

- **Windows 10 or 11, 64-bit.** Ask you, do not assume.
- **The folder.** `D:\SecondBrain` exists and is empty, with about 1 GB free. If your `D:` drive does not exist, pick a folder now. This is the one thing that is painful to change later.
- **A browser.** Edge is enough.
- **Your agent client.** One question to settle: can it start a local program, and how? If yes, we write the start command for it. If no, you use the page by hand at first.
- **Running a file Windows does not know.** The first start shows a warning. You click **More info**, then **Run anyway**. Your antivirus may also ask once. Tell you this before it happens, so it is not a surprise.
- **Where the `.exe` goes.** At the top of the data folder, next to `items\`, so the program and your files stay together.

What you do **not** install: Go, Node, Python, Git, a database, or a setup program. The build happens on the tool's side and arrives as one `.exe`.

**You check:** the folder is there and empty, you have an answer about your agent client, and you know what the warning looks like.

## Stage 1 — The spine: folder, index, labels, undo — DONE

- Watch `items\`, notice new files.
- Save labels in the file header and in `index.json`.
- One bare page: a list of items, a label editor, an undo button.
- Delete: one confirm, a full copy in `app\.versions\`, then the file and its index entry go. Undo puts it back.
- `kind: plan` added to the list.

**Proves:** you can file things by hand, and nothing is lost.
**You check:** drop 10 real files, label them, undo twice.

## Stage 2 — The agent door — DONE

- Read tools and `file_item`, `label_item`.
- The layered pack (F6) and the cap rule (F7).
- A parked item (`stage: parked`) sends no text; its title is counted.
- The log starts filling.

**Proves:** the point of the whole app. An agent asks, and gets a small, correct pack.

**Built.** Read tools `list_labels`, `list_projects`, `ask_for_pack`, `read_items`, `read_item_versions`; write tools `file_item` and `label_item`. The three layers, the cap, parked text kept out, and a real o200k token counter inside the exe. `SecondBrain.exe --mcp` speaks MCP on stdin and starts the page too. When a copy already runs, the second copy sends its calls to the first, so one process writes the folder.

**You check:** add `D:\SecondBrain\SecondBrain.exe --mcp` as an MCP server, ask for a pack, then read `app\log.jsonl` and look at the token count. Set one brief to `stage: draft` first: all three are parked, so a pack sends no text.

This is the checkpoint that matters. If the pack is wrong here, later stages are decoration.

## Stage 3 — Plans and tasks — DONE

- Many plans. Tasks. `start_task`, `check_task`, `report_progress`.
- Edit and version tools (`update_item`, `read_item_versions`).

**Proves:** the folder stays alive while an agent works, and you can undo any of it.

**Built.** `create_plan`, `add_task`, `start_task`, `check_task`, `report_progress`, `get_plan`, `list_plans`, and `update_item` (replace or append; the header is kept; a full copy is saved; Undo restores the file byte for byte). A plan is a normal `kind: plan` note plus a record in `app\index.json`. Tasks keep their order and are found by number, id or words. `ask_for_pack` takes a plan and a task, and puts that task's items first, with the reason `declared by t3`.

**Tests.** Eight tasks in the plan `stage-3-tests.md`, run in order and checked as each one passed: the plan tools, task matching, edit with exact undo, append, binary refusal, one full agent session, a restart, and the whole suite.

**You check:** ask an agent to make a plan, add tasks that name their items, start one and ask for its pack, then edit a note and undo it. The plan's own note shows the plan text; the tasks live in the record and appear on the screen in Stage 4.

## Stage 4 — The screen — DONE

- Three columns. Two dropdowns that re-arrange the map.
- The map itself. Click to filter. Label chips. History view. Unsorted count.
- Archive button: sets `stage: parked`.
- Dark mode: two palettes, saved in `config.json`.
- Progress bars per plan, with the `kind: plan` items behind them.

**Proves:** you can see and fix the sorting without reading any files.

**Built.** Three columns: plans with progress bars and tasks, the map, and the item panel. The map groups by project, then sorts by kind; two dropdowns re-arrange it. Click a task and the map keeps only the items that task needs. One Undo button in the top bar names the change it will put back. Plan actions are undoable too: new plan, add, start, check, reopen, remove, note. An edit made outside the app (Obsidian, Notepad) is now an undo step of its own, and the old copy is kept before anything else. Archive sets `stage: parked`; Unpark sets `draft`. Dark mode is one button, saved in `app\config.json`. The item panel has **History**: every saved copy of that file, newest first, with **Restore** for any of them. The copy it replaces is saved first, and the restore can be undone.

**Tests.** Eleven tasks in `stage-4-tests.md`, all checked in order: seven Go tests (plan undo, new-plan undo, remove_task undo, delete restores the tasks, outside edit undo, archive hides text, theme saved), three screen checks (three columns and the map, one Undo button, dark mode stays after a reload), and History with Restore (`TestVersionsAndRestore`, `TestRestoreBringsLabelsBack`).

**You check:** open the page and click a task: the map dims to the items it needs. Change a label, then press Undo once. Then edit a note in Obsidian and press Undo: the old text comes back.

## Stage 5 — Windows package — DONE

- One `.exe`. A shortcut that starts it and opens the page.
- A one-page README: where the folder is, how to start, how to stop.

**Proves:** you can use it without me.

**Built.** `Start Second Brain.lnk` runs the exe from its folder and uses a new app icon (`app\second-brain.ico`, made with the same three points as the map). `README.md` is one page: start, stop, the folder layout, undo, agents, Obsidian, troubleshooting, backup. A new folder now writes `app\config.json` at once, so the cap, the port and the theme are there to change by hand. The item panel closes with the × or Esc (it asks first if a label choice is not filed) and leaves an empty panel, where drag and drop will go. The exe says 1.0.0.

**Tests.** `stage-5-tests.md` has five tasks: the exe reports its version (that was 0.5.0 then; it is 1.0.0 now); a clean temp folder starts and writes `items\`, `app\` and `config.json`; the item panel clears with × and Esc; the shortcut's target, working folder and icon read back; the README covers start, stop and the layout. All five checked.

**You check:** double-click `Start Second Brain.lnk`, use the page, then close the black window to stop.

---

## What I cannot test, and will say so each time

- The Windows `.exe` itself. I can build it. I cannot open it on Windows. Expect one or two rounds of "it does not start" before it is right.
- How your agent client starts a local program. Freebuff Code first, since that is what you use.

## Settled

- **Folder:** a second drive, `D:\SecondBrain`. The app asks on first run and remembers, because a drive letter can change.
- **Who builds:** the coding tool, not this chat. This plan is the brief for it.

## Known unknowns

- **The cap.** 1500 tokens of detail is still a guess. The first pack on your real files is the measurement. After that, change `cap` in `app\config.json`.
- **Label quality.** Every bad pack traces back to a missing or wrong label. The map and the log exist to make that visible fast.

## v1 — finished

All fourteen features from the spec are in: watch, label, undo, the read and write doors, the layered pack, the cap, versions and restore (page and agent), plans, the map, the log, delete, archive and dark mode. The shortcut and the README finish the package. The tests are in `stage-3-tests.md`, `stage-4-tests.md` and `stage-5-tests.md`, and the whole Go suite passes.
