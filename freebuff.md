# Second Brain — handoff for the next conversation

Written 13 December 2026, at the end of v1, to start v2 with a fresh context.
Read this file first. It says where v1 stands and how to work in this repo.

## Where v1 stands

- **v1.0.0 is finished.** One file, `D:\SecondBrain\SecondBrain.exe` (11.5 MB).
- 51 Go tests pass. `go vet` is clean. The page script passes `node --check`.
- At the time of writing: 6 items, 3 plans (stage-3-tests 9/9, stage-4-tests 11/11,
  stage-5-tests 5/5), cap 1500 tokens, theme light.
- All 14 features in `app-spec.md` are in. `build-plan.md` and `items/build-plan.md` say
  "v1 is finished" and Stages 1–5 are marked DONE.
- The app is **not running** as this was written. See "Run it".
- There is no git repository. Every change is in the files; there are no commits or branches.

## Read these first

| File | What it is |
| --- | --- |
| `app-spec.md` (item) | The contract: F1–F14, the three traps, "done means". The spec wins over any other doc. |
| `build-plan.md` (root) and `items/build-plan.md` | 7 stages, what was built, tests, v1 finished. Same body; the item copy has the label header and is the one the app sees. |
| `README.md` | The user's page: start, stop, layout, undo, MCP, Obsidian, backup. |
| `items/stage-3-tests.md`, `stage-4-tests.md`, `stage-5-tests.md` | The checklists. All tasks checked. |

`items/handoff-brief.md` is the old brief from before Stage 1. It is history, not a plan.

## Rules that must not change

- One `.exe`. Go, standard library. No installer, no runtime, no auto-update.
- The network is localhost only. No accounts, no telemetry.
- **The three traps:** never move a file; never cut a title to fit the cap; never
  overwrite a file without saving a version first.
- Labels live in a header at the top of `.md`, `.txt`, `.markdown`, `.text` and
  extensionless files. Other file types keep labels in `index.json` only.
- `from` is `me` or `agent`.
- Undo is one button in the top bar. One press = one change, and the button names
  the change it will put back.
- Reply to the user in their language, in brief and simple English. Ask when a
  decision is needed. Do not guess.

## Build

```bash
cd D:/SecondBrain/.build/src
export GOROOT="D:/SecondBrain/.build/go" GOCACHE="D:/SecondBrain/.build/cache" GOPATH="D:/SecondBrain/.build/gopath" CGO_ENABLED=0
../go/bin/go.exe vet ./...
../go/bin/go.exe test ./...                 # 51 tests, about 2 s
../go/bin/go.exe build -trimpath -ldflags "-s -w" -o ../../SecondBrain.exe .
```

- One test: `../go/bin/go.exe test -run TestVersionsAndRestore -v ./...`
- Check the page script: `awk '/^<script>$/{f=1;next} /^<\/script>$/{f=0} f' page.html > /tmp/page.js && node --check /tmp/page.js`
- The toolchain lives in `.build/go`; it is not on PATH. `GOCACHE` is about 480 MB and
  can be deleted (the next build is slower).
- The exe is 11.5 MB because the o200k token table (3.6 MB) is embedded.
- Windows locks the running exe. Stop the app before a build:
  `ps -W | grep -i secondbrain`, then `kill <pid>`, or close the black window.

## Run it

```
D:\SecondBrain\Start Second Brain.lnk        target: SecondBrain.exe, workdir D:\SecondBrain,
                                             icon: app\second-brain.ico, no arguments
SecondBrain.exe                              server + browser at http://127.0.0.1:7777/
SecondBrain.exe --no-open                    no browser (use this from a background shell)
SecondBrain.exe --mcp                        MCP on stdin/stdout
SecondBrain.exe --folder D:\Other            use another data folder for this run
SecondBrain.exe --port 7788                  another port for this run
```

- Only one copy may write a folder. A second start finds the first (ports 7777–7790)
  and just opens it.
- `--mcp` starts the page too, so one process owns the folder. When a copy already runs,
  tool calls are proxied to it over `POST /api/tool`.
- The agent door refuses a copy that reports another version or serves another folder
  (`checkRunning` in `mcp.go`). This is why a stale copy can never answer for a new build.
  When behavior changes, bump `appVersion` (`main.go:23`) and stop the open copy.
- Never bind `0.0.0.0`.

## Code map (`.build/src`, 6,793 lines)

