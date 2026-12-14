# Second Brain — handoff for the next conversation

Written 14 December 2026, after v3.0.0 and the new node map. Read this file first.

## Where v3 stands

- **v3.0.0 is built.** One file: `D:\SecondBrain\SecondBrain.exe` (12.4 MB). It opens its own WebView2 window; the browser is the fallback.
- **Multi-folder works.** `app\folders.json` lists the folders. Each folder is a full brain. The v2 folder migrated with no file move: 5 items and 1 plan stayed.
- **One global Undo.** `app\undo-all.json` holds the 50 steps; each step names its folder. The old `app\undo.json` became `undo.v2.json`.
- **71 Go tests pass** in about 3 s. `go vet`, `gofmt` and six `node --check` runs are clean.
- **The live copy test** had two folders, a scoped pack, a cross-folder Undo, and one zip backup. No file was lost.
- **The page UI was seen in the preview.** Two folders switched; task check, Undo, remove and Undo worked; Settings showed both folder rows; the pack preview returned 227 tokens. A real preview click did not open Settings, but a script click did; this looks like the preview window, not the page.
- **The node map is built.** It is one dark constellation per first sort value (project by default), with a node for each second sort value (kind by default). A click goes in a layer: the first two sorts, then the labels that are left, then files. The default order is project, kind, area, stage. Breadcrumb, Back, Backspace, pan, zoom and Fit work. A 34-file, three-project test showed four clusters; an eight-kind test showed eight. The real 5-item folder showed one project cluster and the full four-layer path to `app-spec.md`.
- **`gh` is installed and logged in.** `C:\Program Files\GitHub CLI\gh.exe` reports 2.106.1 and is logged in as `Yolodude343`. The token has `gist`, `repo` and `workflow`; it lacks `read:org`, so `gh` shows a warning. The release does not need that scope. The release is public at https://github.com/Yolodude343/SecondBrain/releases/tag/v3.0.0. The old history is in the private archive `Yolodude343/SecondBrain-private-archive`. The zip was rebuilt after the README fix: 5,384,530 bytes, SHA-256 `ddfc093dbceab9037163e940724115c57bc8be0fa1536ac1527e2a98e15faeb1`. The public zip was unpacked in a clean folder; its exe answered ping 3.0.0 and stopped.
- **The 20-file gate is still open.** A task-sized pack with declared items is needed.

## Read these first

