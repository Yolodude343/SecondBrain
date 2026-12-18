function planOnScreen(p) {
  if (!p) return false;
  if (p.dismissed && !showHidden) return false;
  if (S && S.hideDone && p.total > 0 && p.done === p.total && !showHidden) return false;
  return true;
}

function renderPlans() {
  const box = $("planlist");
  box.replaceChildren();
  if (!S) return;
  const all = S.plans || [];
  const rank = (p) => p.dismissed ? 4 : p.doing ? 0 : p.total > 0 && p.done === p.total ? 3 : p.total > 0 ? 1 : 2;
  const plans = all.filter(planOnScreen).sort((a, b) => rank(a) - rank(b) || String(a.title || a.plan).localeCompare(String(b.title || b.plan)));
  const hidden = all.length - plans.length;
  $("planCount").textContent = plans.length
    ? plans.length + (plans.length === 1 ? " plan" : " plans") + (hidden ? " · " + hidden + " hidden" : "")
    : (hidden ? hidden + " hidden" : "");
  if (selPlan && !plans.some((p) => p.plan === selPlan)) {
    selPlan = null;
    selTask = null;
  }
  if (!plans.length) {
    const d = el("div", "empty", "No plans yet.");
    d.append(el("div", "", "Press + above, or ask an agent to make one. Tasks appear here."));
    box.append(d);
    return;
  }
  for (const p of plans) {
    const card = el("div", "plan" + (selPlan === p.plan ? " on" : "") + (p.dismissed ? " hiddenplan" : ""));
    const row = el("div", "prow");
    const head = el("button", "phead");
    head.type = "button";
    head.title = p.plan;
    head.onclick = () => {
      selPlan = selPlan === p.plan ? null : p.plan;
      selTask = null;
      if (today) setToday(false);
      renderPlans();
      renderTaskbar();
      renderMid();
    };
    head.append(el("div", "ptitle", p.title || p.plan));
    const meta = el("div", "pmeta");
    if (p.project) meta.append(el("span", "chip proj", p.project));
    else meta.append(el("span", "chip warn", "unsorted"));
    if (p.doing) meta.append(el("span", "chip", "now: " + cut(p.doing, 26)));
    else if (p.total > 0 && p.done === p.total) meta.append(el("span", "chip", "done"));
    else {
      const next = (p.tasks || []).find((t) => t.state !== "done");
      if (next) meta.append(el("span", "chip", "next: " + cut(next.text, 26)));
    }
    head.append(meta);
    const bar = el("div", "pbar");
    const fill = el("i");
    fill.style.width = (p.total ? Math.round((100 * p.done) / p.total) : 0) + "%";
    bar.append(fill);
    head.append(bar);
    head.append(el("div", "pdone", p.done + " of " + p.total + " done"));
    row.append(head);
    if (p.total > 0 && p.done === p.total) {
      const x = el("button", "px", p.dismissed ? "↺" : "×");
      x.type = "button";
      x.title = p.dismissed ? "Show this plan again" : "Hide this plan. The note and its tasks stay.";
      x.onclick = (e) => {
        e.stopPropagation();
        dismissPlan(p.plan, !p.dismissed);
      };
      row.append(x);
    }
    card.append(row);
    if (selPlan === p.plan) {
      const list = el("div", "tasks");
      if (!p.tasks || !p.tasks.length) list.append(el("div", "pdone", "No tasks yet."));
      for (const t of p.tasks || []) {
        const on = selTask && selTask.plan === p.plan && selTask.id === t.id;
        const b = el("button", "task " + t.state + (on ? " on" : ""));
        b.type = "button";
        b.title = t.text + (t.note ? "\n\n" + t.note : "") + (t.check ? "\n\ncheck: " + t.check + " (run_check must pass before this task closes)" : "") + (t.items && t.items.length ? "\n\nneeds " + t.items.join(", ") : "");
        b.onclick = () => {
          selTask = on ? null : { plan: p.plan, id: t.id, text: t.text, items: t.items || [] };
          if (today) setToday(false);
          renderPlans();
          renderTaskbar();
          renderMid();
        };
        const chk = el("span", "tcheck", t.state === "done" ? "✓" : "");
        chk.title = t.state === "done" ? "Open this task again" : "Mark this task done";
        chk.onclick = (e) => { e.stopPropagation(); toggleTask(p.plan, t); };
        b.append(chk, el("span", "tnum", t.id));
        const body = el("span", "ttxt", t.text);
        if (t.items && t.items.length) body.append(el("span", "tneed", "needs " + t.items.join(", ")));
        if (t.check) body.append(el("span", "tneed checkneed", "check: " + t.check + " (verified)"));
        b.append(body);
        b.append(el("span", "tstate", t.state === "done" ? "✓" : t.state === "doing" ? "●" : "○"));
        const kill = el("span", "tremove", "×");
        kill.title = "Remove this task";
        kill.onclick = (e) => { e.stopPropagation(); removeTask(p.plan, t); };
        b.append(kill);
        list.append(b);
      }
      card.append(list);
      const foot = el("div", "pfoot");
      const add = el("button", "btn small", "+ Task");
      add.type = "button";
      add.title = "Add a task to this plan";
      add.onclick = (e) => {
        e.stopPropagation();
        addTask(p.plan);
      };
      const rm = el("button", "btn small danger", "Remove plan");
      rm.type = "button";
      rm.title = "Remove the plan record. The note stays in items\\ as a note.";
      rm.onclick = (e) => {
        e.stopPropagation();
        removePlan(p.plan, p.title);
      };
      foot.append(add, rm, el("span", "hint", "The note stays."));
      card.append(foot);
    }
    box.append(card);
  }
}

