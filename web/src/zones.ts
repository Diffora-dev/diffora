// The zones map: zones (a station's `group`) in an aligned grid, stations as
// equal tiles in them, and at close range each tile's files as boxes. Roads
// between tiles: the lines this PR crosses in orange, the rest grey. Pan and
// zoom move one camera; what is drawn depends on how far in it is.

import { conflictStations, conflictText, connChange, edgeClasses, onlyNewFiles, statusText, UNOWNED_ID, untested, type Analysis } from "./model.ts";
import { base } from "./filerows.ts";
import type { Cover, EdgeData, Report, StationData } from "./types.ts";
import type { MiniSource } from "./minimap.ts";
import { HEAD, LABEL, LABEL_MAX, PAD, dotPlan, labelChars, labelFits, labelText, layoutTile, layoutZones, namedInside, leaderPath, placeLabels as placeLabelBoxes, roadPath, roundPath, routeRoads, type Box, type FileBox, type FileItem, type StationIn } from "./zones-layout.ts";

export { UNOWNED_ID };

/** What the map shows and does; the same calls the old metro map offered, so the page around it did not change. */
export interface MapView {
  select(id: string | null): void;
  fit(): void;
  frame(ids: string[], fill?: number, pad?: number): void;
  frameTouched(): void;
  /** Dots run along the lines the PR touches; off, they are hidden and stop. */
  setDots(on: boolean): void;
  /** Show the map as the PR left it (after) or as it was before: same layout, different lines and files. */
  setView(v: "before" | "after"): void;
  /** Light up some files and the stations they sit in, and dim the rest; null clears it. */
  mark(files: string[] | null, stations?: string[]): void;
  zoomBy(factor: number): void;
  /** What the minimap needs: the world, its tiles and the part of it on screen. */
  mini(): MiniSource;
  /** The station and file nearest the middle of what is on screen. */
  focus(): { station: string | null; file: string | null };
  /** Zoom to one file's box, close enough to read its name. False when the file has no box. */
  frameFile(path: string): boolean;
  /** The camera's scale now, the scale that fits the whole map, and the scale that fits one tile. */
  scales(): { k: number; fit: number; tile: number };
  /** The camera as it is, and a way to put it back (after a reload from a save). */
  camera(): { x: number; y: number; k: number };
  setCamera(c: { x: number; y: number; k: number }): void;
  has(id: string): boolean;
  /** The colour of the zone a station is drawn in. */
  colorOf(id: string): string | undefined;
  destroy(): void;
}

export interface ZonesOpts {
  report: Report;
  analysis: Analysis;
  /** Edges to draw, with their index in report.edges. */
  edges: { index: number; edge: EdgeData }[];
  onSelect(id: string | null): void;
  onOpenFile(path: string, stationId: string): void;
  /** Start with the dots running. */
  dots?: boolean;
  /** Set when the page can save the station file: unowned files can then be dragged onto a station or zone, or right-clicked, to give them an owner. */
  onAssign?(paths: string[], target: AssignTarget | null): void;
}

const NS = "http://www.w3.org/2000/svg";
/** The warning sign before a conflicting station's name, text style so it reads without its colour. */
const CONFLICT_MARK = "\u26A0\uFE0E ";
/** The zoom at which named file rows show their names: 11px text is then about 7px on screen. */
const NAMES_FROM = 0.64;
/** The zoom at which a line's label is drawn: 10px text is then about 10px on screen. Lines this PR crosses show theirs a little earlier. */
const LABELS_FROM = 1;
const LABELS_FROM_LIT = 0.7;
const INSET = { t: 64, b: 104 };
export const HUES = ["#3c62e7", "#f28c1a", "#8c3de1", "#0ea5a5", "#e64d3c", "#1ab366", "#9e9ea8", "#d4537e"];
/** The Unowned zone is always red, whatever its place on the map; no other zone gets red, so it never reads as unowned. */
export const UNOWNED_HUE = "#e64d3c";
const ZONE_HUES = HUES.filter((h) => h !== UNOWNED_HUE);
/** The colour of the zone at `zone` in layout order, given where the Unowned zone is (if there is one). */
export function zoneHue(zone: number, unownedZone?: number): string {
  if (zone === unownedZone) return UNOWNED_HUE;
  const rank = unownedZone !== undefined && zone > unownedZone ? zone - 1 : zone;
  return ZONE_HUES[rank % ZONE_HUES.length]!;
}

/** Where unowned files were dropped: on a station, or on a zone's empty ground (a new station there). */
export interface AssignTarget { station?: string; zone?: string }

function el<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, parent?: Element, text?: string): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  if (text !== undefined) e.textContent = text;
  parent?.appendChild(e);
  return e;
}

/** A name for a row 216 wide: long ones lose their start, since the end is what tells files apart. */
const fit = (s: string, max = 32) => (s.length > max ? "…" + s.slice(s.length - max + 1) : s);
/** A mark on a changed file that does not rely on colour: + new, ~ edited, − deleted (the same glyphs the diff uses). */
const glyph = (it?: { status?: string; sum?: boolean; test?: boolean }): string => (!it || it.sum || it.test ? "" : it.status === "A" ? "+ " : it.status === "D" ? "\u2212 " : it.status === "M" ? "~ " : "");

