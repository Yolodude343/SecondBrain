let paletteHits = [];
let paletteSel = 0;
let palTimer = 0;

function labelText(it) {
  const l = (it && it.labels) || {};
  return [l.project, l.kind, l.area, l.stage, ...(l.link || [])].filter(Boolean).join(" ");
}

function palAction(label, sub, run) {
  return { kind: "action", label: label, sub: sub, run: run };
}

function itemPal(it) {
  return {
    kind: "item",
    label: it.name,
    sub: [it.labels.project || "unsorted", it.labels.kind, it.line].filter(Boolean).join(" · "),
    run: () => openItem(it.name),
  };
}

function openPalette() {
  $("palette").hidden = false;
  $("palInput").value = "";
  paletteHits = [];
  paletteSel = 0;
  palSearch("");
  $("palInput").focus();
}

function closePalette() {
  $("palette").hidden = true;
  $("palInput").blur();
}

function renderPalette() {
  const box = $("palList");
  box.replaceChildren();
  if (paletteSel >= paletteHits.length) paletteSel = Math.max(0, paletteHits.length - 1);
  if (!paletteHits.length) {
    box.append(el("div", "tempty", "No match. Type a name, a label or a word."));
    return;
  }
  paletteHits.forEach((h, i) => {
    const row = el("div", "palrow" + (i === paletteSel ? " on" : ""));
    row.append(el("span", "pkind", h.kind));
    const mid = el("div", "pmid");
    mid.append(el("div", "plabel", h.label));
    if (h.sub) mid.append(el("div", "psub", h.sub));
    row.append(mid);
    row.onclick = () => runPalette(i);
    box.append(row);
  });
  const on = box.querySelector(".palrow.on");
  if (on) on.scrollIntoView({ block: "nearest" });
}

function runPalette(i) {
  const h = paletteHits[i];
  if (!h) return;
  closePalette();
  setTimeout(() => h.run(), 0);
}

function palSearch(q) {
  if (!S) return;
  q = String(q || "").trim();
  const hits = [];
  if (!q) {
    hits.push(palAction("New note", "Create a note in items\\", () => newNote()));
    hits.push(palAction("Today", "Active tasks and the last changes", () => setToday(true)));
    hits.push(palAction("Rescan", "Look at the folder now", rescanNow));
    hits.push(palAction("Settings", "Theme, cap, backup and health", openSettings));
    for (const it of (S.items || []).slice(0, 8)) hits.push(itemPal(it));
  } else {
    const low = q.toLowerCase();
    for (const it of S.items || []) {
      const hay = (it.name + " " + (it.line || "") + " " + labelText(it)).toLowerCase();
      if (hay.includes(low)) hits.push(itemPal(it));
    }
    for (const p of S.plans || []) {
      if (((p.title || "") + " " + p.plan).toLowerCase().includes(low)) {
        hits.push({
          kind: "plan",
          label: p.title || p.plan,
          sub: p.done + " of " + p.total + " done",
          run: () => {
            selPlan = p.plan;
            selTask = null;
            setToday(false);
            renderPlans();
            renderTaskbar();
          },
        });
      }
    }
    for (const p of S.plans || []) {
      for (const t of p.tasks || []) {
        if (String(t.text).toLowerCase().includes(low)) {
          hits.push({
            kind: "task",
            label: t.text,
            sub: (p.title || p.plan) + " · " + t.id,
            run: () => goTask(p.plan, t.id),
          });
        }
      }
    }
    hits.push(palAction("New note: " + q, "Create it in items\\", () => newNote(q)));
  }
  paletteHits = hits.slice(0, 12);
  paletteSel = 0;
  renderPalette();
  clearTimeout(palTimer);
  if (!q) return;
  palTimer = setTimeout(async () => {
    if ($("palette").hidden || $("palInput").value.trim() !== q) return;
    try {
      const d = await api("/api/search?q=" + encodeURIComponent(q));
      const have = new Set(paletteHits.map((h) => h.label));
      for (const h of d.hits || []) {
        if (have.has(h.name)) continue;
        have.add(h.name);
        paletteHits.push({
          kind: "text",
          label: h.name,
          sub: (h.why || "match") + (h.snippet ? " · " + h.snippet : ""),
          run: () => openItem(h.name),
        });
      }
      if (paletteHits.length > 18) paletteHits = paletteHits.slice(0, 18);
      renderPalette();
    } catch (e) {
      /* search is a helper; the palette still works on names */
    }
  }, 170);
}

async function rescanNow() {
  try {
    await api("/api/rescan", {});
    await refresh();
    toast("Rescanned the folder");
  } catch (e) {
    toast(e.message);
  }
}

async function doUndo() {
  if (!S) return;
  if (!canLeaveText("undo the last change")) return;
  const what = S.undo ? S.undo.label : "the last change";
  try {
    const d = await api("/api/undo", {});
    dirty = false;
    textDirty = false;
    await refresh();
    if (cur && (S.items || []).some((x) => x.name === cur)) await openItem(cur, true);
    toast("Put back: " + what + (d.item && d.item !== cur ? " (" + d.item + ")" : ""));
  } catch (e) {
    toast(e.message);
  }
}

