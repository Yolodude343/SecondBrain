# Second Brain — handoff for the next conversation

Written 18 December 2026, after v4.0.0. Read this file first.

## v4.0.1 — Claude Desktop detection

- Settings → Connect AI now detects Claude Desktop on Windows even before a config file exists. `claudeDesktopInstalled` checks the per-user installer paths (`AnthropicClaude`, `Programs\Claude`, `Programs\claude-desktop`, `Claude\claude.exe`), the Store/MSIX package (`%LOCALAPPDATA%\Packages\Claude_*`, `%LOCALAPPDATA%\Claude-Data\claude_*`, the `WindowsApps` alias) and `%ProgramFiles%\WindowsApps\Claude_*`. A config file or folder still counts as detected.
- Connect creates `%APPDATA%\Claude` when Claude Desktop is installed but the folder is missing, then merges the profile and keeps a `.bak`. It still refuses when Claude Desktop is not detected.
- New test `TestClaudeDesktopDetectionAndConfigFolder` covers empty machines, config folder, Store package/data/alias, per-user installs, Program Files package, folder creation, merge with existing servers and refusal without an install.
- `appVersion = "4.0.1"`, page and README bumped. Tests: 97.

## Where v4 stands

- **One workspace, one agent door.** The install folder is the workspace: `items\` (notes with headers), `rules\` (shared, read-only for agents), `projects\` (project homes; external folders are linked in place), `app\`, `backups\`.
- **Scoped MCP profile.** `SecondBrain.exe --mcp --folder <workspace> --scope <project>`. Scope is fixed for the process. The app refuses every read, edit, label, plan, check and folder argument outside the scope. A project file belongs to the project whose folder holds it; labels never move it into another scope. Handoff, get_plan and list_stale hide out-of-scope item names. Each MCP process gets a session id, and every log entry carries session and scope.
- **Mandatory pack read door.** `ask_for_pack` returns global rules, full text or a marked excerpt up to the cap (100 to 200,000 tokens), and titles for the rest. Every rule is always named, even when the cap leaves no room for its text, so `read_items` can fetch it. `read_items` only tops up items named in the current pack or its declared task, inside a budget of 2× the pack detail cap. Budget spent means a new pack is needed. `search_scope` gives names and one-line snippets only. Real MCP sessions (even unscoped) are gated; the page (`who=me`) is not. `preview_pack` is page-only and refused for scoped or session agents.
- **Edit tools.** `update_item` (up to 8 MB), `apply_patch` (unique old/new edits), `create_file` (inside a project, no hidden/ignored paths), `file_item`, `label_item`, `add_label_value`, 29 tools total. Project and rule frontmatter is plain file text, never stripped or doubled.
- **Checks and verified done.** User registers checks per project in Settings. `run_check` runs only a registered check, never holding the store lock, with timeout and output tail in `app\checks\`. Tasks can carry `check`; `check_task` closes only after exit 0 at the current workspace revision; any edit in the app or on disk (a scan bumps `Rev`) makes the pass stale; `override` needs a non-empty note and is logged.
- **Stale review.** A linked item changed after an item's edit/review, or a manual flag, marks it stale. `list_stale`, `flag_needs_review`, `mark_reviewed`, handoff and Today show it; editing clears it.
- **Agent change review.** Log entries group by session into runs. The Review sheet shows a line diff per file (text and labels), reverts a whole run (restores pre-run copies and labels, deletes created files, pushes Undo steps including one snapshot step for a mixed edit+label item), records a verdict, and stops if a later run changed the same file. A partial revert logs `run-revert-failed`, is not shown as reverted, and can be retried.
- **One-click Connect AI.** Settings → Connect AI shows a pasteable onboarding prompt with the real path and scope, detects Claude Desktop/Cursor/VS Code, merges a JSON MCP config with a `.bak` (Claude Desktop/Cursor), gives snippets for VS Code/Claude Code/Codex, and tests the scoped door.
- **4K.** DPI awareness via `SetProcessDpiAwarenessContext(-4)`, window position/size/maximized saved and clamped to the screen work area, CSS breakpoints for 1440p, 4K and scaled 4K.
- **Page.** Review button and sheet, Settings Projects/Rules/Connect AI, stale banner, task check display and override flow, Today Needs update and Agent changes cards, 8 MB page editor (64 KB cutoff gone), cap max 200,000.

## Source state

- Source root: `D:\SecondBrain\.build\src`. Go toolchain: `.build\go`, module cache `.build\gopath`.
- New files: `workspace.go`, `checks.go`, `tools4.go`, `agentruns.go`, `connect.go`, `server_v4.go`, `v4_test.go`, `web/workspace.js`, `web/runs.js`.
- `appVersion = "4.0.0"`.
- Tests: 96. `v4_test.go` covers projects/rules scanning, scope pack/read gate/refusals, HTTP scoped tool door, apply_patch/create_file/8 MB/100 KB/excerpts, checks/verified tasks/override/revision invalidation, stale review, runs/diff/revert/review, Connect AI onboarding/config merge, page static checks. Audit-pass tests cover page-only preview_pack, project frontmatter keep/apply_patch/save, path-based scope after relabel, scoped handoff/get_plan/list_stale name filtering, mixed label+edit revert and snapshot Undo, external-change revision invalidation, empty override refusal, and rules named under a tiny cap. Old `TestPackStopsAtTheCap` was adapted to the v4 excerpt behavior.

## Build and check

```bash
cd D:/SecondBrain/.build/src
export GOROOT="D:/SecondBrain/.build/go" GOCACHE="D:/SecondBrain/.build/cache" GOPATH="D:/SecondBrain/.build/gopath" CGO_ENABLED=0
../go/bin/go.exe vet ./...
../go/bin/go.exe test ./...
for f in web/*.js; do node --check "$f" || break; done
../go/bin/go.exe build -trimpath -ldflags "-s -w -H windowsgui" -o ../../SecondBrain.exe .
```

- Build the release zip in `dist/SecondBrain-4.0.0-win64.zip` with `SecondBrain.exe`, `README.md`, `Start Second Brain.cmd`.
- `-H windowsgui` hides the console. Stop the app before a build: `taskkill //F //IM SecondBrain.exe`.
- `gh` is installed and logged in as `Yolodude343`. Release is public.

## Run

```
SecondBrain.exe                              app window + server on 127.0.0.1:7777
SecondBrain.exe --browser                    browser instead of the window
SecondBrain.exe --no-open                    server only
SecondBrain.exe --mcp --folder <ws> --scope <project>   scoped agent profile
SecondBrain.exe --mcp                        full-workspace agent profile (still pack-gated reads)
SecondBrain.exe --port 7788                  another port for this run
```

- Only one copy writes the install folder. A second start opens a window to the first.
- `--mcp` starts the page too when no copy runs; otherwise calls go to the open copy over `POST /api/tool`.
- The MCP guard checks app version, workspace path and (when set) that the scope project exists.

## Data on disk

```
<workspace>\
  items\                 notes; labels in the header
  rules\                 global rules; labels in the index
  projects\              optional home for project folders
  app\
    config.json          folder, port, cap, theme, hideDone, window x/y/w/h/maximized
    projects.json        projects, paths, ignores, checks
    index.json           items, labels, lists, plans, rev
    undo-all.json        one undo stack (legacy multi-folder too)
    log.jsonl            log lines with session, scope, rev, afterHash, check, exit
    .versions\<item>\    saved copies
    checks\              check logs
    shadow\, tmp\, webview2\
  backups\
```

- Workspace item names: flat note `name`; rule `rules/<rel>`; project file `<project>/<rel>`.
- Reserved project names: `rules`, `items`, `projects`, `app`, `backups`, `global`, `dist`, `archive`.
- Project paths must not overlap each other or be the workspace/app folder.
- Header-safe files are flat notes only (`.md`, `.markdown`, `.txt`, `.text`, no extension). Project files and rules never get a header written.

## HTTP API (v4 additions)

`GET /api/runs`, `/api/runs/diff?session=`, `/api/connect?project=`

`POST /api/project/add`, `/api/project/remove`, `/api/project/check/add`, `/api/project/check/remove`, `/api/rule/new`, `/api/review`, `/api/runs/revert`, `/api/runs/review`, `/api/connect/write`, `/api/connect/test`

`POST /api/tool` now accepts `scope` and `session`; a non-empty `scope` forces `who=agent` and limits JSON body to 32 MB. `/api/update` accepts up to 32 MB.

## Tests

`v4_test.go` covers the new features. Existing tests: `store_test.go`, `plan_test.go`, `undo_test.go`, `v2_test.go`, `v3_test.go`, `pack_test.go`, `door_test.go`, `token_test.go`, `audit_test.go`.

## Release and clean install — DONE

- Commit `499b397` on `main`, tag `v4.0.0`, release: https://github.com/Yolodude343/SecondBrain/releases/tag/v4.0.0
- Asset `SecondBrain-4.0.0-win64.zip`: 5,529,569 bytes; SHA-256 `88829f5a82050ed0d91a5eec6c3cde7e0d30b0826f1a4ca151b73ad063a5ac6e` (downloaded asset hash matches `dist/SHA256.txt`). Exe inside: 12,805,120 bytes; SHA-256 `976917a8b8fa173a6c6f1cf008ac6021d5d8f63e955d14906aa438c911a96771`.
- Backup of old workspace private data: `D:\Backups\SecondBrain-v4-preinstall-2026-12-18.zip` (29 MB, sha256 `dd614cf28fd4969c0eb857406d782b65448e9cf2df83b5742acbc3235c76a23e`; holds `items\`, `app\`, docs and `dist\`).
- Clean install from the GitHub release asset into `D:\Second_Brain` (exe, README.md, Start Second Brain.cmd). Verified live on port 7777: ping 4.0.0, page v4.0.0, empty state, workspace dirs created; added a temp project and check, created a rule, Connect AI info (`--mcp --folder D:\Second_Brain --scope demo`, onboarding text, clients listed), connection test ok, scoped pack carried the rule and only the demo project. Real MCP stdio through the clean exe: initialize 4.0.0, 29 tools, `get_scope`, `read_items` refused before a pack, pack, `run_check` passed (exit 0), rule read by name. Test additions were removed and the workspace was reset to empty (`items 0 plans 0 projects 0 rules 0`); app stopped.
- Old `D:\SecondBrain` removed after the backup and clean-install checks. Tests: 96 pass; `go vet`, `gofmt`, `node --check` clean; temp live-copy MCP/HTTP test passed before release.
- Not verified: visual look of the page and 4K layouts in a real window (no screenshot/click-through), and a real external AI client using a generated config (Claude Desktop/Cursor/VS Code are not installed here).

## Rules that must not change

- One `.exe`, Go, WebView2 only. No installer, account, telemetry, auto-update.
- Localhost only. The app makes no outbound network calls. User-registered check commands may use the network.
- Never move, rename or copy a project file; never cut a title to fit a pack; never overwrite without saving a version first.
- App edits from agents and the page are versioned and undoable. External project edits are indexed quietly.
- Undo is one button; one press = one change.
- Reply to the user in their language, brief and simple. Ask when a decision is needed.
