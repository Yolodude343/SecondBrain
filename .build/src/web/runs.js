// Review agent changes: one run is one MCP session. Show what changed, show a
// line diff, revert the whole run, or mark it reviewed.
let runList = [];
let runSel = null;
let runDiff = [];
let runLoading = false;

function shortId(id) {
  const m = String(id || "").match(/^run-\d{8}-\d{6}-?([0-9a-f]*)$/);
  return m ? "run " + m[1] : String(id || "");
}

async function openReview() {
  $("review").hidden = false;
  await loadRuns(true);
}

function closeReview() {
  $("review").hidden = true;
}

async function loadRuns(pickOpen) {
  try {
    const d = await api("/api/runs");
    runList = d.runs || [];
    if (pickOpen || !runList.some((r) => r.id === runSel)) {
      const open = runList.find((r) => r.open);
      runSel = (open || runList[0] || {}).id || null;
    }
    await loadRunDiff();
    renderReview();
  } catch (e) {
    toast(e.message);
  }
}

async function loadRunDiff() {
  runDiff = [];
  if (!runSel) return;
  try {
    const d = await api("/api/runs/diff?session=" + encodeURIComponent(runSel));
    runDiff = d.files || [];
  } catch (e) {
    runDiff = [];
  }
}

function renderReview() {
  const list = $("runList");
  const detail = $("runDetail");
  if (!list || !detail) return;
  list.replaceChildren();
  detail.replaceChildren();
  if (!runList.length) {
    detail.append(el("div", "empty", "No agent runs yet. When an AI works through Second Brain, its edits appear here for review."));
    return;
  }
  for (const r of runList) {
    const card = el("button", "runcard" + (r.id === runSel ? " on" : "") + (r.open ? " openrun" : ""));
    card.type = "button";
    card.onclick = async () => {
      runSel = r.id;
      await loadRunDiff();
      renderReview();
    };
    const top = el("div", "runtop");
    top.append(el("span", "runid", shortId(r.id)));
    if (r.scope) top.append(el("span", "chip proj", r.scope));
    if (r.open) top.append(el("span", "chip warn", "open"));
    else if (r.reverted) top.append(el("span", "chip", "reverted"));
    else if (r.reviewed) top.append(el("span", "chip proj", "reviewed"));
    card.append(top);
    const changed = (r.changes || []).filter((c) => ["edit", "label", "file"].includes(c.action)).length;
    card.append(el("div", "runmeta", (r.changes || []).length + " change(s) · " + r.actions + " call(s)" + (r.checks ? " · " + r.checks + " check(s)" : "")));
    card.append(el("div", "runmeta", (r.start ? when(r.start) : "") + (r.end && r.end !== r.start ? " → " + when(r.end) : "")));
    if (changed === 0) card.append(el("div", "runmeta", "no file changes"));
    list.append(card);
  }
  const r = runList.find((x) => x.id === runSel);
  if (!r) return;

  const head = el("div", "runhead");
  const title = el("div", "runhtxt");
  title.append(el("b", "", "Run " + shortId(r.id)));
  title.append(el("div", "runmeta", (r.scope ? "scope: " + r.scope + " · " : "") + "session " + r.id));
  head.append(title);
  const acts = el("div", "btnrow");
  if (!r.reverted) {
    const rev = el("button", "btn small danger", "Revert run");
    rev.type = "button";
    rev.title = "Put back the copies from before this run. Files the run created are removed.";
    rev.onclick = () => revertRun(r);
    acts.append(rev);
  }
  if (r.open || (!r.reviewed && !r.reverted)) {
    const good = el("button", "btn small primary", "Looks good");
    good.type = "button";
    good.onclick = () => reviewRun(r, "ok");
    const bad = el("button", "btn small", "Needs work");
    bad.type = "button";
    bad.onclick = () => reviewRun(r, "needs-work");
    acts.append(good, bad);
  }
  head.append(acts);
  detail.append(head);
  if (r.note) detail.append(el("div", "hint", "Last verdict: " + r.note));

  const changes = r.changes || [];
  const checks = changes.filter((c) => c.action === "check");
  if (checks.length) {
    const box = el("div", "runchecks");
    box.append(el("div", "hhead", "Checks in this run"));
    for (const c of checks) {
      const ok = c.exit === 0;
      box.append(el("div", "hrow2", (c.check || "check") + " · exit " + c.exit + " · revision " + (c.rev || 0) + (ok ? " · passed" : " · failed")));
    }
    detail.append(box);
  }

  if (!runDiff.length) {
    detail.append(el("div", "empty", "This run changed no files."));
    return;
  }
  for (const f of runDiff) {
    const card = el("div", "diffcard");
    const fh = el("div", "diffhead");
    fh.append(el("b", "", f.item), el("span", "chip", f.action === "file" ? "new file" : f.action === "label" ? "labels" : "edit"));
    if (f.note) fh.append(el("span", "hint", cut(f.note, 90)));
    card.append(fh);
    const pre = el("pre", "diff");
    const lines = f.diff || [];
    if (!lines.length) pre.append(el("span", "dl ctx", "(no text change)"));
    for (const ln of lines) {
      const cls = ln.op === "+" ? "add" : ln.op === "-" ? "del" : "ctx";
      pre.append(el("span", "dl " + cls, (ln.op === " " ? "  " : ln.op + " ") + ln.text + "\n"));
    }
    card.append(pre);
    detail.append(card);
  }
}

async function revertRun(r) {
  if (!window.confirm("Revert all file changes from this run?\n\nFiles the run created are removed. Copies from before the run are put back. Undo puts the revert back.")) return;
  try {
    const d = await api("/api/runs/revert", { session: r.id });
    toast(d.message || "Reverted the run");
    await refresh();
    if (cur) await openItem(cur, true);
    await loadRuns(false);
  } catch (e) {
    toast(e.message);
  }
}

async function reviewRun(r, verdict) {
  let note = "";
  if (verdict === "needs-work") {
    const v = window.prompt("What needs work? (one line)", "");
    if (v === null) return;
    note = v.trim();
  }
  try {
    const d = await api("/api/runs/review", { session: r.id, verdict: verdict, note: note });
    toast(d.message || "Saved the review");
    await loadRuns(false);
  } catch (e) {
    toast(e.message);
  }
}

if ($("reviewBtn")) $("reviewBtn").onclick = openReview;
if ($("reviewClose")) $("reviewClose").onclick = closeReview;
if ($("review")) {
  $("review").addEventListener("click", (e) => {
    if (e.target.id === "review") closeReview();
  });
}
