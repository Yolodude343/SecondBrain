const KIND_COLORS = ["#3b6b55", "#7a5c3e", "#4b5b8a", "#8a4b6b", "#6b7a3e", "#8a6b3e", "#4b7a7a", "#7a4b4b", "#5b4b7a", "#3e6b8a", "#8a8a7a", "#6b3e8a"];
const PROJECT_COLORS = ["#5b7a9a", "#8a6b4b", "#6b8a5b", "#8a5b7a", "#5b8a8a", "#8a8a5b", "#7a5b8a", "#5b8a6b"];

function kindColor(kind) {
  const list = (S && S.lists && S.lists.kind) || [];
  const i = list.indexOf(kind);
  return KIND_COLORS[(i < 0 ? 10 : i) % KIND_COLORS.length];
}

function projectColor(project) {
  const p = String(project || "");
  if (!p) return "#8a8a8a";
  let h = 0;
  for (const c of p) h = (h * 31 + c.charCodeAt(0)) >>> 0;
  return PROJECT_COLORS[h % PROJECT_COLORS.length];
}

function nodeWidth(name) {
  return Math.max(84, Math.min(200, 16 + cut(name, 26).length * 6.4));
}

function mapGroups() {
  const by1 = $("by1").value;
  const by2 = $("by2").value;
  const groups = new Map();
  for (const it of visible()) {
    let k = it.labels[by1] || "";
    if (!k) k = by1 === "project" ? "Unsorted" : "no " + by1;
    if (!groups.has(k)) groups.set(k, []);
    groups.get(k).push(it);
  }
  for (const arr of groups.values()) {
    arr.sort((a, b) => {
      const ka = a.labels[by2] || "~";
      const kb = b.labels[by2] || "~";
      if (ka !== kb) return ka.localeCompare(kb);
      return a.name.localeCompare(b.name);
    });
  }
  const names = [...groups.keys()].sort((a, b) => {
    const sa = /^(Unsorted|no )/.test(a) ? 1 : 0;
    const sb = /^(Unsorted|no )/.test(b) ? 1 : 0;
    if (sa !== sb) return sa - sb;
    return a.localeCompare(b);
  });
  return { groups, names };
}

function emptyMap() {
  if (!S || !S.counts.items) {
    return "No items yet. Drop a file here, or into<br><code>" + esc(S ? S.itemsDir : "items\\") + "</code>";
  }
  if (filter === "unsorted") return "Every item has a project.";
  if (filter === "unread") return "Every file can be read.";
  return "Nothing to show.";
}

function applyPins(pos) {
  for (const name in mapPins) {
    const p = mapPins[name];
    if (pos[name] && p && isFinite(p.x) && isFinite(p.y)) {
      pos[name].x = p.x;
      pos[name].y = p.y;
    }
  }
}

function layoutGroups(groups, names, width) {
  const PAD = 14, GAP = 12, HEAD = 32, CH = 34, ROWGAP = 8;
  const lanes = [];
  const pos = {};
  let y = PAD;
  for (const name of names) {
    const its = groups.get(name);
    const inner = Math.max(180, width - PAD * 2 - 24);
    const cols = inner > 440 ? 2 : 1;
    const cw = Math.floor(inner / cols);
    const rows = Math.max(1, Math.ceil(its.length / cols));
    const h = HEAD + rows * (CH + ROWGAP) + 6;
    lanes.push({ name: name, x: PAD, y: y, w: width - PAD * 2, h: h });
    its.forEach((it, i) => {
      const c = i % cols;
      const r = Math.floor(i / cols);
      pos[it.name] = {
        x: PAD + 12 + c * cw,
        y: y + HEAD + r * (CH + ROWGAP),
        w: Math.max(80, Math.min(200, cw - 8)),
        h: 30,
      };
    });
    y += h + GAP;
  }
  return { pos: pos, lanes: lanes, labels: [], width: width, height: Math.max(y + PAD, 220) };
}

