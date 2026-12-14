# Second Brain — handoff for the next conversation

Written 13 December 2026, after v2.1. Read this file first.

## Where v2 stands

- **v2.1.0 is built.** One file: `D:\SecondBrain\SecondBrain.exe` (12 MB). The v2 page was checked in the local Chromium; the 2.1 page buttons were run there (plan made and removed; the note stayed).
- **v2.1.0 adds** plans from the page, `remove_plan`, and `add_label_value`. The exe says 2.1.0 on `/api/ping`.
- **62 Go tests pass** in about 3 s. `go vet` and `gofmt` are clean. Seven JS files pass `node --check`.
- After the cleanup: 2 items (`app-spec.md`, `build-plan.md`), 0 plans, 0 unsorted, cap 1500, light theme. The app runs on 7777.
- **Local git has the v1, v2 and audit-fix commits** (`git log`). There is **no remote**, and nothing was pushed.
- v1 records are in `archive\v1\`. The v1 exe is in `.build\v1\SecondBrain-1.0.0.exe`. The v1 snapshot is at `D:\Backups\SecondBrain-1.0.0.zip`.
- The **20-file gate is still open**. 25 real files were filed and packed on 13 December; a general need gave the wrong items (`items\build-plan.md`). The cap is still a guess.
- The store split is done: `watch.go` 160, `labels.go` 531, `undo.go` 203, `versions.go` 269; `store.go` is 760. The page split is done too.

## Read these first

| File | What it is |
| --- | --- |
| `items\app-spec.md` | The v2 contract. F15 to F25, the rules, "working means". The spec wins. |
| `items\build-plan.md` | v2 stages, evidence, what could not be tested, known gaps. |
| `archive\v2\v2-plan.md` | The v2 tracker: 10 stage tasks. History. |
| `archive\v2\v2-stage-all-tests.md` | The v2 checked and open boxes. History. |
| `README.md` | The user page: start, drop, edit, palette, Today, settings. |
| `archive\v1\` | v1 spec, plan, briefs, checklists, screenshots. History, not a plan. |

## Rules that must not change

- One `.exe`. Go, standard library. No installer, runtime, auto-update, account or telemetry.
- Localhost only. No network call leaves the computer.
- **The three traps:** never move a file; never cut a title to fit the cap; never overwrite without saving a version first.
- Files never move. Sorting is labels.
- Labels live in a header at the top of `.md`, `.txt`, `.markdown`, `.text` and extensionless files. Other types keep labels in `index.json`.
- `from` is `me` or `agent`.
- Undo is one button in the top bar. One press = one change, and the button names it.
- The app writes the body only on **Save text** in the page, or `update_item` from an agent. Every write is versioned.
- Reply to the user in their language, brief and simple. Ask when a decision is needed. Do not guess.

## Build

```bash
cd D:/SecondBrain/.build/src
export GOROOT="D:/SecondBrain/.build/go" GOCACHE="D:/SecondBrain/.build/cache" GOPATH="D:/SecondBrain/.build/gopath" CGO_ENABLED=0
../go/bin/go.exe vet ./...
../go/bin/go.exe test ./...                 # 62 tests, about 3 s
../go/bin/go.exe build -trimpath -ldflags "-s -w" -o ../../SecondBrain.exe .
```

- One test: `../go/bin/go.exe test -run TestPackHasIDAndFeedback -v ./...`
- Check every page script: `for f in web/*.js; do node --check "$f" || break; done`
- Windows locks the running exe. Stop the app before a build: `ps -W | grep -i secondbrain`, then `kill <pid>`, or close the black window.
- The exe is 12 MB because the o200k table (3.6 MB) and the split web files are embedded.

## Run

```
D:\SecondBrain\Start Second Brain.lnk     target: SecondBrain.exe, workdir D:\SecondBrain
SecondBrain.exe                           server + browser at http://127.0.0.1:7777/
SecondBrain.exe --no-open                 no browser
SecondBrain.exe --mcp                     MCP on stdin/stdout
SecondBrain.exe --folder D:\Other         another data folder for this run
SecondBrain.exe --port 7788               another port for this run
```

- Only one copy writes a folder. A second start finds the first and opens it.
- `--mcp` starts the page too. When a copy runs, tool calls go to it over `POST /api/tool`.
- The agent door refuses a copy with another version or folder (`checkRunning`). Bump `appVersion` (`main.go:23`) when behavior changes, and stop the old copy.
- Never bind `0.0.0.0`.

## Code map (`.build/src`, about 9,200 lines)

| File | Lines | Owns |
| --- | --- | --- |
| `store.go` | 768 | open, index, config, state, page edit, plans glue |
| `labels.go` | 531 | header parse/write, label validation, apply |
| `watch.go` | 160 | scan, read, shadow, decode |
| `undo.go` | 223 | the 50-step stack, Undo, plan undo |
| `versions.go` | 269 | saved copies, restore, delete |
| `pack.go` | 1020 | 19 tools, pack builder, layers, labels line, `slugName` |
| `features.go` | 632 | drop/create, page edit, search, settings, dismiss, feedback, health, backup |
| `web/map.js` | 473 | node chips, project stripe, pan/zoom, pins, isolate, radial ring, orbit |
| `server.go` | 504 | HTTP handlers, drop, update, search, config, events, backup, health |
| `plan.go` | 536 | plans, tasks, plan tools, page plan create/remove |
| `web/item.js` | 380 | item panel, editor, history, used-by, 64 KB guard |
| `web/keys.js` | 371 | keyboard, Ctrl+K, settings, boot, events, 2 s poll |
| `web/page.css` | 300 | the whole palette, light and dark |
| `mcp.go` | 251 | stdio JSON-RPC, proxy, version/folder guard |
| `web/core.js` | 203 | state, top bar, refresh, drop |
| `main.go` | 182 | flags, single instance, banner, `appVersion = "2.1.0"` |
| `web/today.js` | 146 | Today dashboard |
| `page.html` | 126 | the shell: markup and script tags |
| `web/plans.js` | 175 | plan column, progress, hide/show, make/remove |
| `page.go` | 35 | `//go:embed page.html web/*`, `/ui/` |
| `events.go` | 43 | server-sent event hub |
| `token.go` | 313 | exact o200k counting; `data/o200k_base.tiktoken` |

Tests: `store_test.go` 530, `plan_test.go` 344, `undo_test.go` 304, `v2_test.go` 301, `pack_test.go` 192, `door_test.go` 109, `token_test.go` 61. They use temp folders (`newStore(t)`), no network.

## Data on disk

```
D:\SecondBrain\
  SecondBrain.exe, Start Second Brain.lnk, README.md, freebuff.md
  archive\v1\                 v1 records and screenshots. Not items.
  backups\                    zips from Settings. Not items.
  items\                      flat. 2 live items now.
  app\
    config.json               folder, port, cap, theme, hideDone
    index.json                items, labels, lists, plans, dismissed
    index.prev.json           the index before the last save
    undo.json                 50 steps at most
    log.jsonl                 one line per change; packs have ids and verdicts
    .versions\<item>\<stamp>-<kind>.<ext>
    shadow\, tmp\
```

- Header keys, in order: `project`, `kind`, `area`, `stage`, `from`, `link`.
- Version kinds: `edit`, `label`, `undo`, `delete`, `external`, `before-restore`, `undo-file`, `undo-plan-create`, `plan-remove`, `create`, `drop`, `note-create`.
- Lists: kind note/spec/plan/design/code/doc/link/meeting/decision/question/asset; area ui/logic/data/copy/testing/setup; stage idea/draft/agreed/built/parked; from me/agent; project starts empty.
- A plan's tasks live only in `index.json` under `plans`. The note is human text. Checking a task changes the record, not the file.
- Archive sets `stage: parked`; Unpark sets `draft`.
- Delete saves a full copy, removes the file and the record, and Undo restores both.
- A dropped file is **copied** into `items\`; the original is untouched.

## Undo

Kinds: `label`, `edit`, `external`, `file`, `create`, `delete`, `plan`, `plan-create`, `plan-remove`.

- `Undo()` pops the step **before** it runs. A stale step is dropped and the press stops; it never falls through to an older change.
- An outside edit is an `external` step: the scan sees different bytes, saves the shadow, and names it "outside edit".
- Restore saves the bytes on disk first. Trap 3 holds there too.
- Delete saves the file and the plan record.
- Each plan change stores a full `clonePlan` before it. `plan-create` stores the name only. `plan-remove` stores the record and the item's labels; undo puts both back.
- Dismissing a plan is a `plan` step. Undo shows it again.
- `undo.json` is about 91 KB at 50 steps. Cheaper diffs are deferred.

## HTTP API

`GET /api/ping`, `/api/state`, `/api/item?name=`, `/api/versions?name=`, `/api/search?q=`, `/api/health`, `/api/events`

`POST /api/label`, `/api/undo`, `/api/rescan`, `/api/list/add`, `/api/forget`, `/api/delete`, `/api/folder`, `/api/archive`, `/api/restore`, `/api/theme`, `/api/drop`, `/api/update`, `/api/new`, `/api/config`, `/api/plan/dismiss`, `/api/plan/new`, `/api/plan/remove`, `/api/backup`, `/api/tool`

`/` serves the shell. `/ui/` serves the embedded page files.

A tool call from a shell:

```bash
curl -s -X POST -H 'Content-Type: application/json' \
  -d '{"name":"ask_for_pack","args":{"project":"second-brain","need":"review the map"}}' \
  http://127.0.0.1:7777/api/tool
```

19 tools: `list_labels`, `add_label_value`, `list_projects`, `list_plans`, `get_plan`, `create_plan`, `remove_plan`, `add_task`, `start_task`, `check_task`, `remove_task`, `report_progress`, `ask_for_pack`, **`pack_feedback`**, `read_items`, `read_item_versions`, `file_item`, `update_item`, `label_item`.

A pack: `{project, need, labels, cap, plan, task}`. Full text for declared/project/high-score items; title and one line for layer 2; title only for layer 3; parked items never send text. Cap floor 100, most 50000. The head prints the pack id. The log names the items per layer.

`pack_feedback {pack, enough, missing, note}` writes one log line and never edits a file.

## Tests

- `store_test.go`: scan, header round trip, labels, links, versions, restore, external edits, forget.
- `undo_test.go`: plan undo, delete restores tasks, outside edit, archive, theme, first run, state.
- `plan_test.go`: 11 plan checks, including one agent session.
- `pack_test.go`: pack shape, layers, cap.
- `door_test.go`: version and folder guard, undo of a filed note, off-list label, restart.
- `token_test.go`: o200k counts.
- `v2_test.go`: drop and undo, page edit and header, search, dismiss and undo, pack id and feedback, settings and health, backup zip, new note and state, user plan create/remove, agent `remove_plan` and `add_label_value`.

## v2.1 and v3

Built in 2.1: plans from the page, `remove_plan`, `add_label_value`.

Still not built:

- v2.1: MCP prompts (`start_work`) and resources; image/PDF preview from `/api/raw`; a text sidecar in `app\text\` (no OCR engine); a trash view; undo of one agent run; a global hotkey (Windows API).
- v3: more than one folder. The project label already splits work and personal.

## Known gaps

1. **The 20-file test ran on 25 files and failed a general need.** A task-sized pack needs a plan whose task declares items. The details are in `items\build-plan.md`; the cap measurement is still open.
2. **The map has not seen 100 items.** A real Explorer drag and pins after a reload are open.
3. **An event under 1 s and a Windows double-click** are still unmeasured. The page stacks to one column below its width breakpoint; the three-column layout needs a wide window. The list is in `archive\v2\v2-stage-all-tests.md`.

## How this project works

- Small stages, each with a checklist in `items\` or `archive\`. Check the boxes as you go.
- Show evidence: a command output or a screenshot, then stop and ask.
- `items\build-plan.md` is the truth. `freebuff.md` is the brief. `archive\` is history.
- Plain text style: no emoji. The UI uses `·` and `✓`.
- The user reads the docs as the product. Keep `README.md` true.
- Do not add a dependency, a service, a page or a setting the user did not ask for.

## First steps for the next conversation

1. `curl -s http://127.0.0.1:7777/api/ping`. If empty, start `SecondBrain.exe --no-open`.
2. Read `items\app-spec.md` and `items\build-plan.md`. Skim `archive\v2\v2-stage-all-tests.md`.
3. Run a task-sized pack with a plan that declares items. Record the tokens and feedback; the 25-file run is in the build plan.
4. Set the cap from the Packs table. Do not auto-tune it.
5. Commit only when a stage is checked. Do not push: there is no remote, and the user has not asked.
