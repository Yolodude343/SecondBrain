function setToday(on) {
  today = !!on;
  $("today").classList.toggle("on", today);
  renderBar();
  renderMid();
}

function renderMid() {
  $("todayview").hidden = !today;
  $("map").hidden = today;
  $("maptop").hidden = today;
  $("crumbs").hidden = today;
  $("taskbar").hidden = today || !selTask;
  if (today) renderToday();
  else renderMap();
}

function goTask(plan, id) {
  const p = (S.plans || []).find((x) => x.plan === plan);
  if (!p) return;
  const t = (p.tasks || []).find((x) => x.id === id);
  if (!t) return;
  selPlan = plan;
  selTask = { plan: plan, id: id, text: t.text, items: t.items || [] };
  setToday(false);
  renderPlans();
  renderTaskbar();
}

function openFromToday(name) {
  setToday(false);
  openItem(name);
}

function todayRow(label, meta, run) {
  const b = el("button", "trow");
  b.type = "button";
  b.append(el("span", "", label));
  if (meta) b.append(el("span", "tmeta", meta));
  b.onclick = run;
  return b;
}

function tcard(title, count, rows, empty, wide) {
  const c = el("div", "tcard" + (wide ? " wide" : ""));
  const h = el("h3");
  h.append(el("span", "", title), el("span", "", String(count)));
  c.append(h);
  if (!rows.length) c.append(el("div", "tempty", empty));
  else rows.forEach((r) => c.append(r));
  return c;
}

function renderToday() {
  const box = $("todayview");
  if (!box || !S) return;
  box.replaceChildren();
  const head = el("div", "thead");
  head.append(el("h2", "", "Today"));
  head.append(el("span", "hint", new Date().toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" })));
  const fresh = (S.items || []).filter((i) => lastVisit > 0 && i.mod > lastVisit).length;
  if (fresh) head.append(el("span", "tpill", fresh + " new since your last visit"));
  box.append(head);

  const grid = el("div", "tgrid");

  const active = [];
  for (const p of S.plans || []) {
    if (p.dismissed) continue;
    for (const t of p.tasks || []) {
      if (t.state === "doing") active.push({ p: p, t: t });
    }
  }
  const activeRows = active.map(({ p, t }) => todayRow(
    t.id + " · " + t.text,
    (p.title || p.plan) + " · " + p.done + " of " + p.total + " done",
    () => goTask(p.plan, t.id)
  ));

  const open = (S.plans || []).filter((p) => !p.dismissed && p.total > 0 && p.done < p.total);
  const openRows = open.map((p) => {
    const b = todayRow(
      p.title || p.plan,
      p.done + " of " + p.total + " done" + (p.doing ? " · now: " + cut(p.doing, 42) : ""),
      () => {
        selPlan = p.plan;
        selTask = null;
        setToday(false);
        renderPlans();
        renderTaskbar();
      }
    );
    const bar = el("span", "tbar");
    const fill = el("i");
    fill.style.width = (p.total ? Math.round((100 * p.done) / p.total) : 0) + "%";
    bar.append(fill);
    b.append(bar);
    return b;
  });

  const trail = (kind) => (S.items || []).filter((i) => i.labels.kind === kind && i.labels.stage !== "parked");
  const trailRows = (kind) => trail(kind).map((i) => {
    const p = (S.plans || []).find((x) => x.project && x.project === i.labels.project);
    return todayRow(
      i.name,
      [i.labels.project || "unsorted", p ? p.title || p.plan : "no matching plan", i.labels.stage].filter(Boolean).join(" · "),
      () => openFromToday(i.name)
    );
  });

  const missing = (S.items || []).filter((i) => i.missing);
  const missingRows = missing.map((i) => todayRow(
    i.name,
    "indexed, not on disk. Its labels are kept.",
    () => openFromToday(i.name)
  ));

  const stale = (S.items || []).filter((i) => i.stale);
  const staleRows = stale.map((i) => todayRow(
    i.name,
    (i.labels.project || "unsorted") + " · " + (i.staleWhy || []).join("; "),
    () => openFromToday(i.name)
  ));

  const runRows = [];
  const runRow = el("button", "trow");
  runRow.type = "button";
  runRow.append(el("span", "", "Open agent change review"), el("span", "tmeta", (S.runsOpen || 0) + " run(s) open · diff, revert or mark reviewed"));
  runRow.onclick = () => openReview();
  runRows.push(runRow);

  const unsorted = (S.items || []).filter((i) => !i.labels.project);
  const unsortedRows = unsorted.map((i) => todayRow(
    i.name,
    i.line || "no project yet",
    () => {
      filter = "unsorted";
      setToday(false);
      renderBar();
      renderMap();
    }
  ));

  const recent = (S.recent || []).map((r) => todayRow(
    (r.action || "change") + (r.item ? " · " + r.item : ""),
    (r.who || "app") + " · " + ago(r.at) + (r.note ? " · " + cut(r.note, 70) : ""),
    () => {
      const it = (S.items || []).find((x) => x.name === r.item);
      if (it) openFromToday(it.name);
      else toast(r.note || r.action);
    }
  ));

  const packs = (S.packs || []).slice(0, 20).map((v) => todayRow(
    v.id + " · " + v.tokens + " tokens" + (v.capHit ? " · cap hit" : ""),
    (v.project || "no project") + " · " + (v.feedback || "no feedback yet"),
    () => toast(v.need || "pack " + v.id)
  ));
  const stats = S.packStats || { count: 0, median: 0, capHits: 0, notEnough: 0 };
  const packCard = tcard("Packs", stats.count, packs, "No packs yet. Ask an agent for one.", true);
  if (stats.count) {
    packCard.insertBefore(
      el("div", "tempty", "Median " + stats.median + " tokens · " + stats.capHits + " cap hit(s) · " + stats.notEnough + " not enough"),
      packCard.children[1] || null
    );
  }

  grid.append(
    tcard("Active tasks", active.length, activeRows, "No task is being worked on.", false),
    tcard("Open plans", open.length, openRows, "No open plan with tasks.", false),
    tcard("Decisions", trail("decision").length, trailRows("decision"), "No decision note is open.", false),
    tcard("Questions", trail("question").length, trailRows("question"), "No question note is open.", false),
    tcard("Needs update", stale.length, staleRows, "No linked file is out of date.", false),
    tcard("Agent changes", S.runsOpen || 0, runRows, "No agent runs yet.", false),
    tcard("Missing files", missing.length, missingRows, "Every indexed file is on disk.", false),
    tcard("Unsorted", unsorted.length, unsortedRows, "Nothing waits for a project.", false),
    tcard("Last changes", (S.recent || []).length, recent, "No changes yet.", true),
    packCard
  );
  box.append(grid);
}
