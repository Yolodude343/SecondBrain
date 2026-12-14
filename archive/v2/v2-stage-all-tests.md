---
project: second-brain
kind: doc
area: testing
stage: built
from: agent
---
# v2 tests — 13 December 2026

Checked here, in order. The open boxes are the checks that need your screen or your real files.

## Browser check

- [x] The page opened in the local Chromium. Light and dark, groups and radial, Today, Settings, the palette, a page drop, **File it** and an editor save were seen.
- [x] No console errors after the fixes (`palTimer` was missing from the split; the radial layout was rebuilt).
- [ ] A real drag from Explorer. The page drop used a real `DataTransfer` event, not the mouse gesture.
- [x] A 65 KB file opened read-only with Save off; a just-dropped file prefilled kind=note and stage=idea.

## Stage 0 — Safe ground
- [x] A zip of data, source and docs exists at `D:\Backups\SecondBrain-1.0.0.tar.gz` (7.0 MB).
- [x] The v1 snapshot is also at `D:\Backups\SecondBrain-1.0.0.zip` (7.1 MB).
- [x] Local git has one commit: `v1.0.0: source, tests and docs`.
- [x] The 51 v1 tests pass before any change.
- [ ] The 20 real files. The folder has 4 live docs. This is open.

## Stage 0.5 — Cut the waste
- [x] v1 spec, plan, briefs and checklists are in `archive\v1\`.
- [x] The four old item notes were deleted in the app, after the copies were made.
- [x] The root duplicate spec and plan are gone. The item notes are the truth.
- [x] `freebuff.md` and `README.md` are rewritten for v2.
- [x] Every v1 rule is checked: it holds, v2 builds it, or it is gone.

## Stage 1 — Split
- [x] `page.html` is a shell. `web\` has page.css, core.js, plans.js, map.js, today.js, item.js, keys.js.
- [x] `node --check` passes on all seven scripts.
- [x] `page.go` serves `/ui/` from the embedded files.
- [x] `store.go` is split: watch.go (160), labels.go (531), undo.go (203), versions.go (269); store.go is 760 and `LastUndoText` is gone.

## Safety (final audit)
- [x] A file over 64 KB opens read-only; Save is disabled.
- [x] Show hidden re-renders the plan column on save.
- [x] The drop body cap is 20×8 MB; the store refuses a file over 8 MB.

## Stage 2 — Drop and edit
- [x] A page drop opens the panel; **File it** writes the header and keeps the body.
- [x] The page edit keeps the header, saves a version, and Undo is byte exact.
- [x] The store refuses a file over 8 MB (`TestDropRefusesOver8MB`); the server caps 20 files and a 20×8 MB body; a name clash gets `-2`.
- [ ] The Explorer mouse gesture in a real browser. Open: the drop event is tested; the gesture needs your screen.

## Stage 3 — Find
- [x] `GET /api/search?q=sidecar` returns `app-spec.md` and `build-plan.md` with text snippets.
- [x] The palette opens on `Ctrl+K`, filters names, labels and body text, and lists the actions.
- [ ] The full keyboard path: arrows, Enter to open, Esc. Partly seen; Enter is wired but not pressed on a hit.

## Stage 4 — Today
- [x] Today shows the active tasks, open plans, missing, unsorted and the last 12 changes.
- [x] The Packs card shows up to 20.
- [ ] Clicking a row jumps to the item or plan. Open.

## Stage 5 — Settings, plans, live
- [x] Settings opens and the health rows load; the theme switched to dark and back; the cap stayed 1500.
- [x] Hide a done plan; the note and tasks stay; Undo shows it again.
- [x] `/api/events` is a server-sent stream with a 25 s ping; the page connects.
- [x] The item panel has Used by, and the plan row has a now chip.
- [ ] An event arrives in under 1 s in a real browser. Open.

## Stage 6 — Pack evidence
- [x] Every pack head has a `pack:` id.
- [x] The log has the layer names, cap hit, detail and total tokens.
- [x] `pack_feedback` records enough/not enough and refuses an unknown id.
- [x] The State builds the last 20 packs, a median, cap hits and the count not enough.
- [ ] One real pack from an agent with your files. Open.

## Stage 7 — Map
- [x] Groups and radial render in light and dark. The radial is a full ring around the centre.
- [x] Pan, zoom, Fit, drag pins, isolate and orbit are wired; pins save in the browser.
- [x] A project color stripe is on each node; the edge title says links or shared area; orbit pauses on hover.
- [ ] 100 items on screen. Open.
- [ ] Pins survive a reload and orbit stops under reduced motion. Open.

## Stage 8 — Package 2.0.0
- [x] `/api/ping` says 2.0.0.
- [x] The page shell and `/ui/core.js` return 200.
- [x] 60 Go tests pass (51 v1 + 9 v2).
- [x] The v1 folder opens in v2 and the index upgrades.
- [x] README, spec, build plan and freebuff are v2.
- [ ] Double-click the new exe on Windows. Open: the exe starts from the shell here.