function openSettings() {
  if (!S) return;
  $("setTheme").value = S.theme === "dark" ? "dark" : "light";
  $("setCap").value = S.cap;
  $("setHideDone").checked = !!S.hideDone;
  $("setShowHidden").checked = !!showHidden;
  renderFolderList();
  if (typeof renderProjectList === "function") renderProjectList();
  if (typeof renderRuleList === "function") renderRuleList();
  if (typeof initConnectProjects === "function") { initConnectProjects(); loadConnect(); }
  $("settings").hidden = false;
  loadHealth();
}

function renderFolderList() {
  const box = $("folderList");
  if (!box) return;
  box.replaceChildren();
  const list = (S && S.folders) || [];
  for (const f of list) {
    const row = el("div", "frow");
    row.append(el("span", "fname", f.name), el("span", "fpath", f.path));
    if (f.active) row.append(el("span", "chip proj", "active"));
    if (f.missing) row.append(el("span", "chip warn", "not open"));
    const ren = el("button", "btn small", "Rename");
    ren.type = "button";
    ren.onclick = () => renameFolder(f.path, f.name);
    const forget = el("button", "btn small danger", "Forget");
    forget.type = "button";
    forget.disabled = list.length < 2;
    forget.title = "Remove this folder from the list. The files stay on disk.";
    forget.onclick = () => forgetFolder(f.path, f.name);
    row.append(ren, forget);
    box.append(row);
  }
}

function closeSettings() {
  $("settings").hidden = true;
}

async function loadHealth() {
  const box = $("healthList");
  try {
    const d = await api("/api/health");
    box.replaceChildren();
    for (const r of d.rows || []) {
      const row = el("div", "hrow2");
      row.append(el("span", "hdot " + r.state), el("span", "hname", r.name), el("span", "hdetail", r.detail));
      box.append(row);
    }
  } catch (e) {
    box.replaceChildren(el("div", "tempty", e.message));
  }
}

async function saveSettings() {
  const cap = parseInt($("setCap").value, 10);
  if (!cap || cap < 100 || cap > 200000) {
    toast("The cap must be between 100 and 200,000 tokens");
    return;
  }
  const theme = $("setTheme").value;
  const hideDone = $("setHideDone").checked;
  showHidden = $("setShowHidden").checked;
  try { localStorage.setItem("sb.showHidden", showHidden ? "1" : "0"); } catch (e) { /* ignore */ }
  try {
    await api("/api/config", { cap: cap, hideDone: hideDone, theme: theme });
    applyTheme(theme);
    await refresh();
    renderPlans();
    closeSettings();
    toast("Settings saved");
  } catch (e) {
    toast(e.message);
  }
}

async function previewPack() {
  const need = window.prompt("Need for the preview:", "");
  if (need === null || !need.trim()) return;
  const project = window.prompt("Project (leave empty for any):", "") || "";
  $("packPrevMsg").textContent = "Building...";
  try {
    const out = await tool("preview_pack", { need: need.trim(), project: project.trim(), cap: S ? S.cap : 0 });
    const head = (out.match(/^cap:.*$/m) || [""])[0];
    const names = [];
    const re = /^### (.+)$/gm;
    let m;
    while ((m = re.exec(out))) names.push(m[1]);
    $("packPrevMsg").textContent = head + (names.length ? " · " + names.join(", ") : " · no full text");
  } catch (e) {
    $("packPrevMsg").textContent = e.message;
  }
}

async function backupNow() {
  $("backupMsg").textContent = "Making the zip...";
  try {
    const d = await api("/api/backup", {});
    $("backupMsg").textContent = d.path;
    toast("Backup written");
  } catch (e) {
    $("backupMsg").textContent = e.message;
    toast(e.message);
  }
}

async function addFolder() {
  const p = window.prompt("Path of the new brain folder:", "");
  if (p === null || !p.trim()) return;
  const n = window.prompt("Name for this folder (the prefix on screen):", "");
  if (n === null) return;
  if (!canLeaveText("add a folder")) return;
  try {
    await api("/api/folder/add", { path: p.trim(), name: n.trim() });
    cur = null;
    stateKey = "";
    closeItem(true);
    await refresh();
    renderFolderList();
    toast("Added the folder. The files stay where they are.");
  } catch (e) {
    toast(e.message);
  }
}

async function renameFolder(path, current) {
  const n = window.prompt("New folder name:", current || "");
  if (n === null || !n.trim()) return;
  try {
    await api("/api/folder/rename", { path: path, name: n.trim() });
    await refresh();
    renderFolderList();
    toast("Folder renamed");
  } catch (e) {
    toast(e.message);
  }
}

async function forgetFolder(path, name) {
  if (!window.confirm("Remove \"" + name + "\" from the list? The files stay on disk. You can add the folder again.")) return;
  if (!canLeaveText("forget this folder")) return;
  try {
    await api("/api/folder/forget", { path: path });
    cur = null;
    stateKey = "";
    closeItem(true);
    await refresh();
    renderFolderList();
    toast("Forgot the folder. The files stay.");
  } catch (e) {
    toast(e.message);
  }
}

