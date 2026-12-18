function field(key, title, options, value, allowAdd) {
  const wrap = el("div", "field");
  const lab = el("label", "", title);
  lab.htmlFor = "f-" + key;
  wrap.append(lab);
  const line = el("div", "rowline");
  const sel = document.createElement("select");
  sel.id = "f-" + key;
  const none = el("option", "", "—");
  none.value = "";
  sel.append(none);
  for (const o of options) {
    const op = el("option", "", o);
    op.value = o;
    sel.append(op);
  }
  sel.value = value || "";
  sel.addEventListener("change", () => { dirty = true; });
  line.append(sel);
  if (allowAdd) {
    const plus = el("button", "plus", "+");
    plus.type = "button";
    plus.title = "Add a new " + title.toLowerCase() + " value";
    plus.onclick = () => addValue(key, title);
    line.append(plus);
  }
  wrap.append(line);
  return wrap;
}

function linkField(links) {
  const wrap = el("div", "field");
  const lab = el("label", "", "Links");
  lab.htmlFor = "f-link";
  wrap.append(lab);
  const inp = document.createElement("input");
  inp.type = "text";
  inp.id = "f-link";
  inp.placeholder = "other item names, comma separated";
  inp.value = (links || []).join(", ");
  inp.addEventListener("input", () => { dirty = true; });
  wrap.append(inp);
  return wrap;
}

function usedBy(name) {
  const low = String(name).toLowerCase();
  const out = [];
  for (const p of S.plans || []) {
    for (const t of p.tasks || []) {
      if ((t.items || []).some((x) => String(x).toLowerCase() === low)) {
        out.push({ plan: p.plan, title: p.title, id: t.id, text: t.text });
      }
    }
  }
  return out;
}