/** The shapes that say new (a second outline inside) and edited (a bar down the left edge) apart from colour. Deleted is dashed, in CSS. */
function fileMark(parent: Element, b: Box, it?: { status?: string; sum?: boolean; test?: boolean }): void {
  if (!it || it.sum || it.test) return;
  if (it.status === "M") el("rect", { x: b.x + 1.5, y: b.y + 3, width: 3, height: Math.max(2, b.h - 6), rx: 1.5, class: "fmk mod" }, parent);
  else if (it.status === "A") el("rect", { x: b.x + 2.5, y: b.y + 2.5, width: Math.max(2, b.w - 5), height: Math.max(2, b.h - 5), rx: 2.5, class: "fmk add" }, parent);
}

/** The last two parts of a path: enough to tell two `__init__.py` apart. */
const tail = (p: string) => p.split("/").slice(-2).join("/");
const isLocale = (p: string) => p.endsWith(".json");

/** The stations as drawn: the report's, plus one for files no station owns. */
export function zoneStations(report: Report): StationData[] {
  const out = report.stations.map((s) => ({ ...s, group: s.group || (s.outside ? "Outside this repo" : "Stations") }));
  if (report.unowned.length) out.push({ id: UNOWNED_ID, name: "Unowned files", group: "Unowned", outside: false, changes: report.unowned });
  return out;
}

/** Station ids in the order the map reads: top to bottom, left to right. */
export function readingOrder(report: Report, ids: string[]): string[] {
  const L = layoutZones(zoneStations(report).map((s) => stationIn(s, !!report.named)));
  const at = (id: string) => L.tiles.get(id) ?? { x: 0, y: 0 };
  return [...ids].sort((a, b) => at(a).y - at(b).y || at(a).x - at(b).x);
}

/** What the layout needs of a station: its group, and how many boxes its tile must hold. */
export function stationIn(s: StationData, named = false): StationIn {
  const code = s.changes.filter((c) => !isLocale(c.path)).length;
  const locale = s.changes.some((c) => isLocale(c.path)) ? 1 : 0;
  return { id: s.id, group: s.group!, lit: s.changes.length > 0, changed: code + locale, quiet: s.unchanged?.length ?? 0, named };
}

