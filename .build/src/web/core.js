const $ = (id) => document.getElementById(id);
const el = (tag, cls, txt) => {
  const n = document.createElement(tag);
  if (cls) n.className = cls;
  if (txt !== undefined && txt !== null) n.textContent = txt;
  return n;
};
const esc = (s) => String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
const cut = (s, n) => { s = String(s); return s.length > n ? s.slice(0, n - 1) + "…" : s; };
const when = (iso) => {
  if (!iso) return "old copy";
  return new Date(iso).toLocaleString(undefined, { day: "2-digit", month: "short", hour: "2-digit", minute: "2-digit" });
};
const kb = (n) => (n < 1024 ? n + " B" : (n / 1024).toFixed(1) + " KB");
const ago = (iso) => {
  const d = (Date.now() - new Date(iso).getTime()) / 1000;
  if (!isFinite(d) || d < 45) return "just now";
  if (d < 3600) return Math.round(d / 60) + "m ago";
  if (d < 86400) return Math.round(d / 3600) + "h ago";
  return Math.round(d / 86400) + "d ago";
};

let S = null;
let cur = null;
let curHash = "";
let dirty = false;
let textDirty = false;
let filter = "all";
let busy = false;
let stateKey = "";
let lastActive = "";
let selPlan = null;
let selTask = null;
let planInit = false;
let today = false;
let showHidden = false;
try { showHidden = localStorage.getItem("sb.showHidden") === "1"; } catch (e) { showHidden = false; }

// The previous visit, for the new marks. This load is the next visit.
let lastVisit = 0;
try {
  lastVisit = Number(localStorage.getItem("sb.lastVisit")) || 0;
  localStorage.setItem("sb.lastVisit", String(Date.now()));
} catch (e) { lastVisit = 0; }

let mapView = { x: 0, y: 0, z: 1, fitKey: "" };
let mapPath = [];
let mapPan = null;
let mapTap = null;
let mapMoved = false;
let mapContent = { w: 800, h: 600 };
let mapDim = new Set();

function toast(msg) {
  const t = $("toast");
  t.textContent = msg;
  t.classList.add("on");
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => t.classList.remove("on"), 4200);
}

