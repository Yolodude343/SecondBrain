// A constellation map. The first control makes one cluster for each value
// (one map per project), the second control makes its child nodes (one node
// per kind). Clicking a node goes in a layer. Groups become nodes until the
// level holds files only.
const MAP_SUB_DIMS = ["area", "stage"];
const KIND_COLORS = ["#5ec8ff", "#7ee787", "#ffb86b", "#ff7b9c", "#b392ff", "#63e6be", "#f2cc60", "#ff9f68", "#8ab4ff", "#d2a8ff", "#7ce7e0", "#f78fb3"];
const PROJECT_COLORS = ["#6cb6ff", "#7ee0c0", "#f7b267", "#f28fb1", "#b79cff", "#8bd450", "#64d8e8", "#e3c46b"];
const AREA_COLORS = ["#75a7ff", "#7fd1ae", "#e9b872", "#d99adf", "#8fd3e8", "#b0c97a"];
const STAGE_COLORS = { idea: "#8aa4c8", draft: "#f0c674", agreed: "#77d39a", built: "#5ec8ff", parked: "#6b7280" };

let mapMeasure = null;
let mapStage = null;
// After a drill the pointer can sit on a new node. Keep the new level bright
// until the person moves the mouse again.
let mapHoverLock = false;

function mapDims() {
  const a = ($("by1") && $("by1").value) || "project";
  const b = ($("by2") && $("by2").value) || "kind";
  const out = [a];
  if (b !== a) out.push(b);
  for (const d of MAP_SUB_DIMS) if (!out.includes(d)) out.push(d);
  return out;
}

function mapValue(it, dim) {
  if (!it || !it.labels) return "";
  return String(it.labels[dim] || "");
}

function mapTitle(value) {
  return value || "Unsorted";
}

function mapPlural(dim) {
  return dim === "area" ? "areas" : dim + "s";
}

function mapTextWidth(text, size, weight) {
  try {
    if (!mapMeasure) mapMeasure = document.createElement("canvas").getContext("2d");
    if (mapMeasure) {
      mapMeasure.font = (weight || 400) + " " + (size || 11) + "px Segoe UI, system-ui, sans-serif";
      return mapMeasure.measureText(String(text)).width;
    }
  } catch (e) { /* no canvas: use a close guess */ }
  return String(text).length * (size || 11) * 0.58;
}

function mapHash(s) {
  let h = 2166136261;
  for (const c of String(s)) h = Math.imul(h ^ c.charCodeAt(0), 16777619);
  return h >>> 0;
}

function mapColor(list, value) {
  return list[mapHash(value) % list.length];
}

function mapDimColor(dim, value) {
  if (dim === "kind") {
    const i = ((S && S.lists && S.lists.kind) || []).indexOf(value);
    return KIND_COLORS[(i < 0 ? mapHash(value) : i) % KIND_COLORS.length];
  }
  if (dim === "area") {
    const i = ((S && S.lists && S.lists.area) || []).indexOf(value);
    return AREA_COLORS[(i < 0 ? mapHash(value) : i) % AREA_COLORS.length];
  }
  if (dim === "stage") return STAGE_COLORS[value] || "#9db4d6";
  return mapColor(PROJECT_COLORS, value || "unsorted");
}

