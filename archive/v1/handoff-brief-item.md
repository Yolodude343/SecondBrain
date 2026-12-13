---
project: second-brain
kind: spec
area: setup
stage: parked
from: me
---
# Handoff brief — Second Brain v1

Give this to the coding tool, together with [app-spec.md](app-spec.md) and [build-plan.md](build-plan.md). The spec wins if anything here disagrees with it.

## What to build

One Windows program. A small local tool that files text, labels it, serves task-sized packs of context to AI agents over MCP, and shows it all on a map.

- **Language:** Go, standard library only if possible. A file watcher may poll every 2 seconds instead of using a package.
- **Output:** one `.exe`, about 6 MB. No installer. No runtime for the user. No auto-update.
- **Modes, same file:**
  - default: start the local server on `127.0.0.1:7777` and open the browser
  - `--mcp`: speak MCP over stdio, for agents that start the program themselves
- **No network calls except localhost.** No accounts, no telemetry.
- **Nothing for the user to install.** If a step would make the user download a tool, find another way.

## Storage

```
D:\SecondBrain\          <- asked on first run, saved in app\config.json
  items\                 <- flat. files are dropped here by the user
  app\
    config.json
    index.json           <- labels, links, plans, tasks
    .versions\           <- older copies, one folder per item
    log.jsonl            <- append-only
```

Labels live in a YAML header block at the top of each file. Nothing below it is written by the app.

## The three traps

1. **Never move a file.** Sorting is labels. A file's path is permanent.
2. **Never cut titles to fit the cap.** The cap limits detail. Layer 3 (titles only) is always sent, so the agent always knows what exists.
3. **Never overwrite without a version.** Copy the old file into `app\.versions\` first. Undo must work for text edits, not only for labels.

## Order of work

Stage 0.5 preparation · Stage 1 folder + labels + undo · Stage 2 agent door + layered pack · Stage 3 plans + edit/version · Stage 4 the map screen · Stage 5 package.

**First, before any code (Stage 0.5):** send the user the steps to prepare their computer, then stop and wait for their reply. Cover: Windows version and 64-bit, the data folder exists and is empty, a browser, whether their agent client can start a local program and how, the SmartScreen warning on first start (**More info** → **Run anyway**), and the antivirus prompt. Write the steps in plain words with the exact screen names. Say if a step needs an administrator password. Do not tell the user to install a compiler, a runtime, Git, a database or a setup program: you build the `.exe`, they receive one file.

Do not build the map before the pack works. Test with real files at the end of every stage.

## Done means

The six-step test in the spec, section 8. In short: 20 real files, labelled in 10 minutes, an agent asks for a pack, gets the right 2–4 items by itself, edits one file and checks one task, and the log shows the token cost and a working undo.

## Ask the user, do not guess

- the exact folder path on first run
- whether their agent client can start a local MCP program, and how
- the detail cap after the first real measurement