function layoutRadial(groups, names, width, height) {
  const pos = {};
  const labels = [];
  const cx = width / 2;
  const cy = Math.max(height, 560) / 2;
  const R = Math.max(170, Math.min(width, height) * 0.30);
  const list = [];
  for (const name of names) for (const it of groups.get(name) || []) list.push({ it: it, name: name });
  const n = Math.max(list.length, 1);
  if (names.length === 1) {
    // One centre, one ring. The same shape as the radial reference.
    labels.push({ name: names[0], x: cx, y: cy });
    list.forEach((row, i) => {
      const ang = -Math.PI / 2 + (i * 2 * Math.PI) / n;
      pos[row.it.name] = {
        x: cx + Math.cos(ang) * R - 75,
        y: cy + Math.sin(ang) * R - 15,
        w: 150,
        h: 30,
      };
    });
  } else {
    // One hub per group, with its items in a readable fan around it.
    names.forEach((name, gi) => {
      const its = groups.get(name) || [];
      const base = -Math.PI / 2 + (gi * 2 * Math.PI) / names.length;
      const hubR = R * 0.55;
      labels.push({ name: name, x: cx + Math.cos(base) * hubR, y: cy + Math.sin(base) * hubR });
      const step = Math.min(0.55, 1.6 / Math.max(its.length, 1));
      its.forEach((it, i) => {
        const spread = i - (its.length - 1) / 2;
        const a = base + spread * step;
        const rr = R * (0.82 + 0.06 * Math.abs(spread));
        pos[it.name] = {
          x: cx + Math.cos(a) * rr - 75,
          y: cy + Math.sin(a) * rr - 15,
          w: 150,
          h: 30,
        };
      });
    });
  }
  return { pos: pos, lanes: [], labels: labels, width: width, height: Math.max(height, 560) };
}

function isolateSet(name) {
  const set = new Set([name.toLowerCase()]);
  const it = (S.items || []).find((x) => x.name === name);
  for (const ln of (it && it.labels.link) || []) set.add(String(ln).toLowerCase());
  for (const o of S.items || []) {
    for (const ln of o.labels.link || []) {
      if (String(ln).toLowerCase() === name.toLowerCase()) set.add(o.name.toLowerCase());
    }
  }
  return set;
}

function edgePath(a, b) {
  const ax = a.x + a.w / 2, ay = a.y + a.h / 2;
  const bx = b.x + b.w / 2, by = b.y + b.h / 2;
  const mx = (ax + bx) / 2, my = (ay + by) / 2 - 18;
  return "M" + ax + " " + ay + " Q" + mx + " " + my + " " + bx + " " + by;
}