function renderEditor(d) {
  $("noitem").hidden = true;
  const box = $("item");
  box.hidden = false;
  box.replaceChildren();

  const head = el("div", "itemhead");
  head.append(el("h2", "", d.name));
  const x = el("button", "xbtn", "×");
  x.type = "button";
  x.title = "Close this item (Esc)";
  x.setAttribute("aria-label", "Close this item");
  x.onclick = () => closeItem();
  head.append(x);
  box.append(head);
  box.append(el("div", "sub", d.path + " · " + kb(d.size || 0) + (d.writable ? " · text" : "")));
  if (!d.missing) {
    const acts = el("div", "pathacts");
    const openBtn = el("button", "btn small", "Open in Explorer");
    openBtn.type = "button";
    openBtn.onclick = async () => {
      try { await api("/api/reveal", { name: d.name }); }
      catch (e) { toast(e.message); }
    };
    const copyBtn = el("button", "btn small", "Copy path");
    copyBtn.type = "button";
    copyBtn.onclick = async () => {
      try { await navigator.clipboard.writeText(d.path); toast("Path copied"); }
      catch (e) { toast("The browser did not allow the copy"); }
    };
    acts.append(openBtn, copyBtn);
    box.append(acts);
  }

  if (d.missing) {
    box.append(el("div", "note", "This file is not on disk now. Its labels are kept."));
    const forget = el("button", "btn small", "Forget this item");
    forget.type = "button";
    forget.style.marginTop = "10px";
    forget.onclick = async () => {
      if (!window.confirm("Remove \"" + d.name + "\" from the app? The file is already gone; no file will be deleted.")) return;
      try {
        await api("/api/forget", { name: d.name });
        closeItem(true);
        await refresh();
        toast("Forgot " + d.name);
      } catch (e) {
        toast(e.message);
      }
    };
    box.append(forget);
  }
  if (d.note) box.append(el("div", "note", d.note));
  if (d.stale) {
    const sb = el("div", "note stale");
    sb.append(el("b", "", "Needs update: "), document.createTextNode((d.staleWhy || []).join("; ") + " "));
    const mr = el("button", "btn small", "Mark reviewed");
    mr.type = "button";
    mr.title = "Clear the needs-update mark. This file is now up to date.";
    mr.onclick = async () => {
      try {
        await api("/api/review", { name: d.name, on: false });
        await refresh();
        await openItem(d.name, true);
        toast("Marked " + d.name + " as reviewed");
      } catch (e) { toast(e.message); }
    };
    sb.append(mr);
    box.append(sb);
  }
  const inProject = !!d.scope;
  const isRule = String(d.name).startsWith("rules/");
  if (inProject) box.append(el("div", "hintline", "Project file in " + d.scope + ". Read and written in place; labels live in the app index, not in the file."));
  if (isRule) box.append(el("div", "hintline", "Global rule: shared with every project and read-only for agents. You can edit it here; every pack includes the rules."));
  if (!d.writable && !d.missing) {
    box.append(el("div", "note", "This file type is an item with labels, but its text is not read. Packs mention its name only."));
  }
  const parked = d.labels.stage === "parked";
  if (parked) box.append(el("div", "note", "Parked. The item stays here, but a pack sends its title only, never its text."));

  const grid = el("div", "grid");
  // A just-dropped text file has no header yet. Start it as a note/idea; the
  // person can change either one before File it writes the header.
  const fresh = d.writable && !d.header && !inProject && !isRule;
  grid.append(field("project", "Project", S.lists.project, d.labels.project, true));
  grid.append(field("kind", "Kind", S.lists.kind, d.labels.kind || (fresh ? "note" : ""), true));
  grid.append(field("area", "Area", S.lists.area, d.labels.area, true));
  grid.append(field("stage", "Stage", S.lists.stage, d.labels.stage || (fresh ? "idea" : ""), true));
  grid.append(linkField(d.labels.link || []));
  box.append(grid);

  const used = usedBy(d.name);
  if (used.length) {
    const ub = el("div", "usedby");
    ub.append(el("div", "uh", "Used by " + used.length + (used.length === 1 ? " task" : " tasks")));
    for (const u of used) {
      const b = el("button", "ubtn", u.id + " · " + cut(u.text, 70) + "  (" + (u.title || u.plan) + ")");
      b.type = "button";
      b.onclick = () => goTask(u.plan, u.id);
      ub.append(b);
    }
    box.append(ub);
  }

  const foot = el("div", "foot");
  const save = el("button", "btn primary", "File it");
  save.type = "button";
  save.onclick = saveItem;
  const arc = el("button", "btn", parked ? "Unpark" : "Archive");
  arc.type = "button";
  arc.title = parked ? "Set the stage back to draft, so packs may send the text" : "Set stage: parked. Packs send the title only";
  arc.onclick = () => doArchive(d.name, !parked);
  const flag = el("button", "btn", "Flag for review");
  flag.type = "button";
  flag.title = "Ask for this file to be revised later";
  flag.onclick = async () => {
    const why = window.prompt("Why does " + d.name + " need an update?", "");
    if (why === null) return;
    try {
      await api("/api/review", { name: d.name, on: true, reason: why.trim() });
      await refresh();
      await openItem(d.name, true);
      toast("Flagged " + d.name + " for review");
    } catch (e) { toast(e.message); }
  };
  const hist = el("button", "btn", "History");
  hist.type = "button";
  hist.title = "Older copies of this file. Put any of them back.";
  hist.onclick = () => toggleHistory(d.name);
  foot.append(save, arc, flag, hist);
  if (!d.missing) {
    const del = el("button", "btn danger", "Delete");
    del.type = "button";
    del.onclick = () => armDelete(d.name, del);
    foot.append(del);
  }
  foot.append(el("span", "hint", "s File it · ctrl+s save text · j/k move · ctrl+z undo · esc close"));
  box.append(foot);

  const hv = el("div", "hist");
  hv.id = "hist";
  hv.hidden = true;
  box.append(hv);

  if (d.writable && !d.missing) {
    const ta = el("textarea", "editor");
    ta.value = d.body !== undefined ? d.body : (d.text || "");
    ta.spellcheck = false;
    ta.setAttribute("aria-label", "The text of " + d.name);
    // Ctrl+S is handled once, by the document listener in keys.js. A second
    // handler here saved twice and the second save failed on the old hash.
    ta.addEventListener("input", () => { textDirty = true; });
    box.append(ta);
    const bar = el("div", "editbar");
    const saveT = el("button", "btn primary small", "Save text");
    saveT.type = "button";
    saveT.onclick = saveText;
    if (d.truncated) {
      ta.readOnly = true;
      saveT.disabled = true;
      saveT.title = "This file is larger than 8 MB. Use an outside editor.";
    }
    const revert = el("button", "btn small", "Revert");
    revert.type = "button";
    revert.onclick = () => {
      if (textDirty && !window.confirm("Throw away the text you typed?")) return;
      textDirty = false;
      openItem(d.name, true);
    };
    bar.append(saveT, revert, el("span", "hint", "The label header is not shown and is kept as it is. A copy is made before every save."));
    box.append(bar);
    if (d.truncated) box.append(el("div", "note", "This file is larger than 8 MB. The editor is read-only here; use an outside editor. Nothing is saved from this page."));
  } else if (d.text && !d.missing) {
    const pre = el("pre", "preview");
    pre.textContent = d.body !== undefined ? d.body : d.text;
    box.append(pre);
  }
}

async function toggleHistory(name) {
  const box = $("hist");
  if (!box) return;
  if (!box.hidden) {
    box.hidden = true;
    box.replaceChildren();
    return;
  }
  try {
    const d = await api("/api/versions?name=" + encodeURIComponent(name));
    box.hidden = false;
    box.replaceChildren(el("div", "hhead", "Saved copies · newest first"));
    if (!d.versions || !d.versions.length) {
      box.append(el("div", "hint", "No saved copies yet. One is made before every change."));
      return;
    }
    for (const v of d.versions) {
      const row = el("div", "hrow");
      const txt = el("div", "htxt");
      txt.append(el("div", "hwhen", when(v.at)), el("div", "hmeta", v.kind + " · " + kb(v.size)));
      const b = el("button", "btn small", "Restore");
      b.type = "button";
      b.onclick = () => doRestore(name, v);
      row.append(txt, b);
      box.append(row);
    }
  } catch (e) {
    toast(e.message);
  }
}