async function api(path, body) {
  const opt = body === undefined
    ? { cache: "no-store" }
    : { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
  const r = await fetch(path, opt);
  let d = {};
  try { d = await r.json(); } catch (e) { /* empty body */ }
  if (!r.ok) throw new Error(d.error || ("error " + r.status));
  return d;
}

// A tool call goes through the same door as an agent. The page uses it for
// plan tasks, so the rule is the same for the person and the agent.
async function tool(name, args) {
  // who:"me" makes the log and the from label say the person did it, not an
  // agent. The agent door never sends this field.
  const d = await api("/api/tool", { name: name, args: args || {}, who: "me" });
  if (d.isError) throw new Error(d.result || "the tool did not work");
  return d.result;
}

// Text in the editor is not on disk until Save text. A folder switch or a
// reload must not throw it away without a word.
function canLeaveText(what) {
  if (!textDirty) return true;
  return window.confirm("Your text is not saved. Leave it and " + what + "?");
}

function renderFolders() {
  const sel = $("folderSel");
  if (!sel || !S) return;
  sel.replaceChildren();
  for (const f of S.folders || []) {
    const o = el("option", "", f.name + (f.missing ? " (not open)" : ""));
    o.value = f.path;
    o.disabled = !!f.missing;
    if (f.active) o.selected = true;
    sel.append(o);
  }
  sel.title = "Active brain folder: " + (S.folderName || S.folder || "");
  const overlay = $("dropOverlay");
  if (overlay && overlay.firstElementChild) overlay.firstElementChild.textContent = "Drop files to file them in " + (S.folderName || "this folder");
}

async function switchFolder(path) {
  if (!S || path === S.folder) return;
  if (!canLeaveText("switch folder")) return;
  try {
    await api("/api/folder/active", { path: path });
    cur = null;
    stateKey = "";
    mapPath = [];
    mapView.fitKey = "";
    closeItem(true);
    await refresh();
    toast("Folder: " + (S.folderName || path));
  } catch (e) {
    toast(e.message);
  }
}

function visible() {
  if (!S) return [];
  if (filter === "unsorted") return S.items.filter((it) => !it.labels.project);
  if (filter === "unread") return S.items.filter((it) => !!it.note);
  return S.items;
}

function applyTheme(t) {
  document.documentElement.dataset.theme = t === "dark" ? "dark" : "light";
}

function renderAgent() {
  const a = $("agent");
  if (!a) return;
  if (!S || !S.lastAgent) {
    a.textContent = "agent quiet";
    a.classList.remove("live");
    a.title = "No agent call yet";
    return;
  }
  const age = Date.now() - new Date(S.lastAgent).getTime();
  a.textContent = "agent · " + ago(S.lastAgent);
  a.classList.toggle("live", age >= 0 && age < 5 * 60 * 1000);
  a.title = "Last agent call " + when(S.lastAgent);
}

function renderBar() {
  if (!S) return;
  $("cItems").textContent = S.counts.items + (S.counts.items === 1 ? " item" : " items");
  $("cUnsorted").textContent = S.counts.unsorted + " unsorted";
  $("cUnread").textContent = S.counts.notRead + " not read";
  $("cItems").classList.toggle("on", filter === "all" && !today);
  $("cUnsorted").classList.toggle("on", filter === "unsorted" && !today);
  $("cUnread").classList.toggle("on", filter === "unread" && !today);
  $("cUnsorted").disabled = !S.counts.unsorted;
  $("cUnread").disabled = !S.counts.notRead;
  $("cap").textContent = "cap " + S.cap;
  $("today").classList.toggle("on", today);
  const rb = $("reviewBtn");
  if (rb) {
    rb.textContent = S.runsOpen ? "Review · " + S.runsOpen : "Review";
    rb.classList.toggle("on", !!S.runsOpen);
    rb.title = S.runsOpen ? S.runsOpen + " agent run(s) need review" : "Review agent changes";
  }
  const u = $("undo");
  u.disabled = !S.undo;
  u.textContent = S.undo ? "Undo · " + S.undo.label : "Undo";
  u.title = S.undo ? "Undo: " + S.undo.label : "Nothing to undo";
  renderAgent();
}

function updateShowAll() {
  const b = $("showAll");
  if (b) b.hidden = !selTask;
}

function toggleFilter(f) {
  if (today) setToday(false);
  filter = filter === f ? "all" : f;
  renderBar();
  renderMap();
}

async function refresh() {
  if (busy) return;
  busy = true;
  try {
    const d = await api("/api/state");
    if (lastActive && d.active && d.active !== lastActive) {
      if (textDirty) toast("The active folder changed in another window. Your unsaved text was closed.");
      cur = null;
      mapPath = [];
      mapView.fitKey = "";
      closeItem(true);
      stateKey = "";
    }
    lastActive = d.active || "";
    S = d;
    if (S.theme) applyTheme(S.theme);
    if (!planInit && S.plans && S.plans.length) {
      const doing = S.plans.find((p) => (p.tasks || []).some((t) => t.state === "doing"));
      selPlan = (doing || S.plans[0]).plan;
      planInit = true;
    }
    const key = JSON.stringify([d.items, d.lists, d.plans, d.counts, d.undo, d.theme, d.cap, d.hideDone, d.recent, d.packs, d.packStats, d.lastAgent, d.folders, d.active, d.projects, d.rules, d.staleCount, d.runsOpen]);
    if (key !== stateKey) {
      stateKey = key;
      renderBar();
      renderFolders();
      renderPlans();
      renderTaskbar();
      renderMid();
    }
    if (cur) {
      const it = d.items.find((x) => x.name === cur);
      if (!it) closeItem(true);
      else if (it.hash !== curHash && !dirty && !textDirty) openItem(cur, true);
    }
  } catch (e) {
    toast(e.message);
  }
  busy = false;
}

async function uploadFiles(fileList) {
  const list = Array.from(fileList || []).slice(0, 20);
  if (!list.length) return;
  const fd = new FormData();
  for (const f of list) fd.append("file", f, f.name);
  try {
    const r = await fetch("/api/drop", { method: "POST", body: fd });
    let d = {};
    try { d = await r.json(); } catch (e) { /* no body */ }
    if (!r.ok) throw new Error(d.error || "the drop did not work");
    await refresh();
    if (d.items && d.items.length) {
      await openItem(d.items[0]);
      toast("Dropped " + d.items.length + (d.items.length === 1 ? " file" : " files") + " · label them");
    }
  } catch (e) {
    toast(e.message);
  }
}

function wireDrop() {
  let depth = 0;
  const hasFiles = (e) => !!(e.dataTransfer && Array.from(e.dataTransfer.types || []).includes("Files"));
  window.addEventListener("dragenter", (e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    depth++;
    $("dropOverlay").hidden = false;
  });
  window.addEventListener("dragover", (e) => {
    if (!hasFiles(e)) return;
    e.preventDefault();
    try { e.dataTransfer.dropEffect = "copy"; } catch (err) { /* old browser */ }
  });
  window.addEventListener("dragleave", (e) => {
    if (!hasFiles(e)) return;
    depth = Math.max(0, depth - 1);
    if (depth === 0) $("dropOverlay").hidden = true;
  });
  window.addEventListener("drop", (e) => {
    if (!e.dataTransfer || !e.dataTransfer.files || !e.dataTransfer.files.length) return;
    e.preventDefault();
    depth = 0;
    $("dropOverlay").hidden = true;
    uploadFiles(e.dataTransfer.files);
  });
}

wireDrop();