function renderMap() {
  const wrap = $("map");
  if (!S || today) return;
  const width = Math.max(Math.round(wrap.clientWidth || 600), 360);
  const height = Math.max(Math.round(wrap.clientHeight || 600), 420);
  const { groups, names } = mapGroups();
  if (!names.length) {
    wrap.innerHTML = '<div class="empty">' + emptyMap() + "</div>";
    mapContent = { w: width, h: height };
    return;
  }
  const layout = $("layout").value;
  if (mapView.layout !== layout) {
    mapView.layout = layout;
    mapView.x = 0;
    mapView.y = 0;
    mapView.z = 1;
  }
  const L = layout === "radial" ? layoutRadial(groups, names, width, height) : layoutGroups(groups, names, width);
  applyPins(L.pos);

  const edges = [];
  const seen = new Set();
  for (const it of visible()) {
    if (!L.pos[it.name]) continue;
    for (const ln of it.labels.link || []) {
      if (!L.pos[ln]) continue;
      const key = [it.name.toLowerCase(), String(ln).toLowerCase()].sort().join("|");
      if (seen.has(key)) continue;
      seen.add(key);
      edges.push({ a: it.name, b: ln, soft: false });
    }
  }
  // One soft line per shared area, inside a lane and only for small groups:
  // enough to show a second dimension, never a hairball.
  if (layout === "groups" && $("by1").value !== "area" && S.counts.items <= 80) {
    for (const lane of L.lanes) {
      const first = new Map();
      for (const it of groups.get(lane.name)) {
        const a = it.labels.area;
        if (!a || !L.pos[it.name]) continue;
        if (first.has(a)) {
          const key = [it.name.toLowerCase(), first.get(a).toLowerCase()].sort().join("|");
          if (!seen.has(key)) {
            seen.add(key);
            edges.push({ a: first.get(a), b: it.name, soft: true });
          }
        } else {
          first.set(a, it.name);
        }
      }
    }
  }

  const need = selTask && selTask.items.length ? new Set(selTask.items.map((s) => s.toLowerCase())) : null;
  const iso = mapIsolate ? isolateSet(mapIsolate) : null;
  const dim = new Set();
  for (const it of visible()) {
    const low = it.name.toLowerCase();
    const isNeed = !need || need.has(low);
    const isIso = !iso || iso.has(low);
    if (!isNeed || !isIso) dim.add(low);
  }
  mapDim = dim;

  let s = '<svg viewBox="0 0 ' + width + " " + height + '" width="100%" height="100%" xmlns="http://www.w3.org/2000/svg">';
  s += '<g id="vp" transform="translate(' + mapView.x + " " + mapView.y + ") scale(" + mapView.z + ')"><g id="spin">';

  for (const lane of L.lanes) {
    s += '<g><rect class="lane' + (/^(Unsorted|no )/.test(lane.name) ? " odd" : "") + '" x="' + lane.x + '" y="' + lane.y + '" width="' + lane.w + '" height="' + lane.h + '" rx="10"/>';
    s += '<text class="ltitle" x="' + (lane.x + 13) + '" y="' + (lane.y + 21) + '">' + esc(cut(lane.name, 30)) + "</text>";
    s += '<text class="lcnt" x="' + (lane.x + lane.w - 13) + '" y="' + (lane.y + 21) + '" text-anchor="end">' + groups.get(lane.name).length + "</text></g>";
  }
  for (const g of L.labels) {
    s += '<circle class="gdot" cx="' + g.x + '" cy="' + g.y + '" r="4"/>';
    s += '<text class="glabel" x="' + g.x + '" y="' + (g.y + 22) + '">' + esc(cut(g.name, 26)) + "</text>";
  }

  for (const e of edges) {
    const a = L.pos[e.a], b = L.pos[e.b];
    if (!a || !b) continue;
    s += '<path class="edge' + (e.soft ? " soft" : "") + '" data-a="' + esc(e.a) + '" data-b="' + esc(e.b) + '" d="' + edgePath(a, b) + '"><title>' + esc(e.a + (e.soft ? " shares an area with " : " links ") + e.b) + "</title></path>";
  }

  for (const it of visible()) {
    const p = L.pos[it.name];
    if (!p) continue;
    let cls = "node";
    if (it.labels.stage === "parked") cls += " parked";
    if (it.missing) cls += " missing";
    if (lastVisit > 0 && it.mod > lastVisit) cls += " fresh";
    if (it.name === cur) cls += " sel";
    if (need && need.has(it.name.toLowerCase())) cls += " need";
    if (dim.has(it.name.toLowerCase())) cls += " dim";
    const tip = it.name + " — " + [it.labels.project || "unsorted", it.labels.kind, it.labels.stage, it.labels.area].filter(Boolean).join(" · ");
    s += '<g class="' + cls + '" data-name="' + esc(it.name) + '" tabindex="0" role="button">';
    s += "<title>" + esc(tip) + "</title>";
    s += '<rect class="bg" x="' + p.x + '" y="' + p.y + '" width="' + p.w + '" height="' + p.h + '" rx="9"/>';
    s += '<rect class="pbar" x="' + (p.x + 7) + '" y="' + (p.y + 2) + '" width="' + Math.max(8, p.w - 14) + '" height="3" rx="1.5" fill="' + projectColor(it.labels.project) + '"/>';
    if (lastVisit > 0 && it.mod > lastVisit) s += '<circle class="freshdot" cx="' + (p.x + p.w - 8) + '" cy="' + (p.y + 8) + '" r="3.5"/>';
    const mx = p.x + 14, my = p.y + 15;
    const col = kindColor(it.labels.kind);
    const mi = Math.max(0, ((S.lists.kind || []).indexOf(it.labels.kind)));
    if (mi % 3 === 0) {
      s += '<circle class="mark" cx="' + mx + '" cy="' + my + '" r="4" fill="' + col + '"/>';
    } else if (mi % 3 === 1) {
      s += '<rect class="mark" x="' + (mx - 4) + '" y="' + (my - 4) + '" width="8" height="8" rx="1.5" fill="' + col + '"/>';
    } else {
      s += '<polygon class="mark" points="' + mx + "," + (my - 5) + " " + (mx + 5) + "," + my + " " + mx + "," + (my + 5) + " " + (mx - 5) + "," + my + '" fill="' + col + '"/>';
    }
    s += '<text x="' + (p.x + 26) + '" y="' + (p.y + 19) + '">' + esc(cut(it.name, 26)) + "</text></g>";
  }

  s += "</g></g></svg>";
  wrap.innerHTML = s;
  wrap.classList.toggle("orbit", !!$("orbit").checked);
  mapContent = { w: L.width, h: L.height };
  updateShowAll();
  const fitKey = layout + ":" + width + "x" + height;
  if (mapView.fitKey !== fitKey) {
    mapView.fitKey = fitKey;
    fitMap();
  }
}