$("cItems").onclick = () => toggleFilter("all");
$("cUnsorted").onclick = () => toggleFilter("unsorted");
$("cUnread").onclick = () => toggleFilter("unread");
$("today").onclick = () => setToday(!today);
$("settingsBtn").onclick = openSettings;
$("setClose").onclick = closeSettings;
$("setSave").onclick = saveSettings;
$("backupBtn").onclick = backupNow;
$("packPrev").onclick = previewPack;
$("folderAdd").onclick = addFolder;
$("folderSel").onchange = () => switchFolder($("folderSel").value);
$("undo").onclick = doUndo;
function mapOtherSort(value) {
  return value === "kind" ? "project" : "kind";
}
$("by1").onchange = () => {
  if ($("by2").value === $("by1").value) $("by2").value = mapOtherSort($("by1").value);
  mapResetPath();
};
$("by2").onchange = () => {
  if ($("by2").value === $("by1").value) $("by2").value = mapOtherSort($("by1").value);
  mapResetPath();
};
$("showAll").onclick = () => {
  selTask = null;
  renderPlans();
  renderTaskbar();
  renderMap();
};
$("palette").addEventListener("click", (e) => {
  if (e.target.id === "palette") closePalette();
});
$("settings").addEventListener("click", (e) => {
  if (e.target.id === "settings") closeSettings();
});
$("palInput").addEventListener("input", () => {
  paletteSel = 0;
  palSearch($("palInput").value);
});

document.addEventListener("keydown", (e) => {
  const t = e.target;
  const typing = t && (t.tagName === "INPUT" || t.tagName === "SELECT" || t.tagName === "TEXTAREA");
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
    e.preventDefault();
    if ($("palette").hidden) openPalette();
    else closePalette();
    return;
  }
  if (!$("palette").hidden) {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      paletteSel = Math.min(paletteHits.length - 1, paletteSel + 1);
      renderPalette();
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      paletteSel = Math.max(0, paletteSel - 1);
      renderPalette();
    } else if (e.key === "Enter") {
      e.preventDefault();
      runPalette(paletteSel);
    } else if (e.key === "Escape") {
      e.preventDefault();
      closePalette();
    }
    return;
  }
  if (e.key === "Escape") {
    if ($("review") && !$("review").hidden) {
      closeReview();
      return;
    }
    if (!$("settings").hidden) {
      closeSettings();
      return;
    }
    if (cur) {
      closeItem();
      return;
    }
    if (mapPath.length) {
      mapBack();
      return;
    }
    closeItem();
    return;
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "z") {
    if (typing) return;
    e.preventDefault();
    doUndo();
    return;
  }
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "s") {
    if (cur) {
      e.preventDefault();
      saveText();
    }
    return;
  }
  if (typing) return;
  if ((e.ctrlKey || e.metaKey) && /^[1-9]$/.test(e.key) && S && S.folders && S.folders[Number(e.key) - 1]) {
    e.preventDefault();
    switchFolder(S.folders[Number(e.key) - 1].path);
    return;
  }
  if (e.key === "Backspace" && mapPath.length) {
    e.preventDefault();
    mapBack();
    return;
  }
  const v = visible();
  const i = v.findIndex((x) => x.name === cur);
  if (e.key === "j" && i >= 0) {
    e.preventDefault();
    const n = v[Math.min(i + 1, v.length - 1)];
    if (n) openItem(n.name);
  } else if (e.key === "k" && i >= 0) {
    e.preventDefault();
    const n = v[Math.max(i - 1, 0)];
    if (n) openItem(n.name);
  } else if (e.key === "s" || e.key === "f") {
    e.preventDefault();
    saveItem();
  } else if (e.key === "n") {
    e.preventDefault();
    newNote();
  } else if (e.key === "u") {
    e.preventDefault();
    doUndo();
  } else if (e.key === "?") {
    e.preventDefault();
    toast("n new note · f file · u undo · ctrl+k jump · ctrl+1..9 folder · click a group to go in · backspace up · esc close");
  }
});

let resizeTimer = 0;
window.addEventListener("resize", () => {
  clearTimeout(resizeTimer);
  resizeTimer = setTimeout(() => { if (!today) renderMap(); }, 150);
});

(async () => {
  applyTheme("light");
  await refresh();
  const h = decodeURIComponent((location.hash || "").slice(1));
  if (h && S && (S.items || []).some((i) => i.name === h)) {
    openItem(h);
    return;
  }
  if (S) {
    const first = visible().find((i) => !i.labels.project) || visible()[0];
    if (first) openItem(first.name);
  }
})();

if (window.EventSource) {
  try {
    const es = new EventSource("/api/events");
    es.onmessage = () => { if (!document.hidden) refresh(); };
  } catch (e) { /* the 2 s poll still runs */ }
}
setInterval(() => { if (!document.hidden) refresh(); }, 2000);
document.addEventListener("visibilitychange", () => { if (!document.hidden) refresh(); });