async function doRestore(name, v) {
  if (!canLeaveText("put an older copy back")) return;
  if (!window.confirm("Put the copy from " + when(v.at) + " back? The current text is saved first.")) return;
  try {
    await api("/api/restore", { name: name, file: v.file });
    textDirty = false;
    dirty = false;
    await refresh();
    await openItem(name, true);
    toast("Restored the copy from " + when(v.at));
  } catch (e) {
    toast(e.message);
  }
}

function armDelete(name, btn) {
  if (document.getElementById("del-confirm")) return;
  const row = el("div", "confirm");
  row.id = "del-confirm";
  row.append(el("span", "", "Delete " + name + "? The file is removed from disk. A copy stays in app\\.versions, so Undo can put it back."));
  const yes = el("button", "btn danger", "Yes, delete the file");
  yes.type = "button";
  yes.onclick = async () => {
    try {
      await api("/api/delete", { name: name });
      closeItem(true);
      await refresh();
      toast("Deleted " + name + " — Undo can put it back");
    } catch (e) {
      toast(e.message);
    }
  };
  const no = el("button", "btn", "Cancel");
  no.type = "button";
  no.onclick = () => row.remove();
  row.append(yes, no);
  btn.parentElement.after(row);
}

async function addValue(list, title) {
  const v = window.prompt("New value for " + title.toLowerCase() + ":");
  if (v === null) return;
  const val = v.trim();
  if (!val) return;
  // The list refreshes the open item. Keep the text that is not saved yet.
  if (textDirty) {
    if (!window.confirm("Save your text before adding this value?")) return;
    await saveText();
    if (textDirty) return;
  }
  try {
    await api("/api/list/add", { list: list, value: val });
    await refresh();
    if (cur) await openItem(cur, true);
    toast("Added " + list + ": " + val);
  } catch (e) {
    toast(e.message);
  }
}

async function openItem(name, quiet) {
  if (cur === name && textDirty && !quiet) return;
  if (cur && cur !== name && textDirty) {
    if (!window.confirm("Leave the text without saving it?")) return;
    textDirty = false;
  }
  try {
    const d = await api("/api/item?name=" + encodeURIComponent(name));
    cur = name;
    curHash = d.hash || "";
    dirty = false;
    textDirty = false;
    renderEditor(d);
    renderMap();
    if (!quiet) history.replaceState(null, "", "#" + encodeURIComponent(name));
  } catch (e) {
    toast(e.message);
  }
}

function closeItem(force) {
  if (!force && (dirty || textDirty)) {
    const msg = textDirty ? "Close without saving the text?" : "Close without filing your label changes?";
    if (!window.confirm(msg)) return;
  }
  cur = null;
  curHash = "";
  dirty = false;
  textDirty = false;
  $("item").hidden = true;
  $("item").replaceChildren();
  $("noitem").hidden = false;
  history.replaceState(null, "", location.pathname);
  renderMap();
}

async function saveItem() {
  if (!cur) return;
  if (textDirty) {
    await saveText();
    if (textDirty) return;
  }
  const lb = {
    project: $("f-project").value,
    kind: $("f-kind").value,
    area: $("f-area").value,
    stage: $("f-stage").value,
    link: $("f-link").value.split(",").map((s) => s.trim()).filter(Boolean),
  };
  try {
    await api("/api/label", { name: cur, labels: lb });
    dirty = false;
    await refresh();
    await openItem(cur, true);
    toast("Filed " + cur);
  } catch (e) {
    toast(e.message);
  }
}

async function saveText() {
  if (!cur) return;
  const ta = document.querySelector(".editor");
  if (!ta) return;
  if (ta.readOnly) {
    toast("This file is larger than 8 MB. Save is off here; use an outside editor.");
    return;
  }
  try {
    await api("/api/update", { name: cur, text: ta.value, hash: curHash });
    textDirty = false;
    dirty = false;
    await refresh();
    await openItem(cur, true);
    toast("Saved the text of " + cur);
  } catch (e) {
    toast(e.message);
  }
}

async function doArchive(name, on) {
  if (textDirty) {
    if (!window.confirm("Save your text before " + (on ? "archiving" : "unparking") + "?")) return;
    await saveText();
    if (textDirty) return;
  }
  try {
    await api("/api/archive", { name: name, on: on });
    await refresh();
    if (cur === name) await openItem(name, true);
    toast(on ? "Archived " + name + " — packs send its title only" : "Unparked " + name + " — packs may send its text");
  } catch (e) {
    toast(e.message);
  }
}

async function newNote(seed) {
  const v = window.prompt("New note title:", seed || "");
  if (v === null) return;
  const title = v.trim();
  if (!title) return;
  try {
    const d = await api("/api/new", { title: title, text: "" });
    await refresh();
    if (d.name) await openItem(d.name);
    toast("New note " + d.name);
  } catch (e) {
    toast(e.message);
  }
}