| File | Lines | Owns |
| --- | --- | --- |
| `store.go` | 1848 | config, open, scan, header parse/write, index, log, undo engine, versions, restore, archive, theme, `State` |
| `page.html` | 957 | the whole screen: plans, SVG map, item panel, history, theme, keys; polls `/api/state` every 2 s |
| `pack.go` | 943 | the 16 MCP tools, pack builder, label rules, `slugName`, `toolList` |
| `plan.go` | 475 | `Plan`/`Task`, plan mutations, `clonePlan`, plan tools |
| `token.go` | 314 | exact o200k_base counting; vocabulary in `data/o200k_base.tiktoken` |
| `server.go` | 264 | the HTTP handlers |
| `mcp.go` | 251 | stdio JSON-RPC, proxy to the running copy, version and folder guards |
| `main.go` | 182 | flags, single instance, banner, `appVersion = "1.0.0"` |
| `page.go` | 19 | `//go:embed page.html` |

Tests: `store_test.go` 530, `plan_test.go` 344, `undo_test.go` 304, `pack_test.go` 192,
`door_test.go` 109, `token_test.go` 61. They use temp folders (`newStore(t)`), no network.

## Data on disk

```
D:\SecondBrain\
  SecondBrain.exe, Start Second Brain.lnk, README.md, freebuff.md
  items\                 flat. The user drops files here. The app never moves them.
  app\
    config.json          folder, port, cap, theme
    index.json           items, labels, lists, plans
    index.prev.json      the index before the last save (automatic backup)
    undo.json            50 steps at most, about 90 KB now
    log.jsonl            one line per change (about 170 lines now)
    shadow\              the last bytes the app read, to spot edits made outside
    tmp\                 staging for atomic writes
    .versions\<item>\<stamp>-<kind>.<ext>    older copies, hidden from Obsidian
    second-brain.ico
  .build\                source, Go toolchain, cache, icon generator, screenshots
```

- Header keys, in this order: `project`, `kind`, `area`, `stage`, `from`, `link`.
- Version names: `20261212-175337.000-edit.md`. Kinds: `edit`, `label`, `undo`, `delete`,
  `external`, `before-restore`, `undo-file`, `undo-plan-create`. (The log also has a
  `before-undo` action: the bytes it saves are an `external` copy.) A `-1` suffix appears
  when two copies land in the same millisecond.
- Default lists: kind note/spec/plan/design/code/doc/link/meeting/decision/question/asset;
  area ui/logic/data/copy/testing/setup; stage idea/draft/agreed/built/parked; from me/agent;
  project starts empty. The page can add values with the `+` buttons (`/api/list/add`).
- `index.json` holds the lists, the plans and a copy of each item's labels. For a text
  file the header is the real label store; a scan copies it into the index. Never hand-edit
  `index.json` while the app runs. `index.prev.json` is there if a save goes wrong.
- A plan's tasks live only in `index.json` under `plans`. The plan note is human text and
  is never rewritten: checking a task changes the record, not the file.
- Archive sets `stage: parked`; Unpark sets `draft`.

## Undo model

Seven step kinds: `label`, `edit`, `external`, `file`, `delete`, `plan`, `plan-create`.

- `Undo()` pops the step **before** it runs. A step that can never work is dropped and the
  press stops with an error: it never falls through to an older change. A real error puts
  the step back.
- An edit made outside the app becomes an `external` step: the scan sees bytes that differ
  from the shadow, saves the shadow as a copy, and names the change "outside edit".
- `restoreVersion` (undo of an edit) saves the bytes on disk first if they differ from the
  index hash. Trap 3 holds even here.
- Delete saves a full copy and the plan record; undo brings both back.
- Each plan change stores a `clonePlan` before the change. `plan-create` stores the name
  only: undo removes the new plan and its note.
- Restore (`/api/restore`) saves a `before-restore` copy, writes the old bytes, and pushes
  an `edit` step, or a `file` step when the item was missing. History lists up to 60 copies;
  the agent tool lists 10.
- Editing a file under `items\` from the shell creates a real "outside edit" step. That is
  normal. The root `build-plan.md`, `README.md` and `freebuff.md` are not items, so editing
  them makes no step. If Undo names `outside edit of build-plan.md`, it is the item copy
  (`items\build-plan.md`) and History has the copies.

## HTTP API and the agent door

- `GET /api/ping`, `/api/state`, `/api/item?name=`, `/api/versions?name=`
- `POST /api/label`, `/api/undo`, `/api/rescan`, `/api/list/add`, `/api/forget`, `/api/delete`,
  `/api/folder`, `/api/archive`, `/api/restore`, `/api/theme`, `/api/tool`
- `/` serves the one page.
- A tool call from a shell:
  `curl -s -X POST -H 'Content-Type: application/json' -d '{"name":"ask_for_pack","args":{"project":"second-brain","need":"review the map"}}' http://127.0.0.1:7777/api/tool`