function applyMapTransform() {
  const vp = $("map").querySelector("#vp");
  if (vp) vp.setAttribute("transform", "translate(" + mapView.x + " " + mapView.y + ") scale(" + mapView.z + ")");
}

function zoomAt(factor, mx, my) {
  const wx = (mx - mapView.x) / mapView.z;
  const wy = (my - mapView.y) / mapView.z;
  mapView.z = Math.min(3, Math.max(0.25, mapView.z * factor));
  mapView.x = mx - wx * mapView.z;
  mapView.y = my - wy * mapView.z;
  applyMapTransform();
}

function fitMap() {
  const wrap = $("map");
  if (!wrap || today) return;
  const width = Math.max(wrap.clientWidth || 600, 360);
  const height = Math.max(wrap.clientHeight || 600, 420);
  const z = Math.min(1.6, Math.max(0.3, Math.min((width - 40) / Math.max(mapContent.w, 1), (height - 40) / Math.max(mapContent.h, 1))));
  mapView.z = z;
  mapView.x = (width - mapContent.w * z) / 2;
  mapView.y = (height - mapContent.h * z) / 2;
  applyMapTransform();
}

function highlightMap(name) {
  const low = name.toLowerCase();
  const nearest = new Set([low]);
  const nodes = $("map").querySelectorAll(".node");
  $("map").querySelectorAll(".edge").forEach((e) => {
    const a = String(e.dataset.a || "").toLowerCase();
    const b = String(e.dataset.b || "").toLowerCase();
    if (a === low || b === low) {
      nearest.add(a);
      nearest.add(b);
      e.classList.add("hot");
    } else {
      e.classList.remove("hot");
    }
  });
  nodes.forEach((n) => {
    const nl = n.dataset.name.toLowerCase();
    n.classList.toggle("dim", nl !== low && !nearest.has(nl));
  });
}

function clearHover() {
  $("map").querySelectorAll(".edge.hot").forEach((e) => e.classList.remove("hot"));
  $("map").querySelectorAll(".node").forEach((n) => {
    n.classList.toggle("dim", mapDim.has(n.dataset.name.toLowerCase()));
  });
}

function savePins() {
  try { localStorage.setItem("sb.pins", JSON.stringify(mapPins)); } catch (e) { /* full storage */ }
}

