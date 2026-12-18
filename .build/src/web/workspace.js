// Settings: projects, global rules and Connect AI.
let connectData = null;

function renderProjectList() {
  const box = $("projectList");
  if (!box || !S) return;
  box.replaceChildren();
  const list = S.projects || [];
  if (!list.length) {
    box.append(el("div", "hint", "No projects yet. Add a code folder; it is watched in place."));
    return;
  }
  for (const p of list) {
    const wrap = el("div", "projcard");
    const row = el("div", "frow");
    row.append(el("span", "fname", p.name), el("span", "fpath", p.path));
    row.append(el("span", "chip", p.files + " file(s)"));
    if (!p.inside) row.append(el("span", "chip", "linked in place"));
    const rm = el("button", "btn small danger", "Remove");
    rm.type = "button";
    rm.title = "Stop watching this project. Files stay on disk.";
    rm.onclick = () => removeProject(p.name);
    row.append(rm);
    wrap.append(row);
    for (const c of p.checks || []) {
      const cr = el("div", "checkrow");
      cr.append(el("span", "checkname", c.name), el("code", "checkcmd", c.command));
      cr.append(el("span", "hint", (c.timeoutSec || 120) + " s"));
      const x = el("button", "btn small danger", "×");
      x.type = "button";
      x.title = "Remove check " + c.name;
      x.onclick = () => removeCheck(p.name, c.name);
      cr.append(x);
      wrap.append(cr);
    }
    const add = el("button", "btn small", "+ Check");
    add.type = "button";
    add.title = "Add an allowlisted command an agent may run in this project";
    add.onclick = () => addCheck(p.name);
    wrap.append(add);
    box.append(wrap);
  }
}

async function addProject() {
  const path = window.prompt("Path of the project folder (it stays where it is):", "");
  if (path === null || !path.trim()) return;
  const name = window.prompt("Short project name (lower case, letters and dashes):", "");
  if (name === null) return;
  try {
    const d = await api("/api/project/add", { path: path.trim(), name: name.trim() });
    await refresh();
    renderProjectList();
    initConnectProjects();
    toast("Added project " + d.name);
  } catch (e) {
    toast(e.message);
  }
}

async function removeProject(name) {
  if (!window.confirm("Stop watching project \"" + name + "\"? Its files stay on disk. Files missed by the app leave the index.")) return;
  try {
    await api("/api/project/remove", { name: name });
    await refresh();
    renderProjectList();
    initConnectProjects();
    toast("Removed project " + name + " from the workspace");
  } catch (e) {
    toast(e.message);
  }
}

async function addCheck(project) {
  const name = window.prompt("Check name (one word, like test or build):", "");
  if (name === null || !name.trim()) return;
  const command = window.prompt("Command to run in the project folder (allowlisted):", "");
  if (command === null || !command.trim()) return;
  const t = window.prompt("Timeout in seconds:", "120");
  if (t === null) return;
  try {
    await api("/api/project/check/add", { project: project, name: name.trim(), command: command.trim(), timeoutSec: parseInt(t, 10) || 120 });
    await refresh();
    renderProjectList();
    toast("Added check " + name.trim() + " to " + project);
  } catch (e) {
    toast(e.message);
  }
}

async function removeCheck(project, check) {
  if (!window.confirm("Remove check \"" + check + "\" from " + project + "?")) return;
  try {
    await api("/api/project/check/remove", { project: project, check: check });
    await refresh();
    renderProjectList();
    toast("Removed check " + check);
  } catch (e) {
    toast(e.message);
  }
}

function renderRuleList() {
  const box = $("ruleList");
  if (!box || !S) return;
  box.replaceChildren();
  const rules = S.rules || [];
  if (!rules.length) {
    box.append(el("div", "hint", "No rules yet. A rule is shared with every project and read-only for agents."));
    return;
  }
  for (const r of rules) {
    const row = el("div", "frow");
    row.append(el("span", "fname", r));
    const open = el("button", "btn small", "Open");
    open.type = "button";
    open.onclick = () => {
      closeSettings();
      openItem(r);
    };
    row.append(open);
    box.append(row);
  }
}

async function newRule() {
  const title = window.prompt("Rule title (it becomes the file name in rules\\):", "");
  if (title === null || !title.trim()) return;
  const text = window.prompt("Rule text (you can edit it after):", "");
  if (text === null) return;
  try {
    const d = await api("/api/rule/new", { title: title.trim(), text: text || "Write the rule here." });
    await refresh();
    closeSettings();
    await openItem(d.name);
    toast("New global rule " + d.name + " — shared with every agent");
  } catch (e) {
    toast(e.message);
  }
}

function initConnectProjects() {
  const sel = $("connectProj");
  if (!sel || !S) return;
  const prev = sel.value;
  sel.replaceChildren();
  const all = el("option", "", "All projects (unscoped)");
  all.value = "";
  sel.append(all);
  for (const p of S.projects || []) {
    const o = el("option", "", p.name);
    o.value = p.name;
    sel.append(o);
  }
  if (prev && Array.from(sel.options).some((o) => o.value === prev)) sel.value = prev;
  else if ((S.projects || []).length) sel.value = S.projects[0].name;
}