function renderTaskbar() {
  const bar = $("taskbar");
  if (!selTask) {
    bar.hidden = true;
    bar.replaceChildren();
    updateShowAll();
    return;
  }
  bar.hidden = false;
  bar.replaceChildren(
    el("span", "tb-id", selTask.id + " · " + selTask.plan),
    el("span", "", selTask.text),
    el("span", "tb-need", selTask.items.length ? "needs " + selTask.items.join(", ") : "this task declares no items")
  );
  updateShowAll();
}

async function addTask(plan) {
  const t = window.prompt("Task text:");
  if (t === null || !t.trim()) return;
  const need = window.prompt("Items this task needs (names, comma separated):", "");
  if (need === null) return;
  const items = need.split(",").map((s) => s.trim()).filter(Boolean);
  const check = window.prompt("Check name to verify this task (leave empty for none):", "");
  if (check === null) return;
  try {
    await tool("add_task", { plan: plan, text: t.trim(), items: items, check: check.trim() });
    await refresh();
    selPlan = plan;
    renderPlans();
    renderMid();
    toast("Task added to " + plan);
  } catch (e) {
    toast(e.message);
  }
}

async function toggleTask(plan, t) {
  const done = t.state !== "done";
  try {
    await tool("check_task", { plan: plan, task: t.id, done: done });
    await refresh();
    renderPlans();
    renderTaskbar();
    toast((done ? "Checked " : "Opened ") + t.id);
  } catch (e) {
    if (done && /check|run_check|override|revision|pass/i.test(e.message)) {
      if (window.confirm(e.message + "\n\nClose this task without a passing check (override)? The override is logged with your note.")) {
        const note = window.prompt("Override note (why there is no passing check):", "");
        if (note === null) return;
        if (!note.trim()) {
          toast("An override needs a short note");
          return;
        }
        try {
          await tool("check_task", { plan: plan, task: t.id, done: true, override: true, note: note.trim() });
          await refresh();
          renderPlans();
          renderTaskbar();
          toast("Closed " + t.id + " with an override");
        } catch (e2) {
          toast(e2.message);
        }
      }
      return;
    }
    toast(e.message);
  }
}

async function removeTask(plan, t) {
  if (!window.confirm("Remove task " + t.id + ": " + t.text + "? Undo puts it back.")) return;
  try {
    await tool("remove_task", { plan: plan, task: t.id });
    if (selTask && selTask.plan === plan && selTask.id === t.id) selTask = null;
    await refresh();
    renderPlans();
    renderTaskbar();
    renderMid();
    toast("Removed " + t.id + " — Undo puts it back");
  } catch (e) {
    toast(e.message);
  }
}

async function makePlan() {
  const v = window.prompt("New plan title:");
  if (v === null) return;
  const title = v.trim();
  if (!title) return;
  try {
    const d = await api("/api/plan/new", { title: title });
    await refresh();
    selPlan = d.name;
    selTask = null;
    if (today) setToday(false);
    renderPlans();
    renderTaskbar();
    renderMid();
    await openItem(d.name);
    toast("New plan " + d.name + " — file the note, then add tasks in the page or with an agent");
  } catch (e) {
    toast(e.message);
  }
}

async function removePlan(name, title) {
  if (!window.confirm("Remove the plan \"" + (title || name) + "\"? The note stays in items\\ as a note. Undo brings the plan back.")) return;
  try {
    await api("/api/plan/remove", { name: name });
    if (selPlan === name) {
      selPlan = null;
      selTask = null;
    }
    await refresh();
    renderPlans();
    renderTaskbar();
    renderMid();
    toast("Removed the plan. The note stays — Undo brings it back.");
  } catch (e) {
    toast(e.message);
  }
}

async function dismissPlan(name, on) {
  try {
    await api("/api/plan/dismiss", { name: name, on: on });
    if (on && selPlan === name) {
      selPlan = null;
      selTask = null;
    }
    await refresh();
    toast(on ? "Hid " + name + " — Undo brings it back" : "Showed " + name);
  } catch (e) {
    toast(e.message);
  }
}

if ($("newPlan")) $("newPlan").onclick = makePlan;