function wireMap() {
  const map = $("map");
  map.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    const g = e.target.closest ? e.target.closest(".node") : null;
    mapMoved = false;
    if (g) {
      const r = g.querySelector("rect.bg");
      mapDrag = {
        name: g.dataset.name,
        sx: e.clientX,
        sy: e.clientY,
        x0: parseFloat(r.getAttribute("x")),
        y0: parseFloat(r.getAttribute("y")),
        moved: false,
        raf: 0,
      };
      try { map.setPointerCapture(e.pointerId); } catch (err) { /* no capture */ }
      return;
    }
    mapPan = { sx: e.clientX, sy: e.clientY, ox: mapView.x, oy: mapView.y };
    map.classList.add("panning");
    try { map.setPointerCapture(e.pointerId); } catch (err) { /* no capture */ }
  });
  map.addEventListener("pointermove", (e) => {
    if (mapDrag) {
      const dx = (e.clientX - mapDrag.sx) / mapView.z;
      const dy = (e.clientY - mapDrag.sy) / mapView.z;
      if (Math.abs(dx) + Math.abs(dy) > 4) {
        mapDrag.moved = true;
        mapMoved = true;
      }
      if (!mapDrag.moved) return;
      mapPins[mapDrag.name] = { x: mapDrag.x0 + dx, y: mapDrag.y0 + dy };
      if (!mapDrag.raf) {
        mapDrag.raf = requestAnimationFrame(() => {
          if (mapDrag) mapDrag.raf = 0;
          renderMap();
        });
      }
      return;
    }
    if (mapPan) {
      const dx = e.clientX - mapPan.sx;
      const dy = e.clientY - mapPan.sy;
      if (Math.abs(dx) + Math.abs(dy) > 3) mapMoved = true;
      mapView.x = mapPan.ox + dx;
      mapView.y = mapPan.oy + dy;
      applyMapTransform();
    }
  });
  map.addEventListener("pointerup", () => {
    if (mapDrag) {
      const name = mapDrag.name;
      const moved = mapDrag.moved;
      mapDrag = null;
      savePins();
      if (!moved) openItem(name);
      return;
    }
    if (mapPan) {
      mapPan = null;
      map.classList.remove("panning");
      if (!mapMoved && mapIsolate) {
        mapIsolate = null;
        renderMap();
      }
    }
  });
  map.addEventListener("pointercancel", () => {
    mapDrag = null;
    mapPan = null;
    map.classList.remove("panning");
  });
  map.addEventListener("dblclick", (e) => {
    const g = e.target.closest ? e.target.closest(".node") : null;
    if (!g) return;
    e.preventDefault();
    mapIsolate = g.dataset.name;
    renderMap();
    toast("Showing one link web. Press Show all.");
  });
  map.addEventListener("wheel", (e) => {
    e.preventDefault();
    const r = map.getBoundingClientRect();
    zoomAt(e.deltaY < 0 ? 1.12 : 0.89, e.clientX - r.left, e.clientY - r.top);
  }, { passive: false });
  map.addEventListener("mouseover", (e) => {
    const g = e.target.closest ? e.target.closest(".node") : null;
    if (g) highlightMap(g.dataset.name);
  });
  map.addEventListener("mouseout", (e) => {
    const g = e.target.closest ? e.target.closest(".node") : null;
    if (g && (!e.relatedTarget || !g.contains(e.relatedTarget))) clearHover();
  });
  map.addEventListener("keydown", (e) => {
    if (e.key === "Enter" || e.key === " ") {
      const g = e.target.closest ? e.target.closest(".node") : null;
      if (g) {
        e.preventDefault();
        openItem(g.dataset.name);
      }
    }
  });
}

function wireMapControls() {
  $("zoomIn").onclick = () => {
    const r = $("map").getBoundingClientRect();
    zoomAt(1.18, r.width / 2, r.height / 2);
  };
  $("zoomOut").onclick = () => {
    const r = $("map").getBoundingClientRect();
    zoomAt(0.85, r.width / 2, r.height / 2);
  };
  $("mapFit").onclick = fitMap;
  $("layout").onchange = () => {
    try { localStorage.setItem("sb.layout", $("layout").value); } catch (e) { /* ignore */ }
    mapIsolate = null;
    mapView.x = 0;
    mapView.y = 0;
    mapView.z = 1;
    mapView.layout = $("layout").value;
    renderMap();
  };
  $("orbit").onchange = () => {
    try { localStorage.setItem("sb.orbit", $("orbit").checked ? "1" : "0"); } catch (e) { /* ignore */ }
    $("map").classList.toggle("orbit", $("orbit").checked);
  };
}

wireMap();
wireMapControls();