- 16 tools: `list_labels`, `list_projects`, `list_plans`, `get_plan`, `create_plan`,
  `add_task`, `start_task`, `check_task`, `remove_task`, `report_progress`, `ask_for_pack`,
  `read_items`, `read_item_versions`, `file_item`, `update_item`, `label_item`.
- A pack: `{project, need, labels, cap, plan, task}`. Full text for the declared, project
  and high-score items; a title (or a title and one line) for the related items that do not
  fit; a count of the unrelated ones that are left out; never text for a parked item. Cap
  defaults to `config.cap` (1500), floor 100, most 50000. Task items go first.
- MCP: JSON-RPC 2.0, one JSON object per line on stdin/stdout; `initialize`, `ping`,
  `tools/list`, `tools/call`. It writes nothing else to stdout.

## Tests

`store_test.go` covers scan, the header round trip, labels, links, versions, restore, external
edits and forget. `undo_test.go` covers plan undo, delete that restores tasks, the outside
edit, archive, theme, first-run config, and `TestStateCarriesPlansAndUndoText`. `plan_test.go`
has the 11 plan checks, including `TestAgentSession`. `pack_test.go` covers the pack shape,
layers and cap. `door_test.go` covers `checkRunning` (version and folder), the undo of a filed
note, an off-list label, and the path after a restart. `token_test.go` has the o200k counts.

## Known gaps and debt (v2 work)

- `page.html` (957 lines) and `store.go` (1848) are too big. Split them **before** the next
  big feature: map/plans/editor, and watch/undo/versions.
- `LastUndoText`/`lastUndo` exist only for the toast; `Undo()` already knows the step label.
- `undo.json` is about 90 KB at 50 steps because each plan step stores a full plan copy.
- No drag and drop into the empty panel. This was promised in the Stage 4 plan and allowed
  to come later.
- No search, no quick capture, no "today" view.
- One folder only.
- Images and PDFs get labels only; no text goes into a pack.
- The page polls every 2 s. No server push.

## v2 shortlist (from the end of the v1 conversation, none built)

**Daily use**
1. Drag and drop files into the empty item panel: the app files them, adds a header and
   pre-fills labels from the name.
2. Quick capture: a global hotkey opens one box, you type, it is filed, the box closes.
3. `Ctrl+K` palette: jump to an item, file unsorted items, run a tool.
4. Today: active tasks, open plans, missing items, last changes on one screen.

**The agent side**
5. Pack feedback: log which files the agent read per pack and whether the pack was enough.
   Tune labels and the cap from evidence.
6. Session undo: one button that undoes everything an agent session did.
7. MCP prompts and resources: a prompt like "start work on plan X", the pack as a resource.
8. Images and PDFs: labels in the index, so packs can mention them. Text from a scan (OCR)
   needs a library or an outside program; the rules forbid both, so it needs a decision.

**Under the hood**
9. Split the two big files (see gaps).
10. Cheaper undo steps: store a plan diff, not a full copy.
11. Trash and backup: a bin that is a label or a flag, never a folder move (trap 1), and
    a one-click zip of `items\` and `app\`.
12. More than one folder: work and personal in one brain, with a project prefix.

Recommended order: 1 (drag and drop), then 5 (pack feedback), then 9 (the split).
Track the chosen idea as tasks in one `v2-plan` item, so the app shows progress and Undo
covers each step.

## How this project works

- Small stages, each with a task list in `items/<stage>-tests.md`. Check the tasks as you go.
- Show evidence: a command output or a screenshot, then stop and ask.
- `items/build-plan.md` is the truth. After a stage closes, refresh the root copy (same
  body, no header).
- Plain text style: no emoji. The docs already use em dashes, and the UI uses `·` and `✓`.
  The UI is quiet: light by default, dark on request.
- The user reads the docs as the product. Keep `README.md` true.
- Do not add a dependency, a service, a page or a setting that the user did not ask for.
- The user's context was long. This file exists so v2 starts clean: do not re-open v1
  decisions unless something is actually wrong.

## First steps for the next conversation

1. `curl -s http://127.0.0.1:7777/api/ping`. If it is empty, start the app with `--no-open`.
2. Read `app-spec.md` and `build-plan.md`. Skim `README.md`.
3. Ask the user which v2 theme comes first; recommend drag and drop, then pack feedback,
   then the file split.
4. Write the stage plan as a new item, add the tasks with `add_task`, and work in small steps.