async function loadConnect() {
  const sel = $("connectProj");
  const proj = sel ? sel.value : "";
  const msg = $("connectMsg");
  if (msg) msg.textContent = "Loading setup...";
  try {
    connectData = await api("/api/connect?project=" + encodeURIComponent(proj));
    renderConnect();
    if (msg) msg.textContent = "Pick a project. Paste the onboarding prompt into your AI, or connect a client below. Onboarding is shown below.";
  } catch (e) {
    if (msg) msg.textContent = e.message;
  }
}

function showConnectPre(label, text) {
  const pre = $("connectPre");
  if (!pre) return;
  pre.hidden = false;
  pre.textContent = text;
  pre.title = label;
}

function renderConnect() {
  const box = $("clientList");
  const pre = $("connectPre");
  if (!box || !connectData) return;
  box.replaceChildren();
  const cfgBtn = el("button", "btn small", "Show onboarding prompt");
  cfgBtn.type = "button";
  cfgBtn.onclick = () => showConnectPre("Onboarding", connectData.onboarding);
  const jsonBtn = el("button", "btn small", "Show MCP config");
  jsonBtn.type = "button";
  jsonBtn.onclick = () => showConnectPre("MCP config", connectData.config);
  const top = el("div", "btnrow");
  top.append(cfgBtn, jsonBtn);
  box.append(top);
  if (pre && pre.hidden) {
    pre.hidden = false;
    pre.textContent = connectData.onboarding;
  }
  for (const c of connectData.clients || []) {
    const row = el("div", "clientcard");
    const head = el("div", "frow");
    head.append(el("span", "fname", c.name));
    if (c.detected) head.append(el("span", "chip proj", "detected"));
    else head.append(el("span", "chip", c.format.startsWith("manual") ? "manual setup" : "not detected"));
    const copy = el("button", "btn small", "Copy snippet");
    copy.type = "button";
    copy.onclick = () => copyText(c.snippet, c.name + " snippet copied");
    head.append(copy);
    if (c.detected && c.format === "mcpServers") {
      const wr = el("button", "btn small primary", "Connect");
      wr.type = "button";
      wr.title = "Merge this profile into the client config. Existing servers are kept; a .bak copy is made.";
      wr.onclick = () => writeClient(c);
      head.append(wr);
    }
    const show = el("button", "btn small", "Show");
    show.type = "button";
    show.onclick = () => showConnectPre(c.name, c.snippet + "\n\n" + (c.help || ""));
    head.append(show);
    row.append(head);
    if (c.help) row.append(el("div", "hint", c.help));
    box.append(row);
  }
}

async function copyText(text, okMsg) {
  try {
    await navigator.clipboard.writeText(text || "");
    toast(okMsg || "Copied");
  } catch (e) {
    showConnectPre("Copy this text", text || "");
    toast("The browser did not allow the copy. Select the text and copy it.");
  }
}

async function writeClient(c) {
  const project = $("connectProj") ? $("connectProj").value : "";
  try {
    const d = await api("/api/connect/write", { client: c.id, project: project });
    toast("Connected " + c.name + " · config: " + d.path + " (restart " + c.name + " to load it)");
    if ($("connectMsg")) $("connectMsg").textContent = "Wrote " + d.path + ". Restart " + c.name + " to load the profile.";
  } catch (e) {
    toast(e.message);
    if ($("connectMsg")) $("connectMsg").textContent = e.message;
  }
}

async function testConnect() {
  const project = $("connectProj") ? $("connectProj").value : "";
  const msg = $("connectMsg");
  if (msg) msg.textContent = "Testing the scoped agent door...";
  try {
    const d = await api("/api/connect/test", { project: project });
    let scope = "";
    try {
      const info = JSON.parse(d.result);
      scope = "scope " + info.scope + " · " + (info.items_in_scope || 0) + " item(s) · " + (info.rules || []).length + " rule(s) · " + (info.projects || []).length + " project(s)";
    } catch (e) {
      scope = "agent door answered";
    }
    if (msg) msg.textContent = "Connected: " + scope;
    toast("Connection test passed: " + scope);
  } catch (e) {
    if (msg) msg.textContent = "Test failed: " + e.message;
    toast(e.message);
  }
}

function copyOnboarding() {
  if (!connectData) {
    toast("The setup is still loading. Try again in a moment.");
    return;
  }
  copyText(connectData.onboarding, "Onboarding prompt copied. Paste it into your AI.");
}

if ($("projectAdd")) $("projectAdd").onclick = addProject;
if ($("ruleNew")) $("ruleNew").onclick = newRule;
if ($("connectProj")) $("connectProj").onchange = loadConnect;
if ($("connectCopy")) $("connectCopy").onclick = copyOnboarding;
if ($("connectTest")) $("connectTest").onclick = testConnect;
