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
  const plans = all.filter(planOnScreen);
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
    d.append(el("div", "", "Ask an agent to make one, then its tasks appear here."));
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
        b.title = t.text + (t.note ? "\n\n" + t.note : "") + (t.items && t.items.length ? "\n\nneeds " + t.items.join(", ") : "");
        b.onclick = () => {
          selTask = on ? null : { plan: p.plan, id: t.id, text: t.text, items: t.items || [] };
          if (today) setToday(false);
          renderPlans();
          renderTaskbar();
          renderMid();
        };
        b.append(el("span", "tnum", t.id));
        const body = el("span", "ttxt", t.text);
        if (t.items && t.items.length) body.append(el("span", "tneed", "needs " + t.items.join(", ")));
        b.append(body);
        b.append(el("span", "tstate", t.state === "done" ? "✓" : t.state === "doing" ? "●" : "○"));
        list.append(b);
      }
      card.append(list);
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