| File | What it is |
| --- | --- |
| `items\app-spec.md` | The contract. §12 is v3. |
| `items\build-plan.md` | v3 stages, evidence, open items. |
| `items\v3-worklog.md` | The build log, kept through the app. |
| `items\v3-app-use-report.md` | What helped and what hindered while using the app. |
| `archive\v2\` | v2 history. |

## Rules that must not change

- One `.exe`. Go. One Windows-only WebView2 library is allowed; no installer, account, telemetry or auto-update.
- Localhost only. No network call leaves the computer.
- **The three traps:** never move a file; never cut a title to fit the cap; never overwrite without saving a version first.
- Files never move. Sorting is labels.
- Labels live in a header at the top of `.md`, `.txt`, `.markdown`, `.text` and extensionless files. Other types keep labels in `index.json`.
- `from` is `me` or `agent`.
- Undo is one button. One press = one change, and the button names it, including its folder.
- The app writes the body only on **Save text** in the page, or `update_item` from an agent. Every write is versioned.
- Reply to the user in their language, brief and simple. Ask when a decision is needed. Do not guess.

## Build

```bash
cd D:/SecondBrain/.build/src
export GOROOT="D:/SecondBrain/.build/go" GOCACHE="D:/SecondBrain/.build/cache" GOPATH="D:/SecondBrain/.build/gopath" CGO_ENABLED=0
../go/bin/go.exe vet ./...
../go/bin/go.exe test ./...                 # 71 tests, about 3 s
../go/bin/go.exe build -trimpath -ldflags "-s -w -H windowsgui" -o ../../SecondBrain.exe .
```

- The `-H windowsgui` flag hides the console. Remove it for a debug build that prints to the console.
- One test: `../go/bin/go.exe test -run TestTwoFoldersStaySeparateAndUndo -v ./...`
- Check every page script: `for f in web/*.js; do node --check "$f" || break; done`
- Windows locks the running exe. Stop the app before a build: `taskkill //F //IM SecondBrain.exe`.
- The exe is 12.4 MB: the o200k table, the split web files, and the embedded WebView2 loader.

## Run

```
D:\SecondBrain\Start Second Brain.lnk     target: SecondBrain.exe, workdir D:\SecondBrain
SecondBrain.exe                           app window + server at http://127.0.0.1:7777/
SecondBrain.exe --browser                 the browser instead of the window
SecondBrain.exe --no-open                 the server only
SecondBrain.exe --mcp                     MCP on stdin/stdout
SecondBrain.exe --folder D:\Other         another folder for this run
SecondBrain.exe --port 7788               another port for this run
```

- Only one copy writes the install folder. A second start opens a window to the first.
- `--mcp` starts the page too. When a copy runs, tool calls go to it over `POST /api/tool`.
- The agent door accepts the active folder or any folder in `folders.json`.
- Bump `appVersion` (`main.go:24`) when behavior changes, and stop the old copy.
- Never bind `0.0.0.0`.

## Code map (`.build/src`, about 10,300 lines)

| File | Lines | Owns |
| --- | --- | --- |
| `manager.go` | 560 | folder list, active folder, global undo, locks, all-folder backup and health |
| `store.go` | 790 | open, index, config, state, page edit, plans glue |
| `labels.go` | 531 | header parse/write, label validation, apply |
| `pack.go` | 1230 | 22 tools, pack builder, handoff, layers, why lines |
| `features.go` | 632 | drop/create, page edit, search, settings, dismiss, feedback, health, backup |
| `plan.go` | 536 | plans, tasks, plan tools, page plan create/remove |
| `server.go` | 610 | HTTP handlers, folders, reveal, drop, update, events, tool |
| `window_windows.go` | 100 | WebView2 window, size, close |
| `mcp.go` | 270 | stdio JSON-RPC, proxy, folder/version guard |
| `main.go` | 200 | flags, single instance, window or browser, log |
| `web/` | 2,706 | the page: core, plans, map, today, item, keys, css |

New files: `manager.go`, `window_windows.go`, `window_other.go`, `dialog_windows.go`, `dialog_other.go`, `lock_windows.go`, `lock_other.go`, `reveal_windows.go`, `reveal_other.go`, `v3_test.go`.

Tests: `store_test.go`, `plan_test.go`, `undo_test.go`, `v2_test.go`, `v3_test.go`, `pack_test.go`, `door_test.go`, `token_test.go`. They use temp folders, no network.

## Data on disk

```
D:\SecondBrain\
  SecondBrain.exe, Start Second Brain.lnk, README.md, freebuff.md
  app\
    config.json             folder, port, cap, theme, hideDone, window size
    folders.json            the folder list and the active folder
    index.json              items, labels, lists, plans
    undo-all.json           one stack for every folder
    undo.v2.json            the v2 undo, kept as a backup
    .owner                  the writer lock (pid, time)
    log.jsonl               one line per change; packs have ids and verdicts
    .versions\<item>\       older copies
    shadow\, tmp\
    webview2\               the window profile; not backed up
  backups\
  items\                    the active folder's files
```

- A second folder is a full brain of its own: `items\`, `app\index.json`, plans, versions, log, `.owner`.
- Header keys, in order: `project`, `kind`, `area`, `stage`, `from`, `link`.
- A plan's tasks live only in `index.json` under `plans`.
- Archive sets `stage: parked`; Unpark sets `draft`.
- Delete saves a full copy, removes the file and the record, and Undo restores both.
- A dropped file is **copied** into the active folder's `items\`; the original is untouched.

## Undo

Kinds: `label`, `edit`, `external`, `file`, `create`, `delete`, `plan`, `plan-create`, `plan-remove`.

- The manager pops one step, finds its folder, and runs it there.
- A stale step is dropped and the press stops; it never falls through to an older change.
- The button label includes the folder name when it is not the active one.

## HTTP API

`GET /api/ping`, `/api/state`, `/api/item?name=`, `/api/versions?name=`, `/api/search?q=`, `/api/health`, `/api/folders`, `/api/events`

`POST /api/label`, `/api/undo`, `/api/rescan`, `/api/list/add`, `/api/forget`, `/api/delete`, `/api/archive`, `/api/restore`, `/api/theme`, `/api/drop`, `/api/update`, `/api/new`, `/api/config`, `/api/plan/dismiss`, `/api/plan/new`, `/api/plan/remove`, `/api/backup`, `/api/reveal`, `/api/tool`, `/api/folder/add`, `/api/folder/forget`, `/api/folder/rename`, `/api/folder/active`

22 tools: `list_folders`, `list_labels`, `add_label_value`, `list_projects`, `list_plans`, `get_plan`, `create_plan`, `remove_plan`, `add_task`, `start_task`, `check_task`, `remove_task`, `report_progress`, `ask_for_pack`, `handoff`, `preview_pack`, `pack_feedback`, `read_items`, `read_item_versions`, `file_item`, `update_item`, `label_item`.

Every tool takes an optional `folder` name or path. The manager routes the call and the active folder is the default.

A tool call from a shell:

```bash
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"name":"handoff","args":{"plan":"v3-build","folder":"D:\\SecondBrain"}}' \
  http://127.0.0.1:7777/api/tool
```

## Tests

- `store_test.go`: scan, header round trip, labels, links, versions, restore, external edits, forget.
- `undo_test.go`: plan undo, delete restores tasks, outside edit, archive, theme, first run, state.
- `plan_test.go`: 11 plan checks, including one agent session.
- `pack_test.go`: pack shape, layers, cap.
- `door_test.go`: version and folder guard, undo of a filed note, off-list label, restart.
- `token_test.go`: o200k counts.
- `v2_test.go`: drop, page edit, search, dismiss, pack id, settings, backup, note, user plan, agent plan/label.
- `v3_test.go`: v2 migration, two folders and cross-folder undo, forget keeps files, backup has every folder, restart, stale lock, handoff, why lines, preview with no log.

## v3 built, and what is open

Built:

- WebView2 window, browser fallback, hidden console, window log, one instance, clean close.
- Multi-folder: add, rename, forget, switch, locks, one global Undo, one backup, health.
- Page folder select, Ctrl+1..9, task add/check/remove, pack preview, Open in Explorer, copy path, `n`/`f`/`u`/`?`.
- Handoff, pack why lines, name/title/label/link matching, preview_pack.
- 71 tests; live migration and two-folder test.

Open:

- **The node map is done.** The user gave four reference images and the hierarchy. The map uses the first sort for its clusters, the second for their nodes, then the labels that are left, then files. The layout was tested with 5 real items and with 34 test items across three projects.
- **Release v3.0.0 is live.** https://github.com/Yolodude343/SecondBrain/releases/tag/v3.0.0. The repo is public. The old history is in the private archive `Yolodude343/SecondBrain-private-archive`. The zip is 5,384,530 bytes, SHA-256 `ddfc093dbceab9037163e940724115c57bc8be0fa1536ac1527e2a98e15faeb1`. The public asset was downloaded and matched.
- **The window size saves on a clean close.** The live test resized to 1200x760, waited, closed, and `app/config.json` held both values. A force-kill does not save.
- **The page UI is checked.** Folder select, Settings folder rows, task check, remove and Undo, and pack preview all worked in the preview tab.
- **The 20-file gate.** A useful pack needs a plan task that declares items. The 25-file run is in `items\build-plan.md`.
- **The 12 changes** are part built. Shipped: decision and question trail, new-since-last-visit marks, plan order with next task, Open in Explorer/copy path, folder health, keys, window size, per-folder locks, global Undo, one backup, and the node map. Not done: bulk label, agent run group, plan filters.
- **The word matcher drops words under 3 letters**, so a label like `ui` cannot match a need word. This is intentional but surprising.

## How this project works

- Small stages, each with a checklist in `items\` or `archive\`. Check the boxes as you go.
- Show evidence: a command output or a screenshot, then stop and ask.
- `items\build-plan.md` is the truth. `freebuff.md` is the brief. `archive\` is history.
- Plain text style: no emoji. The UI uses `·` and `✓`.
- The user reads the docs as the product. Keep `README.md` true.
- Do not add a dependency, a service, a page or a setting the user did not ask for.

## First steps for the next conversation

1. `curl -s http://127.0.0.1:7777/api/ping`. If empty, start `SecondBrain.exe --no-open`.
2. Read `items\app-spec.md`, `items\build-plan.md` and `items\v3-app-use-report.md`.
3. Check the node map in the preview: project clusters, kind nodes, drill to files, Back, breadcrumb, pan and zoom.
4. `gh` is logged in as `Yolodude343`. The v3.0.0 release is live.
5. The v3 plan is 9 of 9. The 20-file gate is still open.
6. Run a task-sized pack on the real 25-file set and close the 20-file gate.