export function createZones(container: HTMLElement, o: ZonesOpts): MapView {
  const { report } = o;
  const stations = zoneStations(report);
  const named = !!report.named;
  const L = layoutZones(stations.map((s) => stationIn(s, named)));
  const unZone = L.tiles.get(UNOWNED_ID)?.zone;
  const hueOf = (zone: number): string => zoneHue(zone, unZone);

  const svg = el("svg", { class: "zv" + (named ? " named" : ""), "data-z": 0 });
  svg.setAttribute("role", "group");
  svg.setAttribute("aria-label", "Zones and stations. Scroll or press + and - to zoom, drag or use the arrow keys to pan.");
  svg.setAttribute("tabindex", "0");
  const world = el("g", {}, svg);
  const chgClass = (e: EdgeData): string => {
    const c = connChange(e, o.report.beforeKnown);
    return c && c !== "same" ? `chg-${c}` : "";
  };
  const grey = el("g", {});
  const files = el("g", { class: "files" });
  const lit = el("g", {});
  const detail = el("g", { class: "details" });
  /** Line labels, drawn once zoomed in, each on the longest straight stretch of its line. */
  const labelLayer = el("g", { class: "rls" });
  const lineLabels: { els: SVGElement[]; x: number; y: number; lit: boolean }[] = [];
  /** Lines the PR added or removed carry + or − in their label too. */
  const lineGlyph = (e: EdgeData): string => { const c = chgClass(e); return c === "chg-added" ? "+ " : c === "chg-removed" ? "\u2212 " : ""; };
  /** Dots run along the lines the PR touches: lit ones, and the ones it added or removed. Capped so a huge PR does not become a swarm. */
  const dotLayer = el("g", { class: "dots" });
  const dotJobs: { d: string; pts: [number, number][]; cls: string; hue: string }[] = [];
  const dotEls: SVGCircleElement[] = [];
  const MAX_DOT_ROADS = 60;
  const labelJobs: { pts: [number, number][]; text: string; lit: boolean; cls: string }[] = [];

  const zoneTitles: { el: SVGTextElement; z: Box & { name: string } }[] = [];
  const stationNames: { el: SVGTextElement; t: Box; len: number }[] = [];
  /** What a tile needs to draw its files as named rows when someone zooms in on it. */
  const detailSrc = new Map<string, { t: Box; changed: (FileItem & { status?: string; test?: boolean; sum?: boolean })[]; quiet: FileItem[]; scale: number; lit: boolean }>();
  const zoneEls: { g: SVGGElement; z: Box & { name: string; hue: number } }[] = [];
  for (const z of L.zones) {
    const hue = hueOf(z.hue);
    const g = el("g", { class: "z-zone" + (z.hue === unZone ? " unowned" : ""), style: `--z:${hue}` }, world);
    zoneEls.push({ g, z });
    el("rect", { x: z.x, y: z.y, width: z.w, height: z.h, rx: 14, class: "z-r" }, g);
    zoneTitles.push({ el: el("text", { x: z.x + 22, y: z.y + 26, class: "z-t" }, g, z.name.toUpperCase()), z });
  }

  const coversOf = new Map<string, Cover[]>();
  for (const c of report.covers ?? []) coversOf.set(c.file, [...(coversOf.get(c.file) ?? []), c]);
  const hasRisk = (p: string) => (coversOf.get(p) ?? []).some(untested);

  const fileAt = new Map<string, { st: string; b: Box }>();
  const tileEls = new Map<string, SVGGElement>();
  const tileLayer = el("g", {});
  const conflicted = conflictStations(report);
  for (const s of stations) {
    const t = L.tiles.get(s.id)!;
    const isLit = s.changes.length > 0;
    const g = el("g", { class: "tile" + (isLit ? " lit" : "") + (s.outside ? " outside" : ""), "data-id": s.id, style: `--z:${hueOf(t.zone)}`, tabindex: 0, role: "button", "aria-label": s.name }, tileLayer);
    el("rect", { x: t.x, y: t.y, width: t.w, height: t.h, rx: 10, class: "tr" }, g);
    const tn = el("text", { x: t.x + 10, y: t.y + 20, class: "tn" }, g);
    if (conflicted.has(s.id)) el("title", {}, el("tspan", { class: "conflict-mark" }, tn, CONFLICT_MARK), conflictText(report) ?? "");
    tn.append(s.name);
    stationNames.push({ el: tn, t, len: s.name.length + (conflicted.has(s.id) ? CONFLICT_MARK.length : 0) });
    tileEls.set(s.id, g);

    const code = s.changes.filter((c) => !isLocale(c.path));
    const locale = s.changes.filter((c) => isLocale(c.path));
    const changed: (FileItem & { status?: string; test?: boolean; sum?: boolean })[] = code.map((c) => ({ path: c.path, label: named ? tail(c.path) : base(c.path), status: c.status, test: !!c.test }));
    if (locale.length) changed.push({ path: `${locale.length} locale files`, label: `${locale.length} locale files`, status: "M", sum: true });
    const quiet = (s.unchanged ?? []).map((p) => ({ path: p, label: named ? tail(p) : undefined }));
    const f = layoutTile(t, changed, quiet, named);
    if (!named && changed.length + quiet.length > 0) detailSrc.set(s.id, { t, changed, quiet, scale: namedInside(t, changed, quiet.map((q) => ({ ...q, label: tail(q.path) }))).scale, lit: isLit });
    f.changed.forEach((b, i) => {
      const it = changed[i];
      const cls = "fc" + (it?.test ? " test" : "") + (it?.status === "A" ? " add" : it?.status === "D" ? " del" : "") + (it?.sum ? " sum" : "") + (!it?.sum && hasRisk(b.path) ? " risk" : "");
      fileAt.set(b.path, { st: s.id, b });
      const r = el("rect", { x: b.x, y: b.y, width: b.w, height: b.h, rx: 4, class: cls, "data-p": b.path, "data-st": s.id }, files);
      fileMark(files, b, it);
      el("title", {}, r, hasRisk(b.path) ? `${b.path}  ·  changed, with methods no test reaches` : `${b.path}  ·  changed`);
      if (named) {
        el("text", { x: b.x + 8, y: b.y + 16, class: "fl nm" + (it?.status === "A" ? " add" : ""), "font-size": 11 }, files, glyph(it) + (b.label ?? base(b.path)));
      } else if (labelFits(b.w)) {
        const nm = glyph(it) + (b.label ?? base(b.path));
        const max = labelChars(b.w);
        el("text", { x: b.x + 5, y: b.y + 15, class: "fl" + (it?.status === "A" ? " add" : ""), "font-size": 7.2 }, files, nm.length > max ? nm.slice(0, Math.max(1, max - 1)) + "…" : nm);
      }
    });
    f.quiet.forEach((b: FileBox) => {
      fileAt.set(b.path, { st: s.id, b });
      const r = el("rect", { x: b.x, y: b.y, width: b.w, height: b.h, rx: 3, class: named ? "fq nm" : "fq", "data-p": b.path, "data-st": s.id }, files);
      el("title", {}, r, b.path);
      if (named) el("text", { x: b.x + 8, y: b.y + 16, class: "fl nm q", "font-size": 11 }, files, b.label ?? base(b.path));
    });
  }

  // Arrowheads keep one size on screen: apply() sets it from the zoom.
  const defs = el("defs", {}, svg);
  const heads: { m: SVGElement; px: number }[] = [];
  // One pair of arrowheads per zone colour: a road takes the colour of the zone it leaves.
  {
    const m = el("marker", { id: "zah", viewBox: "0 0 10 10", refX: 9, refY: 5, markerUnits: "userSpaceOnUse", markerWidth: 8, markerHeight: 8, orient: "auto" }, defs);
    el("path", { d: "M1 1L9 5L1 9z", style: "fill:var(--l-quiet)" }, m);
    heads.push({ m, px: 8 });
  }
  HUES.forEach((hue, i) => {
    for (const [id, px, op] of [[`zah-l-${i}`, 11, 1]] as const) {
      const m = el("marker", { id, viewBox: "0 0 10 10", refX: 9, refY: 5, markerUnits: "userSpaceOnUse", markerWidth: px, markerHeight: px, orient: "auto" }, defs);
      el("path", { d: "M1 1L9 5L1 9z", fill: hue, "fill-opacity": op }, m);
      heads.push({ m, px });
    }
  });

  // Roads: grey ones sit under the tiles and show in the gaps; the lit ones lie on top.
  const roads: { path: SVGPathElement; a: string; b: string; lit: boolean }[] = [];
  const ids = [...L.tiles.keys()];
  const boxes = ids.map((id) => L.tiles.get(id)!);
  const drawn = o.edges.filter(({ edge }) => L.tiles.has(edge.from) && L.tiles.has(edge.to));
  // lit roads claim their gutters first, so grey ones route around them
  const order = drawn.map((e, i) => i).sort((x, y) => Number(!!drawn[y]!.edge.lit) - Number(!!drawn[x]!.edge.lit));
  const routed: (string | null)[] = [];
  const found = routeRoads(boxes, order.map((i) => [ids.indexOf(drawn[i]!.edge.from), ids.indexOf(drawn[i]!.edge.to)]));
  order.forEach((i, k) => { routed[i] = found[k] ?? null; });
  drawn.forEach(({ edge }, i) => {
    const d = routed[i] ?? roadPath(L.tiles.get(edge.from)!, L.tiles.get(edge.to)!);
    const hue = hueOf(L.tiles.get(edge.from)?.zone ?? 0);
    const hi = HUES.indexOf(hue);
    const color = edge.lit ? `--e:${hue}` : `--h:${hue}`; // plain lines stay grey; the colour shows on hover
    const fresh = onlyNewFiles(report, edge) ? "new-only" : "";
    const dr = roundPath(d); // drawn with rounded corners; `d` stays straight for the labels and leaders
    if (edge.lit) el("path", { d: dr, class: `halo ${fresh}`.trim() }, lit);
    const p = el("path", { d: dr, style: color, class: `rd ${edge.lit ? "lit" : ""} ${edgeClasses(edge)} ${chgClass(edge)} ${fresh}`.replace(/\s+/g, " ").trim(), "data-a": edge.from, "data-b": edge.to, "marker-end": edge.lit ? `url(#zah-l-${hi})` : "url(#zah)" }, edge.lit ? lit : grey);
    el("title", {}, p, [edge.label, statusText(edge)].filter(Boolean).join(" · "));
    roads.push({ path: p, a: edge.from, b: edge.to, lit: !!edge.lit });

    // Close up, a lit road carries on inside the tile to the files behind it.
    const pts = d.slice(1).split(" L").map((q) => q.split(",").map(Number) as [number, number]);
    // The Changed view labels every line; the full map only the ones the PR touches (crossed by changed code, added or removed), so 200 labels do not bury it.
    if (edge.label?.trim() && (report.focus || edge.lit || chgClass(edge))) labelJobs.push({ pts, text: lineGlyph(edge) + labelText(edge.label, LABEL_MAX - lineGlyph(edge).length), lit: !!edge.lit, cls: `${chgClass(edge)} ${fresh}`.trim() });
    const touched = edge.lit || chgClass(edge) === "chg-added" || chgClass(edge) === "chg-removed";
    if (touched && dotJobs.length < MAX_DOT_ROADS) dotJobs.push({ d: dr, pts, cls: `${edge.lit ? "lit" : ""} ${chgClass(edge)} ${fresh}`.replace(/\s+/g, " ").trim(), hue });
    const ends = [{ tile: edge.from, at: pts[0]!, side: "from" }, { tile: edge.to, at: pts[pts.length - 1]!, side: "to" }];
    const seen = new Set<string>();
    for (const w of edge.why ?? []) {
      if (!w.other) continue;
      const mine = fileAt.get(w.file);
      const theirs = fileAt.get(w.other);
      if (!mine || !theirs) continue;
      const pair = mine.st === edge.from && theirs.st === edge.to ? [mine.b, theirs.b] : mine.st === edge.to && theirs.st === edge.from ? [theirs.b, mine.b] : null;
      const key = `${w.file}|${w.other}`;
      if (!pair || seen.has(key) || seen.size >= 8) continue;
      seen.add(key);
      pair.forEach((fb, k) => {
        const e = ends[k]!;
        const leader = leaderPath(L.tiles.get(e.tile)!, e.at, fb, k === 0);
        if (!leader) return;
        el("path", { d: leader, class: "ldh" }, lit);
        el("path", { d: leader, style: color, class: "ld", ...(k === 1 ? { "marker-end": `url(#zah-l-${hi})` } : {}) }, lit);
      });
    }
  });
  drawDots();
  placeLabels();
  world.append(grey, tileLayer, files, detail, lit, dotLayer, labelLayer);

  /** One circle per dot, each moving along its road from first to last end, from→to. SMIL does the moving, so it costs the page nothing per frame. */
  function drawDots(): void {
    for (const job of dotJobs) {
      const plan = dotPlan(job.pts);
      for (const off of plan.offsets) {
        const c = el("circle", { r: 4, cx: 0, cy: 0, class: `dot ${job.cls}`.trim(), style: `--e:${job.hue}` }, dotLayer);
        el("animateMotion", { path: job.d, dur: `${plan.dur.toFixed(2)}s`, begin: `${off.toFixed(2)}s`, repeatCount: "indefinite", calcMode: "linear" }, c);
        dotEls.push(c);
      }
    }
  }

  /** Draws the labels `placeLabels` found room for: a mask, then the text, each LABEL.gap from its line. */
  function placeLabels(): void {
    const room = (b: Box) => ({ x: b.x - 3, y: b.y - 3, w: b.w + 6, h: b.h + 6 });
    const blocked: Box[] = [...L.tiles.values()].map(room);
    for (const zn of L.zones) blocked.push({ x: zn.x, y: zn.y, w: zn.name.length * 11 + 48, h: 40 });
    const jobs = labelJobs.map((j) => ({ pts: j.pts, text: j.text, lit: j.lit }));
    const placed = placeLabelBoxes(blocked, jobs);
    for (const p of placed) {
      const src = labelJobs.find((j) => j.pts === p.job.pts)!;
      const cls = `${p.job.lit ? "lit" : ""} ${src.cls}`.replace(/\s+/g, " ").trim();
      const mask = el("rect", { x: p.box.x, y: p.box.y, width: p.box.w, height: p.box.h, rx: 2, class: `rlm ${cls}`.trim() }, labelLayer);
      const t = el("text", { x: p.x, y: p.y, class: `rl ${cls}`.trim(), "text-anchor": p.vert ? "start" : "middle", "font-size": LABEL.size }, labelLayer, p.job.text);
      lineLabels.push({ els: [mask, t], x: p.box.x + p.box.w / 2, y: p.box.y + p.box.h / 2, lit: p.job.lit });
    }
  }

  container.append(svg);
  svg.classList.toggle("nodots", o.dots === false);
  if (o.dots === false) svg.pauseAnimations?.();

  // ---- camera: x, y, k map a world point to the screen
  const cam = { x: 0, y: 0, k: 1 };
  let userMoved = false;
  const size = () => ({ w: container.clientWidth || 800, h: container.clientHeight || 600 });
  const listeners = new Set<() => void>();
  /** Station and zone names grow as the map shrinks, as far as their box allows, so they can still be read zoomed out. */
  function paintNames(): void {
    const want = 12 / cam.k; // a name about 12px tall on screen, at whatever zoom
    for (const n of stationNames) {
      const fs = Math.max(13, Math.min(want, (n.t.w - 20) / (n.len * 0.62), 20));
      n.el.style.fontSize = fs + "px";
      n.el.setAttribute("y", String(n.t.y + 20 + (fs - 13) * 0.7));
    }
    for (const n of zoneTitles) {
      const fs = Math.max(13, Math.min(want, (n.z.w - 44) / (n.z.name.length * 0.85), 24));
      n.el.style.fontSize = fs + "px";
      n.el.setAttribute("y", String(n.z.y + 26 + (fs - 13) * 0.6));
    }
    const { w, h } = size();
    const vx0 = -cam.x / cam.k, vy0 = -cam.y / cam.k, vx1 = vx0 + w / cam.k, vy1 = vy0 + h / cam.k;
    // A line's label is drawn once it would be readable, and only for the lines on screen.
    const showAll = cam.k >= LABELS_FROM, showLit = cam.k >= LABELS_FROM_LIT;
    for (const l of lineLabels) {
      const on = (l.lit ? showLit : showAll) && l.x > vx0 - 80 && l.x < vx1 + 80 && l.y > vy0 - 20 && l.y < vy1 + 20;
      for (const e of l.els) e.style.display = on ? "inline" : "none";
    }
    // A tile zoomed in on swaps its small boxes for rows with the files' names. Only tiles on screen are drawn, once, when first needed.
    for (const [id, src] of detailSrc) {
      const t = src.t;
      const on = cam.k * src.scale >= NAMES_FROM && t.x < vx1 && t.x + t.w > vx0 && t.y < vy1 && t.y + t.h > vy0;
      let g = details.get(id);
      if (on && !g) g = buildDetail(id, src);
      if (g) g.style.display = on ? "" : "none";
    }
  }
  const details = new Map<string, SVGGElement>();
  function buildDetail(id: string, src: NonNullable<ReturnType<typeof detailSrc.get>>): SVGGElement {
    const { t } = src;
    const g = el("g", { class: "dt" }, detail);
    el("rect", { x: t.x + 3, y: t.y + HEAD - 6, width: t.w - 6, height: t.h - HEAD + 3, rx: 7, class: "dcov" + (src.lit ? " lit" : "") }, g);
    const inner = el("g", { transform: `translate(${t.x + PAD},${t.y + HEAD}) scale(${src.scale})` }, g);
    const quiet = src.quiet.map((q) => ({ ...q, label: tail(q.path) }));
    const rows = namedInside(t, src.changed.map((c) => ({ ...c, label: c.sum ? c.label : tail(c.path) })), quiet).files;
    rows.changed.forEach((b, i) => {
      const it = src.changed[i];
      const cls = "fc" + (it?.test ? " test" : "") + (it?.status === "A" ? " add" : it?.status === "D" ? " del" : "") + (it?.sum ? " sum" : "") + (!it?.sum && hasRisk(b.path) ? " risk" : "");
      el("rect", { x: b.x, y: b.y, width: b.w, height: b.h, rx: 4, class: cls, "data-p": b.path, "data-st": id }, inner);
      fileMark(inner, b, it);
      el("text", { x: b.x + 8, y: b.y + 16, class: "fl nm" + (it?.status === "A" ? " add" : ""), "font-size": 11 }, inner, glyph(it) + fit(b.label ?? base(b.path), 30));
    });
    rows.quiet.forEach((b) => {
      el("rect", { x: b.x, y: b.y, width: b.w, height: b.h, rx: 4, class: "fq nm", "data-p": b.path, "data-st": id }, inner);
      el("text", { x: b.x + 8, y: b.y + 16, class: "fl nm q", "font-size": 11 }, inner, fit(b.label ?? base(b.path)));
    });
    details.set(id, g);
    return g;
  }
  function apply(): void {
    for (const f of listeners) f();
    world.setAttribute("transform", `translate(${cam.x},${cam.y}) scale(${cam.k})`);
    svg.dataset.z = String(cam.k < 0.7 ? 0 : cam.k < 2 ? 1 : cam.k < 5 ? 2 : 3);
    svg.dataset.names = cam.k >= NAMES_FROM ? "1" : "0"; // a file's name is drawn once it would be readable (11px text)
    paintNames();
    const dotR = String(Math.min(7, Math.max(2.5, 4 / cam.k))); // the dots stay about the same size on screen
    for (const c of dotEls) c.setAttribute("r", dotR);
    for (const h of heads) { h.m.setAttribute("markerWidth", String(h.px / cam.k)); h.m.setAttribute("markerHeight", String(h.px / cam.k)); }
  }
  function frameRect(b: Box, fill: number, pad = 0): void {
    const { w, h } = size();
    const uh = h - INSET.t - INSET.b;
    const k = Math.min(((w - 2 * pad) * fill) / b.w, ((uh - 2 * pad) * fill) / b.h, 6);
    cam.k = k;
    cam.x = w / 2 - (b.x + b.w / 2) * k;
    cam.y = INSET.t + uh / 2 - (b.y + b.h / 2) * k;
    apply();
  }
  const worldBox: Box = { x: 0, y: 0, w: L.w, h: L.h };
  const union = (ids: string[]): Box | null => {
    const bs = ids.map((id) => L.tiles.get(id)).filter((b): b is NonNullable<typeof b> => !!b);
    if (!bs.length) return null;
    const x0 = Math.min(...bs.map((b) => b.x));
    const y0 = Math.min(...bs.map((b) => b.y));
    return { x: x0, y: y0, w: Math.max(...bs.map((b) => b.x + b.w)) - x0, h: Math.max(...bs.map((b) => b.y + b.h)) - y0 };
  };

  const onWheel = (e: WheelEvent): void => {
    e.preventDefault();
    const r = svg.getBoundingClientRect();
    const mx = e.clientX - r.left;
    const my = e.clientY - r.top;
    const k2 = Math.min(60, Math.max(0.1, cam.k * Math.exp(-e.deltaY * 0.0015)));
    cam.x = mx - ((mx - cam.x) * k2) / cam.k;
    cam.y = my - ((my - cam.y) * k2) / cam.k;
    cam.k = k2;
    userMoved = true;
    apply();
  };
  svg.addEventListener("wheel", onWheel, { passive: false });
  function zoomAtCentre(factor: number): void {
    const { w, h } = size();
    const cx = w / 2;
    const cy = INSET.t + (h - INSET.t - INSET.b) / 2;
    const k2 = Math.min(60, Math.max(0.1, cam.k * factor));
    cam.x = cx - ((cx - cam.x) * k2) / cam.k;
    cam.y = cy - ((cy - cam.y) * k2) / cam.k;
    cam.k = k2;
    userMoved = true;
    apply();
  }
  let drag: { x: number; y: number; cx: number; cy: number } | null = null;
  let moved = 0;

  // ---- giving unowned files an owner: drag them onto a station or a zone, or right-click them
  /** The unowned files under a pointer: one file's box, or the whole Unowned tile. */
  const unownedAt = (t: Element): string[] | null => {
    if (!o.onAssign) return null;
    const f = t.closest<SVGElement>("rect.fc");
    if (f && f.dataset.st === UNOWNED_ID && !f.classList.contains("sum")) return [f.dataset.p!];
    if (t.closest(".tile")?.getAttribute("data-id") === UNOWNED_ID) return report.unowned.map((c) => c.path);
    return null;
  };
  const outsideIds = new Set(stations.filter((s) => s.outside).map((s) => s.id));
  /** What sits under a point on screen: a station that can own files, or else the ground of a zone. */
  const dropAt = (cx: number, cy: number): AssignTarget | null => {
    const r = svg.getBoundingClientRect();
    const wx = (cx - r.left - cam.x) / cam.k, wy = (cy - r.top - cam.y) / cam.k;
    const inside = (b: Box) => wx >= b.x && wx <= b.x + b.w && wy >= b.y && wy <= b.y + b.h;
    for (const [id, b] of L.tiles) if (id !== UNOWNED_ID && !outsideIds.has(id) && inside(b)) return { station: id };
    for (const { z } of zoneEls) if (z.hue !== unZone && z.name !== "Outside this repo" && inside(z)) return { zone: z.name };
    return null;
  };
  let carry: { paths: string[]; x: number; y: number; on: boolean; ghost?: HTMLElement; at: AssignTarget | null } | null = null;
  const paintDrop = (at: AssignTarget | null): void => {
    for (const [id, g] of tileEls) g.classList.toggle("drop", !!at?.station && at.station === id);
    for (const { g, z } of zoneEls) g.classList.toggle("drop", !!at?.zone && z.hue !== unZone && at.zone === z.name);
  };
  const endCarry = (): void => {
    carry?.ghost?.remove();
    svg.classList.remove("assigning");
    paintDrop(null);
    carry = null;
  };
  svg.addEventListener("contextmenu", (e) => {
    const paths = unownedAt(e.target as Element);
    if (!paths) return;
    e.preventDefault();
    o.onAssign!(paths, null);
  });

  svg.addEventListener("pointerdown", (e) => {
    moved = 0;
    const paths = e.button === 0 ? unownedAt(e.target as Element) : null;
    if (paths?.length) {
      carry = { paths, x: e.clientX, y: e.clientY, on: false, at: null };
      return; // a press on unowned files carries them; it does not pan the map
    }
    drag = { x: e.clientX, y: e.clientY, cx: cam.x, cy: cam.y };
  });
  const onMove = (e: PointerEvent): void => {
    if (carry) {
      if (!carry.on && Math.abs(e.clientX - carry.x) + Math.abs(e.clientY - carry.y) > 6) {
        carry.on = true;
        moved = 10; // no click after a drag
        svg.classList.add("assigning");
        const g = document.createElement("div");
        g.className = "asg-ghost";
        g.textContent = carry.paths.length === 1 ? base(carry.paths[0]!) : `${carry.paths.length} unowned files`;
        document.body.append(g);
        carry.ghost = g;
      }
      if (carry.on && carry.ghost) {
        carry.ghost.style.transform = `translate(${e.clientX + 14}px, ${e.clientY + 10}px)`;
        carry.at = dropAt(e.clientX, e.clientY);
        paintDrop(carry.at);
      }
      return;
    }
    if (!drag) return;
    const dx = e.clientX - drag.x;
    const dy = e.clientY - drag.y;
    moved = Math.max(moved, Math.abs(dx) + Math.abs(dy));
    if (moved > 4) userMoved = true;
    cam.x = drag.cx + dx;
    cam.y = drag.cy + dy;
    apply();
  };
  const onUp = (): void => {
    drag = null;
    if (!carry) return;
    const { on, paths, at } = carry;
    endCarry();
    if (on && at) o.onAssign!(paths, at);
  };
  const PAN: Record<string, [number, number]> = { ArrowLeft: [1, 0], ArrowRight: [-1, 0], ArrowUp: [0, 1], ArrowDown: [0, -1] };
  const ZOOM: Record<string, number> = { "+": 1.25, "=": 1.25, Add: 1.25, "-": 0.8, _: 0.8, Subtract: 0.8 };
  svg.addEventListener("keydown", (e) => {
    if (e.ctrlKey || e.metaKey || e.altKey) return;
    const tile = (e.target as Element).closest?.(".tile");
    if (tile && (e.key === "Enter" || e.key === " ")) o.onSelect(tile.getAttribute("data-id"));
    else if (PAN[e.key]) {
      const [dx, dy] = PAN[e.key]!;
      cam.x += dx * 80;
      cam.y += dy * 80;
      userMoved = true;
      apply();
    } else if (ZOOM[e.key]) zoomAtCentre(ZOOM[e.key]!);
    else return;
    e.preventDefault();
  });
  const onKeyCarry = (e: KeyboardEvent): void => { if (e.key === "Escape" && carry) endCarry(); };
  window.addEventListener("keydown", onKeyCarry);
  window.addEventListener("pointermove", onMove);
  window.addEventListener("pointerup", onUp);

  // ---- hover raises a station's roads; click a file to open it, a tile to select it
  svg.addEventListener("pointerover", (e) => {
    const t = (e.target as Element).closest(".tile");
    const id = t?.getAttribute("data-id");
    for (const r of roads) {
      const on = !!id && (r.a === id || r.b === id);
      r.path.classList.toggle("hot", on);
      if (!r.lit) (on ? lit : grey).appendChild(r.path);
    }
  });
  svg.addEventListener("click", (e) => {
    if (moved > 4) return;
    const target = e.target as Element;
    const f = target.closest<SVGElement>("rect.fc, rect.fq");
    if (f && !f.classList.contains("sum") && +(svg.dataset.z ?? 0) >= 1) {
      o.onOpenFile(f.dataset.p!, f.dataset.st!);
      return;
    }
    const t = target.closest(".tile");
    o.onSelect(t ? t.getAttribute("data-id") : null);
  });

  let ro: ResizeObserver | null = null;
  const refit = () => { if (!userMoved) frameRect(worldBox, 0.96); };
  if (typeof ResizeObserver !== "undefined") {
    ro = new ResizeObserver(refit);
    ro.observe(container);
  }
  refit();

  return {
    setView(v) { svg.dataset.view = v; },
    setDots(on) {
      svg.classList.toggle("nodots", !on);
      if (on) svg.unpauseAnimations?.(); else svg.pauseAnimations?.();
    },
    mark(paths, stations = []) {
      const want = new Set(paths ?? []);
      svg.classList.toggle("picking", paths !== null);
      svg.querySelectorAll<SVGElement>("rect.fc, rect.fq").forEach((r) => r.classList.toggle("pick", want.has(r.dataset.p ?? "")));
      for (const [k, g] of tileEls) g.classList.toggle("in", paths !== null && stations.includes(k));
    },
    select(id) {
      for (const [k, g] of tileEls) g.classList.toggle("sel", k === id);
    },
    fit() { userMoved = false; frameRect(worldBox, 0.96); },
    frame(ids, fill = 0.7, pad = 40) {
      const b = union(ids);
      if (!b) return;
      userMoved = true;
      frameRect(b, fill, pad);
    },
    frameTouched() {
      const ids = o.analysis.touched.map((s) => s.id);
      const b = union(ids);
      userMoved = true;
      frameRect(b ?? worldBox, b ? 0.8 : 0.96, 60);
    },
    zoomBy: zoomAtCentre,
    focus() {
      const { w, h } = size();
      const px = (w / 2 - cam.x) / cam.k;
      const py = (INSET.t + (h - INSET.t - INSET.b) / 2 - cam.y) / cam.k;
      const dist = (b: Box) => Math.hypot(Math.max(b.x - px, 0, px - (b.x + b.w)), Math.max(b.y - py, 0, py - (b.y + b.h)));
      let station: string | null = null;
      let best = Infinity;
      for (const [id, b] of L.tiles) { const d = dist(b); if (d < best) { best = d; station = id; } }
      let file: string | null = null;
      best = Infinity;
      for (const [path, f] of fileAt) { if (f.st !== station) continue; const d = dist(f.b); if (d < best) { best = d; file = path; } }
      return { station, file };
    },
    frameFile(path) {
      const f = fileAt.get(path)?.b;
      if (!f) return false;
      userMoved = true;
      frameRect({ x: f.x + f.w / 2 - f.w * 1.6, y: f.y + f.h / 2 - f.h * 3, w: f.w * 3.2, h: f.h * 6 }, 0.9, 0);
      return true;
    },
    camera: () => ({ ...cam }),
    setCamera(c) {
      cam.x = c.x; cam.y = c.y; cam.k = c.k;
      userMoved = true;
      apply();
    },
    scales() {
      const { w, h } = size();
      const uh = h - INSET.t - INSET.b;
      const T = Math.max(1, ...[...L.tiles.values()].map((b) => b.w));
      const Th = Math.max(1, ...[...L.tiles.values()].map((b) => b.h));
      return { k: cam.k, fit: Math.min((w * 0.96) / L.w, (uh * 0.96) / L.h, 6), tile: Math.min((w * 0.9) / T, (uh * 0.9) / Th, 6) };
    },
    mini: () => ({
      world: { w: L.w, h: L.h },
      tiles: [...L.tiles].map(([id, b]) => ({ id, x: b.x, y: b.y, w: b.w, h: b.h, lit: o.analysis.role.get(id) === "touched" || id === UNOWNED_ID, zone: b.zone })),
      view: () => {
        const { w, h } = size();
        return { x: -cam.x / cam.k, y: -cam.y / cam.k, w: w / cam.k, h: h / cam.k };
      },
      centerOn(wx, wy) {
        const { w, h } = size();
        cam.x = w / 2 - wx * cam.k;
        cam.y = INSET.t + (h - INSET.t - INSET.b) / 2 - wy * cam.k;
        userMoved = true;
        apply();
      },
      onMove(cb) { listeners.add(cb); return () => { listeners.delete(cb); }; },
    }),
    has: (id) => L.tiles.has(id),
    colorOf: (id) => { const t = L.tiles.get(id); return t ? hueOf(t.zone) : undefined; },
    destroy() {
      endCarry();
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      window.removeEventListener("keydown", onKeyCarry);
      ro?.disconnect();
      svg.remove();
    },
  };
}