function mapSeeded(seed) {
  let a = seed >>> 0;
  return function next() {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

function mapFresh(it) {
  return lastVisit > 0 && it.mod > lastVisit;
}

function mapNeeded(name) {
  if (!selTask || !selTask.items || !selTask.items.length) return false;
  const low = String(name).toLowerCase();
  return selTask.items.some((x) => String(x).toLowerCase() === low);
}

function mapGroupOrder(dim) {
  return (value) => {
    if (dim === "project") {
      if (!value) return 100000;
      return 0;
    }
    const list = (S && S.lists && S.lists[dim]) || [];
    const i = list.indexOf(value);
    return i < 0 ? 10000 + value.length : i;
  };
}

function mapFileNode(it) {
  return {
    kind: "file",
    key: "f|" + it.name,
    name: it.name,
    title: it.name,
    color: mapDimColor("kind", it.labels.kind),
    items: [it],
    count: 1,
    fresh: mapFresh(it),
    missing: !!it.missing,
    parked: it.labels.stage === "parked",
    need: mapNeeded(it.name),
    current: cur === it.name,
  };
}

function mapChildEntries(items, depth, dims, basePath) {
  const dim = depth < dims.length ? dims[depth] : "";
  const groups = new Map();
  const files = [];
  for (const it of items) {
    const value = dim ? mapValue(it, dim) : "";
    if (dim && (value !== "" || dim === "project")) {
      if (!groups.has(value)) groups.set(value, []);
      groups.get(value).push(it);
    } else {
      files.push(it);
    }
  }
  const out = [];
  const order = mapGroupOrder(dim);
  const values = [...groups.keys()].sort((a, b) => {
    const oa = order(a), ob = order(b);
    if (oa !== ob) return oa - ob;
    return a.localeCompare(b);
  });
  for (const value of values) {
    const its = groups.get(value);
    out.push({
      kind: "group",
      key: "g|" + dim + "|" + value,
      dim: dim,
      value: value,
      title: mapTitle(value),
      color: mapDimColor(dim, value),
      items: its,
      count: its.length,
      fresh: its.some(mapFresh),
      missing: its.some((i) => !!i.missing),
      need: its.some((i) => mapNeeded(i.name)),
      current: cur ? its.some((i) => i.name === cur) : false,
      path: basePath.concat([{ dim: dim, value: value }]),
    });
  }
  files.sort((a, b) => a.name.localeCompare(b.name));
  for (const it of files) out.push(mapFileNode(it));
  return { dim: dim, children: out };
}

function mapRootGroups(items, dims) {
  const groups = new Map();
  const dim = dims[0];
  for (const it of items) {
    const value = mapValue(it, dim);
    if (!groups.has(value)) groups.set(value, []);
    groups.get(value).push(it);
  }
  const order = mapGroupOrder(dim);
  return [...groups.keys()].sort((a, b) => {
    const oa = order(a), ob = order(b);
    if (oa !== ob) return oa - ob;
    return a.localeCompare(b);
  }).map((value) => ({ value: value, items: groups.get(value) }));
}

function mapClusters(items, dims) {
  if (!mapPath.length) {
    return mapRootGroups(items, dims).map((g) => {
      const path = [{ dim: dims[0], value: g.value }];
      const title = mapTitle(g.value);
      return {
        key: "cluster|" + dims[0] + "|" + g.value,
        path: path,
        title: title,
        sub: (dims[0] === "project" ? "project" : dims[0]) + " · " + g.items.length + (g.items.length === 1 ? " file" : " files"),
        color: mapDimColor(dims[0], g.value),
        items: g.items,
        children: mapChildEntries(g.items, 1, dims, path).children,
      };
    });
  }
  const last = mapPath[mapPath.length - 1];
  const title = mapTitle(last.value);
  return [{
    key: "cluster|" + mapPath.map((p) => p.dim + "=" + p.value).join("|"),
    path: mapPath.slice(),
    title: title,
    sub: last.dim + " · " + items.length + (items.length === 1 ? " file" : " files"),
    color: mapDimColor(last.dim, last.value),
    items: items,
    children: mapChildEntries(items, mapPath.length, dims, mapPath.slice()).children,
  }];
}

// Node boxes: the label sits above the dot, the sub line below it.
function mapTop(n) {
  return n.kind === "hub" ? 46 : 25;
}

function mapBottom(n) {
  return n.kind === "hub" ? 30 : n.kind === "group" ? 23 : 7;
}

function mapBox(n) {
  const top = mapTop(n), bottom = mapBottom(n);
  return { x: n.x - n.w / 2, y: n.y - top, w: n.w, h: top + bottom };
}

function mapOverlap(a, b, pad) {
  const ax = a.x - a.w / 2, bx = b.x - b.w / 2;
  const ay = a.y - mapTop(a), by = b.y - mapTop(b);
  const ox = Math.min(ax + a.w, bx + b.w) - Math.max(ax, bx) + pad * 2;
  const oy = Math.min(ay + mapTop(a) + mapBottom(a), by + mapTop(b) + mapBottom(b)) - Math.max(ay, by) + pad * 2;
  if (ox <= 0 || oy <= 0) return null;
  return { x: ox, y: oy };
}

function mapLocalCluster(cluster, seed) {
  const rand = mapSeeded(seed);
  const hub = {
    kind: "hub", x: 0, y: 0, title: cluster.title, sub: cluster.sub,
    color: cluster.color, w: Math.max(108, mapTextWidth(cluster.title, 14, 650) + 28), h: 80,
  };
  hub.bbox = { x: hub.x - hub.w / 2, y: hub.y - mapTop(hub), w: hub.w, h: mapTop(hub) + mapBottom(hub) };
  const n = cluster.children.length;
  const nodes = [];
  cluster.children.forEach((c, i) => {
    const label = cut(c.title, c.kind === "group" ? 24 : 30);
    const w = Math.max(c.kind === "group" ? 66 : 58, mapTextWidth(label, c.kind === "group" ? 11.5 : 11, c.kind === "group" ? 600 : 400) + 16);
    const node = Object.assign({}, c, {
      x: 0, y: 0, w: w, label: label, kind: c.kind,
    });
    const angle = -Math.PI / 2 + (i * Math.PI * 2) / Math.max(n, 1) + (rand() - 0.5) * 0.22;
    const radius = Math.max(225, 70 * Math.sqrt(n + 1)) + (rand() - 0.5) * 38;
    node.x = Math.cos(angle) * radius;
    node.y = Math.sin(angle) * radius;
    node.target = Math.max(210, 64 * Math.sqrt(n + 1)) * (0.9 + rand() * 0.2);
    nodes.push(node);
  });

  // A small force layout makes the web organic. Labels collide as boxes, so
  // long names get room instead of stacking.
  for (let iter = 0; iter < 190; iter++) {
    for (let i = 0; i < nodes.length; i++) {
      for (let j = i + 1; j < nodes.length; j++) {
        const a = nodes[i], b = nodes[j];
        const hit = mapOverlap(a, b, 7);
        if (!hit) continue;
        if (hit.x < hit.y) {
          const dir = a.x <= b.x ? 1 : -1;
          const move = hit.x * 0.24;
          a.x -= dir * move;
          b.x += dir * move;
        } else {
          const dir = a.y <= b.y ? 1 : -1;
          const move = hit.y * 0.24;
          a.y -= dir * move;
          b.y += dir * move;
        }
      }
    }
    for (const node of nodes) {
      const hubHit = mapOverlap(node, hub, 12);
      if (hubHit) {
        if (hubHit.x < hubHit.y) {
          node.x += node.x <= 0 ? -hubHit.x : hubHit.x;
        } else {
          node.y += node.y <= 0 ? -hubHit.y : hubHit.y;
        }
      }
      const dx = node.x, dy = node.y;
      const d = Math.max(1, Math.hypot(dx, dy));
      const pull = (d - node.target) * 0.028;
      node.x -= (dx / d) * pull;
      node.y -= (dy / d) * pull;
      node.x = Math.max(-900, Math.min(900, node.x));
      node.y = Math.max(-760, Math.min(760, node.y));
    }
  }
  // One last pass with collisions only: it removes the small overlaps the
  // springs leave behind.
  for (let iter = 0; iter < 55; iter++) {
    for (let i = 0; i < nodes.length; i++) {
      for (let j = i + 1; j < nodes.length; j++) {
        const a = nodes[i], b = nodes[j];
        const hit = mapOverlap(a, b, 6);
        if (!hit) continue;
        if (hit.x < hit.y) {
          const dir = a.x <= b.x ? 1 : -1;
          const move = hit.x * 0.31;
          a.x -= dir * move;
          b.x += dir * move;
        } else {
          const dir = a.y <= b.y ? 1 : -1;
          const move = hit.y * 0.31;
          a.y -= dir * move;
          b.y += dir * move;
        }
      }
    }
  }
  let minx = hub.bbox.x, maxx = hub.bbox.x + hub.bbox.w;
  let miny = hub.bbox.y, maxy = hub.bbox.y + hub.bbox.h;
  for (const node of nodes) {
    const b = mapBox(node);
    minx = Math.min(minx, b.x);
    maxx = Math.max(maxx, b.x + b.w);
    miny = Math.min(miny, b.y);
    maxy = Math.max(maxy, b.y + b.h);
  }
  return { hub: hub, nodes: nodes, minx: minx, miny: miny, maxx: maxx, maxy: maxy, w: maxx - minx, h: maxy - miny };
}

function mapPack(layouts, width, height) {
  const margin = 46;
  if (!layouts.length) return { w: width, h: height, nodes: [], hubs: [] };
  if (layouts.length === 1) {
    const L = layouts[0];
    const w = Math.max(width, L.w + margin * 2);
    const h = Math.max(height, L.h + margin * 2);
    const dx = (w - L.w) / 2 - L.minx;
    const dy = (h - L.h) / 2 - L.miny;
    return { w: w, h: h, dx: dx, dy: dy, layouts: [{ L: L, dx: dx, dy: dy }] };
  }
  const n = layouts.length;
  const cols = n <= 2 ? n : n <= 4 ? 2 : Math.ceil(Math.sqrt(n));
  const rows = Math.ceil(n / cols);
  const colW = new Array(cols).fill(0);
  const rowH = new Array(rows).fill(0);
  layouts.forEach((L, i) => {
    const c = i % cols, r = Math.floor(i / cols);
    colW[c] = Math.max(colW[c], L.w);
    rowH[r] = Math.max(rowH[r], L.h);
  });
  const gapX = 90, gapY = 70;
  const totalW = colW.reduce((a, b) => a + b, 0) + gapX * (cols - 1) + margin * 2;
  const totalH = rowH.reduce((a, b) => a + b, 0) + gapY * (rows - 1) + margin * 2;
  const w = Math.max(width, totalW);
  const h = Math.max(height, totalH);
  const ox = (w - totalW) / 2 + margin;
  const oy = (h - totalH) / 2 + margin;
  const xs = [];
  let x = ox;
  for (let c = 0; c < cols; c++) { xs.push(x); x += colW[c] + gapX; }
  const ys = [];
  let y = oy;
  for (let r = 0; r < rows; r++) { ys.push(y); y += rowH[r] + gapY; }
  const placed = [];
  layouts.forEach((L, i) => {
    const c = i % cols, r = Math.floor(i / cols);
    const dx = xs[c] + (colW[c] - L.w) / 2 - L.minx;
    const dy = ys[r] + (rowH[r] - L.h) / 2 - L.miny;
    placed.push({ L: L, dx: dx, dy: dy });
  });
  return { w: w, h: h, layouts: placed };
}

function mapStarfield(w, h, seed) {
  const rand = mapSeeded(seed);
  let s = "";
  for (let i = 0; i < 90; i++) {
    const x = rand() * w, y = rand() * h;
    const r = 0.5 + rand() * 1.3;
    const o = 0.12 + rand() * 0.5;
    s += '<circle class="star" cx="' + x.toFixed(1) + '" cy="' + y.toFixed(1) + '" r="' + r.toFixed(1) + '" fill="#bcd8ff" opacity="' + o.toFixed(2) + '"/>';
  }
  for (let i = 0; i < 5; i++) {
    const x = rand() * w, y = rand() * h, r = 40 + rand() * 80;
    s += '<circle class="bokeh" cx="' + x.toFixed(1) + '" cy="' + y.toFixed(1) + '" r="' + r.toFixed(1) + '" fill="#3d8bff" opacity="0.035"/>';
  }
  return s;
}

function mapNodeSVG(n) {
  const isHub = n.kind === "hub";
  const isGroup = n.kind === "group";
  const r = isHub ? 9 : isGroup ? 6.5 : 4;
  const halo = isHub ? 34 : isGroup ? 17 : 11;
  let cls = "node " + (isHub ? "hub" : isGroup ? "group" : "file");
  if (n.fresh) cls += " fresh";
  if (n.need) cls += " need";
  if (n.missing) cls += " missing";
  if (n.parked) cls += " parked";
  if (n.current) cls += " sel";
  if (n.dim) cls += " dim";
  let s = '<g class="' + cls + '"';
  if (isHub) {
    s += ' data-hub="1" data-key="' + esc(n.key) + '" tabindex="0" role="button"';
    s += ' aria-label="' + esc(n.title + ". " + (mapPath.length ? "Go back one group" : "Show only this map")) + '"';
  } else if (isGroup) {
    s += ' data-group="' + esc(n.key) + '" data-key="' + esc(n.key) + '" tabindex="0" role="button"';
    s += ' aria-label="' + esc(n.title + ", " + n.count + (n.count === 1 ? " file. Go in." : " files. Go in.")) + '"';
  } else {
    s += ' data-name="' + esc(n.name) + '" data-key="' + esc(n.key) + '" tabindex="0" role="button"';
    s += ' aria-label="' + esc(n.name + ". Open.") + '"';
  }
  s += ">";
  const tip = isHub ? (n.title + " — " + n.sub) : isGroup ? (n.title + " — " + n.count + (n.count === 1 ? " file. Click to go in." : " files. Click to go in.")) : n.name;
  s += "<title>" + esc(tip) + "</title>";
  const top = mapTop(n);
  const bottom = mapBottom(n);
  s += '<rect class="hit" x="' + (n.x - n.w / 2) + '" y="' + (n.y - top) + '" width="' + n.w + '" height="' + (top + bottom) + '" rx="9"/>';
  s += '<circle class="halo" cx="' + n.x + '" cy="' + n.y + '" r="' + halo + '" fill="' + n.color + '"/>';
  if (n.fresh && !isHub) s += '<circle class="pulse" cx="' + n.x + '" cy="' + n.y + '" r="' + (r + 5) + '" fill="none" stroke="' + n.color + '"/>';
  if (n.need && !isHub) s += '<circle class="needring" cx="' + n.x + '" cy="' + n.y + '" r="' + (r + 5.5) + '" fill="none"/>';
  if (isGroup) s += '<circle class="ring" cx="' + n.x + '" cy="' + n.y + '" r="' + (r + 3.5) + '" fill="none" stroke="' + n.color + '"/>';
  if (isHub) {
    s += '<circle class="ring" cx="' + n.x + '" cy="' + n.y + '" r="17" fill="none" stroke="' + n.color + '"/>';
    s += '<circle class="ring inner" cx="' + n.x + '" cy="' + n.y + '" r="11" fill="none" stroke="' + n.color + '"/>';
  }
  s += '<circle class="dot" cx="' + n.x + '" cy="' + n.y + '" r="' + r + '" fill="' + n.color + '"/>';
  if (n.current && !isHub) s += '<circle class="selring" cx="' + n.x + '" cy="' + n.y + '" r="' + (r + 6) + '" fill="none"/>';
  if (isHub) {
    s += '<text class="nlabel" x="' + n.x + '" y="' + (n.y - 28) + '" text-anchor="middle">' + esc(cut(n.title, 30)) + "</text>";
    s += '<text class="nsub" x="' + n.x + '" y="' + (n.y + 29) + '" text-anchor="middle">' + esc(n.sub) + "</text>";
  } else {
    s += '<text class="nlabel" x="' + n.x + '" y="' + (n.y - 11) + '" text-anchor="middle">' + esc(n.label) + "</text>";
    if (isGroup) {
      s += '<text class="nsub" x="' + n.x + '" y="' + (n.y + 20) + '" text-anchor="middle">' + n.count + (n.count === 1 ? " file" : " files") + "</text>";
    }
  }
  s += "</g>";
  return s;
}

function mapSoftEdges(children) {
  const edges = [];
  if (children.length < 2 || children.length > 28) return edges;
  const sets = children.map((c) => {
    const set = new Set();
    for (const it of c.items) {
      set.add(it.name.toLowerCase());
      for (const l of it.labels.link || []) set.add(String(l).toLowerCase());
    }
    return set;
  });
  for (let i = 0; i < children.length; i++) {
    for (let j = i + 1; j < children.length; j++) {
      let n = 0;
      for (const it of children[i].items) {
        for (const l of it.labels.link || []) {
          if (sets[j].has(String(l).toLowerCase())) n++;
        }
      }
      for (const it of children[j].items) {
        for (const l of it.labels.link || []) {
          if (sets[i].has(String(l).toLowerCase())) n++;
        }
      }
      if (n > 0) edges.push({ a: children[i].key, b: children[j].key, n: n });
    }
  }
  edges.sort((a, b) => b.n - a.n);
  return edges.slice(0, 16);
}

function mapEdgeSVG(a, b, cls, title) {
  let s = '<path class="edge ' + cls + '" data-a="' + esc(a.key) + '" data-b="' + esc(b.key) + '" d="M' + a.x + " " + a.y + " L" + b.x + " " + b.y + '">';
  if (title) s += "<title>" + esc(title) + "</title>";
  s += "</path>";
  return s;
}

function mapEmptyText() {
  if (!S || !S.counts.items) {
    return "No items yet. Drop a file here, or into<br><code>" + esc(S ? S.itemsDir : "items\\") + "</code>";
  }
  if (filter === "unsorted") return "Every item has a project.";
  if (filter === "unread") return "Every file can be read.";
  if (mapPath.length) return "This group is empty. Use Back to go up.";
  return "Nothing to show.";
}

function mapResetPath() {
  mapPath = [];
  mapView.fitKey = "";
  mapHoverLock = true;
  renderMap();
}

function mapBack() {
  if (!mapPath.length) return;
  mapPath = mapPath.slice(0, -1);
  mapView.fitKey = "";
  mapHoverLock = true;
  renderMap();
}

function mapDrill(path) {
  mapPath = path.slice();
  mapView.fitKey = "";
  mapHoverLock = true;
  renderMap();
}

function mapFocusCluster(cluster) {
  if (!cluster || !cluster.path || !cluster.path.length) return;
  mapPath = cluster.path.slice();
  mapView.fitKey = "";
  mapHoverLock = true;
  renderMap();
}

function mapActivate(node) {
  if (!node) return;
  if (node.dataset.name) {
    openItem(node.dataset.name);
    return;
  }
  if (node.dataset.group) {
    const g = mapStage && mapStage.groups ? mapStage.groups[node.dataset.key] : null;
    if (g) mapDrill(g.path);
    return;
  }
  if (node.dataset.hub) {
    if (!mapPath.length) {
      const h = mapStage && mapStage.hubs ? mapStage.hubs[node.dataset.key] : null;
      if (h) mapFocusCluster(h.cluster);
    } else {
      mapBack();
    }
  }
}

function renderCrumbs() {
  const box = $("crumbs");
  if (!box) return;
  box.replaceChildren();
  const dims = mapDims();
  const root = el("button", "crumb" + (mapPath.length ? "" : " on"), "All " + mapPlural(dims[0]));
  root.type = "button";
  root.title = "Show all " + mapPlural(dims[0]);
  root.onclick = () => {
    mapPath = [];
    mapView.fitKey = "";
    mapHoverLock = true;
    renderMap();
  };
  box.append(root);
  mapPath.forEach((p, i) => {
    box.append(el("span", "sep", "›"));
    const b = el("button", "crumb" + (i === mapPath.length - 1 ? " on" : ""), mapTitle(p.value));
    b.type = "button";
    b.title = "Show " + p.dim + ": " + mapTitle(p.value);
    b.onclick = () => {
      mapPath = mapPath.slice(0, i + 1);
      mapView.fitKey = "";
      mapHoverLock = true;
      renderMap();
    };
    box.append(b);
  });
  const back = $("mapBack");
  if (back) back.disabled = !mapPath.length;
  if (!mapPath.length) {
    const hint = el("span", "maphint", S && S.counts.items ? "Click a group node to go in." : "");
    box.append(hint);
  }
}

function renderMap() {
  const wrap = $("map");
  if (!S || today) return;
  const width = Math.max(Math.round(wrap.clientWidth || 600), 360);
  const height = Math.max(Math.round(wrap.clientHeight || 600), 420);
  const dims = mapDims();
  if (mapPath.some((p) => !dims.includes(p.dim))) mapPath = [];
  let items = visible();
  for (const p of mapPath) items = items.filter((it) => mapValue(it, p.dim) === p.value);
  renderCrumbs();
  if (!S.counts.items || !items.length) {
    wrap.innerHTML = '<div class="mapempty">' + mapEmptyText() + "</div>";
    mapContent = { w: width, h: height };
    mapStage = null;
    return;
  }

  const clusters = mapClusters(items, dims);
  const layouts = clusters.map((c, i) => mapLocalCluster(c, mapHash(c.key) + i));
  const packed = mapPack(layouts, width, height);
  const groups = {};
  const hubs = {};
  const nodes = [];
  const edges = [];
  packed.layouts.forEach((entry, ci) => {
    const L = entry.L, dx = entry.dx, dy = entry.dy;
    const cluster = clusters[ci];
    const hub = Object.assign({}, L.hub, { x: L.hub.x + dx, y: L.hub.y + dy, key: "h|" + ci });
    hub.cluster = cluster;
    hubs[hub.key] = hub;
    nodes.push(hub);
    const childNodes = L.nodes.map((n) => Object.assign({}, n, { x: n.x + dx, y: n.y + dy }));
    childNodes.forEach((n) => {
      groups[n.key] = n;
      nodes.push(n);
      edges.push({ a: hub, b: n, cls: "spoke", title: hub.title + " › " + n.title });
    });
    const soft = mapSoftEdges(childNodes);
    for (const e of soft) {
      const a = childNodes.find((n) => n.key === e.a);
      const b = childNodes.find((n) => n.key === e.b);
      if (a && b) edges.push({ a: a, b: b, cls: "soft", title: e.n + (e.n === 1 ? " shared link" : " shared links") });
    }
  });

  const needSet = selTask && selTask.items && selTask.items.length
    ? new Set(selTask.items.map((x) => String(x).toLowerCase()))
    : null;
  const dim = new Set();
  for (const n of nodes) {
    if (n.kind === "hub") continue;
    if (needSet && !n.need) dim.add(n.key);
  }
  mapDim = dim;

  const contentW = packed.w, contentH = packed.h;
  // The viewBox is the panel size, not the content size. FitMap moves and
  // scales the content. A content-sized viewBox would scale it a second time.
  let s = '<svg viewBox="0 0 ' + width + " " + height + '" width="100%" height="100%" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Node map">';
  s += "<defs>";
  packed.layouts.forEach((entry, i) => {
    s += '<radialGradient id="mhalo' + i + '"><stop offset="0%" stop-color="' + entry.L.hub.color + '" stop-opacity=".075"/><stop offset="58%" stop-color="' + entry.L.hub.color + '" stop-opacity=".032"/><stop offset="100%" stop-color="' + entry.L.hub.color + '" stop-opacity="0"/></radialGradient>';
  });
  s += "</defs>";
  s += '<g id="vp" transform="translate(' + mapView.x + " " + mapView.y + ") scale(" + mapView.z + ')"><g class="mapstage">';
  s += mapStarfield(contentW, contentH, mapHash(dims.join("|") + contentW + "x" + contentH));
  packed.layouts.forEach((entry, i) => {
    const L = entry.L;
    const radius = Math.max(130, Math.max(L.maxx - L.minx, L.maxy - L.miny) * 0.7);
    s += '<circle class="clusterhalo" cx="' + (L.hub.x + entry.dx) + '" cy="' + (L.hub.y + entry.dy) + '" r="' + radius + '" fill="url(#mhalo' + i + ')"/>';
  });
  for (const e of edges) {
    if (e.cls === "soft") s += mapEdgeSVG(e.a, e.b, "soft", e.title);
  }
  for (const e of edges) {
    if (e.cls === "spoke") s += mapEdgeSVG(e.a, e.b, "spoke", e.title);
  }
  for (const n of nodes) {
    if (n.kind !== "hub") continue;
    s += mapNodeSVG(Object.assign({}, n, { dim: dim.has(n.key) }));
  }
  for (const n of nodes) {
    if (n.kind === "hub") continue;
    s += mapNodeSVG(Object.assign({}, n, { dim: dim.has(n.key) }));
  }
  s += "</g></g></svg>";
  wrap.innerHTML = s;
  mapStage = { groups: groups, hubs: hubs };
  mapContent = { w: contentW, h: contentH };
  updateShowAll();
  const fitKey = dims.join(",") + ":" + mapPath.map((p) => p.dim + "=" + p.value).join(">") + ":" + filter + ":" + width + "x" + height + ":" + Math.round(contentW / 70) + "x" + Math.round(contentH / 70);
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
  mapView.z = Math.min(3.2, Math.max(0.18, mapView.z * factor));
  mapView.x = mx - wx * mapView.z;
  mapView.y = my - wy * mapView.z;
  applyMapTransform();
}

function fitMap() {
  const wrap = $("map");
  if (!wrap || today) return;
  const width = Math.max(wrap.clientWidth || 600, 360);
  const height = Math.max(wrap.clientHeight || 600, 420);
  const z = Math.min(1.45, Math.max(0.18, Math.min((width - 34) / Math.max(mapContent.w, 1), (height - 34) / Math.max(mapContent.h, 1))));
  mapView.z = z;
  mapView.x = (width - mapContent.w * z) / 2;
  mapView.y = (height - mapContent.h * z) / 2;
  applyMapTransform();
}

function highlightMap(key) {
  const map = $("map");
  const near = new Set([key]);
  map.querySelectorAll(".edge").forEach((e) => {
    const a = e.dataset.a, b = e.dataset.b;
    if (a === key || b === key) {
      near.add(a);
      near.add(b);
      e.classList.add("hot");
    } else {
      e.classList.remove("hot");
    }
  });
  map.querySelectorAll(".node").forEach((n) => {
    n.classList.toggle("dim", n.dataset.key !== key && !near.has(n.dataset.key));
  });
}

function clearHover() {
  const map = $("map");
  map.querySelectorAll(".edge.hot").forEach((e) => e.classList.remove("hot"));
  map.querySelectorAll(".node").forEach((n) => {
    n.classList.toggle("dim", mapDim.has(n.dataset.key));
  });
}

function wireMap() {
  const map = $("map");
  map.addEventListener("pointerdown", (e) => {
    if (e.button !== 0) return;
    const g = e.target.closest ? e.target.closest(".node") : null;
    mapMoved = false;
    if (g) {
      mapTap = { key: g.dataset.key, node: g, sx: e.clientX, sy: e.clientY };
      try { map.setPointerCapture(e.pointerId); } catch (err) { /* no capture */ }
      return;
    }
    mapPan = { sx: e.clientX, sy: e.clientY, ox: mapView.x, oy: mapView.y };
    map.classList.add("panning");
    try { map.setPointerCapture(e.pointerId); } catch (err) { /* no capture */ }
  });
  map.addEventListener("pointermove", (e) => {
    mapHoverLock = false;
    if (mapTap) {
      if (Math.abs(e.clientX - mapTap.sx) + Math.abs(e.clientY - mapTap.sy) > 6) {
        mapPan = { sx: mapTap.sx, sy: mapTap.sy, ox: mapView.x, oy: mapView.y };
        mapTap = null;
        mapMoved = true;
        map.classList.add("panning");
      } else {
        return;
      }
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
  map.addEventListener("pointerup", (e) => {
    if (mapTap) {
      const g = mapTap.node;
      mapTap = null;
      map.classList.remove("panning");
      if (g && !mapMoved) mapActivate(g);
      return;
    }
    if (mapPan) {
      mapPan = null;
      map.classList.remove("panning");
    }
  });
  map.addEventListener("pointercancel", () => {
    mapTap = null;
    mapPan = null;
    map.classList.remove("panning");
  });
  map.addEventListener("wheel", (e) => {
    e.preventDefault();
    const r = map.getBoundingClientRect();
    zoomAt(e.deltaY < 0 ? 1.12 : 0.89, e.clientX - r.left, e.clientY - r.top);
  }, { passive: false });
  map.addEventListener("mouseover", (e) => {
    if (mapHoverLock) return;
    const g = e.target.closest ? e.target.closest(".node") : null;
    if (g) highlightMap(g.dataset.key);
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
        mapActivate(g);
      }
    }
  });
}

function wireMapControls() {
  const back = $("mapBack");
  if (back) back.onclick = mapBack;
  $("zoomIn").onclick = () => {
    const r = $("map").getBoundingClientRect();
    zoomAt(1.18, r.width / 2, r.height / 2);
  };
  $("zoomOut").onclick = () => {
    const r = $("map").getBoundingClientRect();
    zoomAt(0.85, r.width / 2, r.height / 2);
  };
  $("mapFit").onclick = fitMap;
}

wireMap();
wireMapControls();
