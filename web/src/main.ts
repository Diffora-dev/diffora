import { analyze, buildStops, conflictText, connChange, deriveReport, edgeClasses, focusReport, groupsOf, onlyNewFiles, parseReport, UNOWNED_ID, untested, visibleEdges, type Analysis, type Stop } from "./model.ts";
import { createClassic } from "./classic.ts";
import { createStore } from "./comments.ts";
import { openPRComments, openVerdict, paintPendingBanner, toast, type PanelHandle, type VerdictRow } from "./review.ts";
import { createMinimap, type MiniSource } from "./minimap.ts";
import { openEditor } from "./editor.ts";
import { openAssign, showSavedNote } from "./assign.ts";
import { capabilities } from "./caps.ts";
import { h, prWhere } from "./dom.ts";
import { mergeView, openMergeDialog, readMergeState } from "./merge.ts";
import { createChat } from "./chat.ts";
import { reloadAfterSave, setReloader, setViewStateProvider, takeView } from "./viewstate.ts";
import { createOverlay, type Overlay } from "./overlay.ts";
import { decisionStats, drawPanel, type PanelTab } from "./panel.ts";
import type { EdgeData, Report } from "./types.ts";
import { createZones, readingOrder, zoneStations, type AssignTarget, type MapView } from "./zones.ts";

const app = document.getElementById("app") as HTMLElement;

function embedded(): string | null {
  const text = document.getElementById("diffora-data")?.textContent?.trim();
  if (!text || /^__DIFFORA_[A-Z]+__$/.test(text) || text === "null") return null;
  return text;
}

function showDrop(message = ""): void {
  const box = h("div", "drop");
  const p = h("p");
  const code = h("code", "", "diffora match -json");
  const pick = h("button", "btn", "choose a file");
  p.append("Drop the output of ", code, " here, or ", pick);
  box.append(p);
  if (message) box.append(h("div", "err", message));
  const input = document.createElement("input");
  input.type = "file";
  input.accept = "application/json,.json";
  input.hidden = true;
  pick.addEventListener("click", () => input.click());
  input.addEventListener("change", () => input.files?.[0] && read(input.files[0]));
  box.append(input);
  app.replaceChildren(box);
}

function read(file: File): void {
  file.text().then((t) => open(t), () => showDrop("could not read that file"));
}
window.addEventListener("dragover", (e) => e.preventDefault());
window.addEventListener("drop", (e) => {
  e.preventDefault();
  const f = e.dataTransfer?.files?.[0];
  if (f) read(f);
});

function open(text: string): void {
  let report: Report;
  try {
    report = parseReport(text);
  } catch (e) {
    showDrop((e as Error).message);
    return;
  }
  void show(report);
}

const ICON = {
  target: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="7"/><circle cx="12" cy="12" r="2.5" fill="currentColor"/><path d="M12 2v3M12 19v3M2 12h3M19 12h3"/></svg>',
  plus: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>',
  minus: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M5 12h14"/></svg>',
  fit: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5"/></svg>',
};

function iconButton(id: string, label: string, svg: string, onClick: () => void): HTMLButtonElement {
  const b = h("button", "ctl");
  b.type = "button";
  b.id = id;
  b.setAttribute("aria-label", label);
  b.innerHTML = svg; // constant markup above, no report data
  b.addEventListener("click", onClick);
  return b;
}

type DrawnEdge = { index: number; edge: EdgeData };

function toolbarChips(full: Report, touched: number): HTMLElement[] {
  const chip = (text: string, cls: string) => h("span", `schip ${cls}`, text);
  let added = 0, removed = 0;
  for (const d of Object.values(full.diffs ?? {})) { added += d.add; removed += d.del; }
  const chips = [chip(`${full.total} ${full.total === 1 ? "file" : "files"}`, "gray"), chip(`${touched} touched`, "orange")];
  if (full.unowned.length) chips.push(chip(`${full.unowned.length} unowned`, "red"));
  if (full.hidden) chips.push(chip(`${full.hidden} hidden`, "gray"));
  if (full.diffs) chips.push(chip(`+${added} \u2212${removed}`, "green"));
  return chips;
}

function createLegend(mapEl: HTMLElement): { el: HTMLElement; paint(report: Report, full: Report, drawnEdges: DrawnEdge[], before: boolean): void } {
  const br = h("div", "ov br legend");
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(() => mapEl.style.setProperty("--lgh", (br.hidden ? 0 : br.offsetHeight) + "px")).observe(br);
  function paint(report: Report, full: Report, drawnEdges: DrawnEdge[], before: boolean): void {
    const rows: [string, string][] = [];
    const seen = new Set<string>();
    const stations = zoneStations(report);
    const risky = new Set((report.covers ?? []).filter(untested).map((c) => c.file));
    for (const s of stations) {
      for (const c of s.changes) {
        if (c.path.endsWith(".json")) continue;
        if (before && c.status === "A") continue; // new files are not on the map before the PR
        seen.add(c.test ? "ft" : c.status === "A" ? "fa" : c.status === "D" ? "fd" : "fc");
        if (!before && !c.test && risky.has(c.path)) seen.add("fr"); // an outline on top of the file's own colour
      }
      if (s.unchanged?.length) seen.add("fq");
    }
    for (const [cls, text] of [["fc", "~ Edited file"], ["fa", "+ New file"], ["fd", "\u2212 Deleted file"], ["ft", "Test file"], ["fr", "Methods no test reaches"], ["fq", "Other file"]] as const) if (seen.has(cls)) rows.push([cls, text]);
    let note = false;
    if (full.verified) {
      const kinds = new Set<string>();
      for (const { edge } of drawnEdges) {
        const c = connChange(edge, full.beforeKnown);
        if (before && (c === "added" || onlyNewFiles(report, edge))) continue;
        const cls = edgeClasses(edge);
        if (cls.includes("gap")) kinds.add("ln gap");
        else if (cls.includes("rev")) kinds.add("ln rev");
        else if (cls.includes("dash")) kinds.add("ln dash");
        else if (edge.lit && !before) kinds.add("ln hot");
        else kinds.add("ln");
      }
      const lines: [string, string][] = [["ln hot", full.traced ? "Crossed by changed code" : "Next to a change"], ["ln", "Backed by code"], ["ln dash", "Not seen in the code"], ["ln rev", "Used the other way round"], ["ln gap", "Missing from the station file"]];
      for (const l of lines) if (kinds.has(l[0])) rows.push(l);
      note = kinds.has("ln hot");
    }
    br.replaceChildren();
    br.hidden = rows.length === 0;
    if (!rows.length) { mapEl.style.setProperty("--lgh", "0px"); return; }
    br.append(h("div", "lg-h", "Legend"));
    for (const [cls, text] of rows) {
      const row = h("span", "lchip");
      row.append(h("i", cls), text);
      br.append(row);
    }
    if (note) br.append(h("div", "lg-note", "Lines this PR crosses take the colour of the zone they leave. The rest stay grey."));
    mapEl.style.setProperty("--lgh", br.offsetHeight + "px"); // the minimap and the hint sit above the strip
  }
  return { el: br, paint };
}

function paintCrumbs(crumbs: HTMLElement, report: Report, selected: string | null, onRoot: () => void, onStation: (id: string) => void): void {
  crumbs.replaceChildren();
  const root = h("button", "crumb", "Network");
  root.type = "button";
  root.addEventListener("click", onRoot);
  crumbs.append(root);
  if (selected) {
    const name = selected === UNOWNED_ID ? "Unowned files" : report.stations.find((s) => s.id === selected)?.name ?? selected;
    const c = h("button", "crumb", name);
    c.type = "button";
    c.addEventListener("click", () => onStation(selected));
    crumbs.append(h("span", "crumb-sep", "›"), c);
    c.setAttribute("aria-current", "true");
  }
}

function frameStop(view: MapView | null, report: Report, st: Stop | undefined): void {
  if (!view || !st) return;
  if (st.kind === "story") view.mark(st.files ?? [], st.stations ?? []);
  else view.mark(null);
  if (st.kind === "overview") view.fit();
  else if (st.kind === "story") {
    const ids = (st.stations ?? []).filter((id) => view.has(id));
    if (ids.length) view.frame(ids, 0.8, 60);
  }
  else if (st.kind === "lines") {
    const ids = new Set<string>();
    for (const e of report.edges) if (e.lit) { ids.add(e.from); ids.add(e.to); }
    view.frame([...ids].filter((id) => view.has(id)), 0.8, 60);
  }
  else if (st.kind === "attention") view.frame([UNOWNED_ID], 0.5, 120);
  else if (st.id) {
    const ids = new Set<string>([st.id]);
    for (const e of report.edges) {
      if (e.from === st.id) ids.add(e.to);
      if (e.to === st.id) ids.add(e.from);
    }
    view.frame([...ids].filter((id) => view.has(id)), 0.78, 60);
  }
}

function verdictRows(full: Report, stopCount: number, reached: number): VerdictRow[] {
  const rows: VerdictRow[] = [{ mark: "\u2713", tone: "green", text: `${Math.min(reached, stopCount)} / ${stopCount} stops visited` }];
  const d = decisionStats(full);
  if (d.total) rows.push({ mark: "\u2713", tone: "green", text: `${d.answered} of ${d.total} ${d.total === 1 ? "decision" : "decisions"} answered` });
  const risks = full.review?.risks?.length ?? 0;
  if (risks) rows.push({ mark: "\u26a0", tone: "orange", text: `${risks} ${risks === 1 ? "risk" : "risks"} flagged` });
  return rows;
}

type Scope = "changed" | "full";

function createScope(vs: { scope: Scope; opened: Set<string> }, zones: string[], overviewable: boolean, onScope: (s: Scope) => void, onOpenAll: () => void): { seg: HTMLElement; openAll: HTMLButtonElement; paint(): void } {
  const seg = h("div", "seg scopeseg");
  seg.setAttribute("role", "group");
  seg.setAttribute("aria-label", "How much of the repo to draw");
  const scopeBtn = (id: Scope, label: string, hint: string) => {
    const b = h("button", `segb${id === vs.scope ? " on" : ""}`, label);
    b.type = "button";
    b.dataset.scope = id;
    b.title = hint;
    b.addEventListener("click", () => onScope(id));
    seg.append(b);
    return b;
  };
  const scopeChanged = scopeBtn("changed", "Changed", "Only the changed files and the files one call or import away");
  const scopeFull = scopeBtn("full", "Full architecture", "Every station in the repo");
  const openAll = h("button", "sbtn", "Open all zones");
  openAll.type = "button";
  openAll.hidden = true;
  openAll.addEventListener("click", () => {
    const every = vs.opened.size >= zones.length;
    if (every) vs.opened.clear(); else for (const z of zones) vs.opened.add(z);
    onOpenAll();
  });
  function paint(): void {
    scopeChanged.classList.toggle("on", vs.scope === "changed");
    scopeFull.classList.toggle("on", vs.scope === "full");
    openAll.hidden = !(overviewable && vs.scope === "full");
    openAll.textContent = vs.opened.size >= zones.length ? "Collapse to zones" : "Open all zones";
  }
  return { seg, openAll, paint };
}

function createTabs(panes: Record<"map" | "classic", HTMLElement>): { el: HTMLElement; set(id: "map" | "classic"): void } {
  const el = h("div", "tabs");
  el.setAttribute("role", "tablist");
  const tabBtn = (id: "map" | "classic", label: string) => {
    const b = h("button", "tab", label);
    b.type = "button";
    b.setAttribute("role", "tab");
    b.dataset.tab = id;
    b.addEventListener("click", () => set(id));
    el.append(b);
  };
  tabBtn("map", "Map");
  tabBtn("classic", "Classic Diff");
  function set(id: "map" | "classic"): void {
    panes.map.hidden = id !== "map";
    panes.classic.hidden = id !== "classic";
    el.querySelectorAll<HTMLElement>(".tab").forEach((t) => { const on = t.dataset.tab === id; t.classList.toggle("on", on); t.setAttribute("aria-selected", String(on)); });
  }
  return { el, set };
}

const LEVELS = ["Repo", "Zone", "File", "Code"] as const;

type LevelTarget = { view: MapView | null; overlay: Overlay | null; report: Report; analysis: Analysis; selected: string | null };

function createLevelPill(mapEl: HTMLElement, canvas: HTMLElement, now: () => LevelTarget, signal: AbortSignal): { el: HTMLElement; paint(): void } {
  let forced: number | null = null;
  const el = h("div", "lvlpill");
  el.setAttribute("role", "group");
  el.setAttribute("aria-label", "Zoom level");
  const lvBtns = LEVELS.map((n) => {
    const b = h("button", "lv", n);
    b.type = "button";
    b.addEventListener("click", () => jump(n));
    el.append(b);
    return b;
  });
  function level(): number {
    if (mapEl.querySelector(".ovl:not([hidden])")) return 3;
    if (forced !== null) return forced;
    const { view } = now();
    if (!view) return 0;
    const { k, fit } = view.scales();
    const z = Number(canvas.querySelector<SVGElement>(".zv")?.dataset.z ?? 0);
    if (z >= 2) return 2;
    return k > 1.4 * fit ? 1 : 0;
  }
  function paint(): void {
    const at = level();
    lvBtns.forEach((b, i) => { b.classList.toggle("on", i === at); b.setAttribute("aria-pressed", String(i === at)); });
  }
  function jump(name: (typeof LEVELS)[number]): void {
    const { view, overlay, report, analysis, selected } = now();
    if (!view) return;
    overlay?.close();
    const all = zoneStations(report);
    const at = view.focus();
    const id = at.station ?? selected ?? analysis.touched[0]?.id ?? (report.unowned.length ? UNOWNED_ID : undefined);
    const st = all.find((s) => s.id === id);
    forced = LEVELS.indexOf(name);
    if (name === "Repo") view.fit();
    else if (!id || !st) { forced = null; return; }
    else if (name === "Zone") view.frame(all.filter((s) => s.group === st.group).map((s) => s.id).filter((x) => view.has(x)), 0.95, 20);
    else {
      const file = at.file ?? (st.changes.find((c) => !c.test) ?? st.changes[0])?.path;
      if (name === "File") { if (!file || !view.frameFile(file)) view.frame([id], 0.95, 10); }
      else { forced = null; if (file) overlay?.open(file); }
    }
    setTimeout(paint, 0);
  }
  mapEl.addEventListener("wheel", () => { forced = null; paint(); }, { passive: true });
  mapEl.addEventListener("pointerdown", (e) => { if (!(e.target as Element).closest(".lvlpill")) { forced = null; paint(); } });
  mapEl.addEventListener("click", () => setTimeout(paint, 0));
  window.addEventListener("keyup", () => setTimeout(paint, 0), { signal });
  return { el, paint };
}

function mapHint(report: Report): string {
  return report.stations.some((s) => s.collapsed) ? "Each box is a zone of stations. Click one to open it, or use Open all zones. Scroll to zoom, drag to move." : "Scroll to zoom, drag to move. Click a station to zoom to it, then a file to read it";
}

function toolbarName(report: Report): HTMLElement[] {
  const brand = h("span", "tb-name");
  const logo = h("span", "tb-logo");
  logo.setAttribute("aria-hidden", "true");
  logo.innerHTML = '<svg viewBox="0 0 28 28" width="22" height="22"><path d="M7 20 L12 20 L17 9 L21 9" fill="none" stroke="#fff" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/><circle cx="7" cy="20" r="2.5" fill="#fff"/><circle cx="21" cy="9" r="2.5" fill="#fff"/></svg>';
  brand.append(logo, "Diffora");
  return [brand, h("span", "tb-range", report.pr ? `${report.pr.base}\u2026${report.pr.head}` : report.base ? `${report.base}…${report.head || "HEAD"}` : report.head || "HEAD"), h("span", "grow")];
}

function createFlow(onToggle: (on: boolean) => void): { el: HTMLButtonElement; on(): boolean } {
  const reduceMotion = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  let on = !reduceMotion;
  const el = h("button", "sbtn dotsbtn", "Flow");
  el.type = "button";
  el.title = reduceMotion ? "Your system asks for less motion, so the dots stay off" : "Dots running along the lines this PR touches";
  el.disabled = reduceMotion;
  const paint = (): void => el.setAttribute("aria-pressed", String(on));
  el.addEventListener("click", () => { on = !on; paint(); onToggle(on); });
  paint();
  return { el, on: () => on };
}

type When = "before" | "after";

function createWhen(beforeKnown: boolean, onPick: (w: When) => void): { el: HTMLElement; paint(w: When): void } {
  const el = h("div", "seg viewseg");
  const btn = (id: When, label: string) => {
    const b = h("button", "segb", label);
    b.type = "button";
    b.dataset.view = id;
    b.disabled = id === "before" && !beforeKnown;
    if (b.disabled) b.title = "Needs a build with the code parser: the base commit is scanned to show the map before the PR";
    b.addEventListener("click", () => onPick(id));
    el.append(b);
    return b;
  };
  const before = btn("before", "Before"), after = btn("after", "After");
  return { el, paint(w) { before.classList.toggle("on", w === "before"); after.classList.toggle("on", w === "after"); } };
}

function zoomButtons(now: () => MapView | null): HTMLElement {
  const tr = h("div", "ov tr");
  tr.append(
    iconButton("toChange", "Show what changed", ICON.target, () => now()?.frameTouched()),
    iconButton("zin", "Zoom in", ICON.plus, () => now()?.zoomBy(1.6)),
    iconButton("zout", "Zoom out", ICON.minus, () => now()?.zoomBy(1 / 1.6)),
    iconButton("fit", "Show the whole network", ICON.fit, () => { now()?.fit(); }),
  );
  return tr;
}

function createMerge(at: NonNullable<ReturnType<typeof prWhere>>, shown: string, onMerged: () => void): { button: HTMLButtonElement; banner: HTMLElement } {
  let stale = false;
  const mb = h("button", "sbtn primary", "Merge");
  mb.type = "button";
  mb.hidden = true;
  const banner = h("div", "mbanner");
  banner.setAttribute("role", "status");
  banner.hidden = true;
  const markMerged = (base: string): void => {
    mb.remove();
    banner.textContent = `Merged into ${base}`;
    banner.hidden = false;
    onMerged();
  };
  const take = (s: Awaited<ReturnType<typeof readMergeState>>): boolean => {
    const v = mergeView(s, shown);
    if (v.merged) markMerged(s.base);
    stale = v.button === "reload";
    mb.textContent = stale ? "Reload to merge" : "Merge";
    mb.title = stale ? "New commits arrived since this page was built" : "";
    mb.hidden = !v.button;
    return v.button === "merge";
  };
  readMergeState(at).then(take, () => { mb.hidden = false; });
  mb.addEventListener("click", async () => {
    if (stale) return location.assign(`${location.pathname}?refresh=1`);
    mb.disabled = true;
    try {
      const s = await readMergeState(at);
      if (!take(s)) {
        if (stale) toast("New commits arrived, reload to see them");
        return;
      }
      const done = await openMergeDialog(at, s, shown);
      if (done?.state === "merged") markMerged(done.base);
    } catch (e) {
      toast((e as Error).message);
    } finally {
      mb.disabled = false;
      if (document.activeElement === document.body) mb.focus();
    }
  });
  return { button: mb, banner };
}

function fadingHint(mapEl: HTMLElement): HTMLElement {
  const hint = h("div", "hint", "Scroll to zoom, drag to move. Click a station to zoom to it, then a file to read it");
  const hide = (): void => hint.classList.add("gone");
  mapEl.addEventListener("pointerdown", hide);
  mapEl.addEventListener("wheel", hide, { passive: true });
  setTimeout(hide, 9000);
  return hint;
}

function conflictBanner(full: Report): HTMLElement {
  const el = h("div", "pbanner cbanner");
  const ct = conflictText(full);
  el.hidden = !ct;
  el.setAttribute("role", "status");
  if (ct) el.append(h("span", "pbanner-dot"), h("span", "pbanner-t", ct));
  return el;
}

let teardown: (() => void) | null = null;

async function show(full: Report): Promise<void> {
  teardown?.();
  const life = new AbortController();
  // What the server behind the page can do (nothing, for a saved page). Asked before anything is drawn.
  const caps = await capabilities();
  // Which pull request this is, from the address a server gave the page ("/owner/repo/pull/123"). A saved page has none.
  const where = prWhere();
  // The PR's GitHub comments, when the server behind the page can read and write them.
  const comments = where && caps.comments ? createStore(where) : null;
  // The map starts on what changed and what is one call away; "Full architecture" shows every station.
  const focused = focusReport(full);
  // A big repo opens as an overview, one node for each zone (an architecture diagram should hold about 9 nodes and 12 lines);
  // a click on a zone opens its stations, and a button opens them all.
  const zones = groupsOf(full);
  const overviewable = zones.length >= 2 && full.stations.length > 12;
  const vs = {
    scope: (focused ? "changed" : "full") as "changed" | "full",
    opened: new Set<string>(overviewable ? [] : zones),
    step: 0,
    ptab: "route" as PanelTab,
    place: null as string | null,
    selected: null as string | null,
    when: "after" as "before" | "after",
    showMissing: false,
  };
  const fullView = (): Report => {
    const d = deriveReport(full, vs.opened);
    return d === full ? full : { ...d, stations: d.stations.map((s) => (s.collapsed ? { ...s, unchanged: [] } : s)) }; // a zone node lists its changed files, not its hundreds of others
  };
  let report!: Report, analysis!: Analysis, stops!: Stop[];
  function setReport(next: Report): void {
    report = next;
    analysis = analyze(next);
    stops = buildStops(next, analysis, readingOrder(next, analysis.touched.map((t) => t.id)));
    vs.place = null;
    vs.selected = null;
  }
  setReport(focused ?? fullView());
  let view: MapView | null = null;
  let overlay: Overlay | null = null;
  vs.ptab = report.review ? "summary" : "route";
  let mini: { el: HTMLElement; destroy(): void } | null = null;
  let merged = false;

  // ---- skeleton ----
  const wrap = h("div", "app");
  const panel = h("aside", "panel");
  panel.setAttribute("aria-label", "Review route");
  const main = h("div", "main");
  const mapEl = h("main", "map");
  mapEl.id = "map";
  const canvas = h("div", "cv");
  mapEl.append(canvas);

  // ---- toolbar: what is being compared, and the size of it
  const tb = h("header", "tb");
  tb.append(...toolbarName(report), ...toolbarChips(full, analysis.touched.length));
  const gapCount = full.edges.filter((e) => e.gap).length;
  const gapBtn = h("button", "sbtn", `Missing lines (${gapCount})`);
  gapBtn.type = "button";
  gapBtn.title = "Connections the code has that the station file does not list";
  if (gapCount > 0) tb.append(gapBtn);

  // ---- Changed | Full architecture: how much of the repo the map draws
  const scope = createScope(vs, zones, overviewable, setScope, () => { setReport(fullView()); void renderMap().then(() => view?.fit()); });
  if (focused) tb.append(scope.seg);
  if (overviewable) tb.append(scope.openAll);
  function setScope(s: Scope): void {
    if (s === vs.scope || !focused) return;
    vs.scope = s;
    setReport(s === "changed" ? focused : fullView());
    scope.paint();
    overlay?.close();
    vs.step = 0;
    void renderMap();
  }

  const flow = createFlow((on) => view?.setDots(on));
  tb.append(flow.el);

  // ---- Before | After: the same layout, the PR not applied or applied
  const when = createWhen(!!full.beforeKnown, setWhen);
  let prc: PanelHandle | null = null;
  if (comments) {
    const cb = h("button", "sbtn outline write", "Comment on PR");
    cb.type = "button";
    cb.title = "Read and add to the PR's conversation on GitHub";
    cb.addEventListener("click", () => openComments());
    tb.append(cb);
  }
  if (full.beforeKnown || full.diffs) tb.append(when.el);
  function setWhen(w: When): void {
    vs.when = w;
    when.paint(w);
    view?.setView(w);
    legend.paint(report, full, drawnEdges, w === "before");
  }

  // ---- tabs
  const stage = h("div", "stage");
  const classic = createClassic(full, () => tabs.set("map"), comments ?? undefined, comments ? () => void submitReview() : undefined);
  const tabs = createTabs({ map: mapEl, classic: classic.el });
  stage.append(mapEl, classic.el);
  // The PR chat: only when the server behind the page has an LLM to answer with.
  if (where && caps.extra.ask) {
    const chat = createChat({ report: full, where });
    stage.append(chat.fab, chat.panel);
  }
  tabs.set("map");

  // ---- zoom level pill: shows how far in the map is; each level jumps there
  const pill = createLevelPill(mapEl, canvas, () => ({ view, overlay, report, analysis, selected: vs.selected }), life.signal);
  const crumbs = h("nav", "crumbs");
  crumbs.setAttribute("aria-label", "Where you are");
  const tl = h("div", "ov tl");
  tl.append(pill.el, crumbs);

  const tr = zoomButtons(() => view);

  // legend, bottom right: only what the map is showing now
  const legend = createLegend(mapEl);
  let drawnEdges: DrawnEdge[] = [];

  const bl = h("div", "ov bl"); // the minimap goes here once the map exists
  const hint = fadingHint(mapEl);
  mapEl.append(tl, tr, bl, legend.el, hint);
  setWhen(vs.when);
  // Unsent line comments are announced above every view (map, file view, Classic Diff), with the way to send them.
  const unsent = h("div");
  const paintUnsent = (): void => { if (comments) paintPendingBanner(unsent, comments, () => void submitReview()); else unsent.hidden = true; };
  paintUnsent();
  comments?.subscribe(paintUnsent);
  main.append(tb, tabs.el, conflictBanner(full), unsent, stage);
  wrap.append(panel, main);
  app.replaceChildren(wrap);
  const stationNameOf = (path: string): string => {
    const st = report.stations.find((x) => x.changes.some((c) => c.path === path) || x.unchanged?.includes(path));
    return st?.name ?? (report.unowned.some((c) => c.path === path) ? "Unowned files" : "");
  };
  overlay = createOverlay(mapEl, full, stationNameOf, caps, comments ?? undefined, comments ? () => void submitReview() : undefined);

  // ---- behaviour ----
  function stopSelection(): string | null {
    const st = stops[vs.step];
    if (!st) return null;
    if (st.kind === "station") return st.id ?? null;
    if (st.kind === "attention" && report.unowned.length) return UNOWNED_ID;
    return null;
  }
  const colorOf = (sid: string): string | undefined => view?.colorOf(sid);
  // The author can edit the review and the map when the server behind the page says it can save.
  teardown = () => { life.abort(); view?.destroy(); mini?.destroy(); overlay?.destroy(); document.querySelectorAll(".asg-toast, .refreshing").forEach((e) => e.remove()); };
  const editable = !!where && caps.edit;
  const assignable = !!where && caps.assign;
  function edit(): void {
    openEditor({
      report: full,
      changedIds: focused ? new Set(focused.stations.map((s) => s.id)) : undefined,
      // open on the form that matches what is on screen: the tab the panel shows, and the scope the map shows
      start: { tab: "description", sub: vs.ptab === "route" ? "route" : "summary", scope: vs.scope },
      where: where!,
      onSaved: reloadAfterSave,
    });
  }
  /** Give unowned files an owner: only when a server that can save the station file is behind the page. */
  function assign(paths: string[], target: AssignTarget | null = null): void {
    if (!assignable || !paths.length) return;
    openAssign({ paths, target, stations: full.stations, where: where!, colorOf });
  }
  /** The PR-level comments panel: Back returns to whatever was on screen. */
  function openComments(): void {
    if (!comments || prc) return;
    prc = openPRComments(stage, comments, () => { prc = null; });
  }
  // What the verdict modal says about this review: only things the page knows.
  let reached = 1;
  async function submitReview(): Promise<void> {
    if (!comments || merged) return;
    const sent = await openVerdict(comments, verdictRows(full, stops.length, reached), full.review?.recommendation?.verdict === "changes" ? "changes" : "approve");
    if (sent) toast(sent === "approve" ? "Review submitted \u00b7 approved on GitHub" : sent === "changes" ? "Review submitted \u00b7 changes requested on GitHub" : "Review submitted \u00b7 comments sent to GitHub");
  }
  if (comments) {
    comments.subscribe(() => renderPanel());
    void comments.refresh();
  }
  if (where && caps.extra.merge) {
    const m = createMerge(where, full.pr?.sha ?? "", () => { merged = true; wrap.classList.add("merged"); overlay?.close(); renderPanel(); });
    tb.append(m.button);
    unsent.after(m.banner);
  }
  function renderPanel(): void {
    const cs = comments?.state;
    drawPanel(panel, { postPR: comments ? (b) => comments.postPR(b) : undefined,
      comments: comments && cs ? { count: cs.pr.length, authors: [...new Set(cs.pr.map((x) => x.author))], pending: cs.pending.length, onOpen: openComments } : undefined,
      onSubmitReview: comments && !merged ? () => void submitReview() : undefined, report, tab: vs.ptab, onTab: (t) => { vs.ptab = t; renderPanel(); }, colorOf, analysis, stops, step: vs.step, place: vs.place, onStep: goStep, onPlace: pick, onZoom: (id) => view?.frame([id], 0.5, 120), onOpenFile: (path) => overlay?.open(path), onEdit: editable ? edit : undefined, onAssign: assignable ? (paths) => assign(paths) : undefined });
  }
  function renderChrome(): void {
    gapBtn.setAttribute("aria-pressed", String(vs.showMissing));
    paintCrumbs(crumbs, report, vs.selected, () => { overlay?.close(); view?.fit(); }, (id) => { overlay?.close(); view?.frame([id], 0.5, 120); });
  }
  /** A click on the map: select the station and zoom to it. */
  function clickStation(id: string | null): void {
    const zone = id ? report.stations.find((s) => s.id === id && s.collapsed) : undefined;
    if (zone?.group) {
      // a zone node: open it into its stations and look at them
      vs.opened.add(zone.group);
      setReport(fullView());
      const members = zone.members ?? [];
      void renderMap().then(() => { view?.frame(members.filter((x) => view!.has(x)), 0.9, 30); scope.paint(); });
      return;
    }
    pick(id);
    if (id && vs.place === id) view?.frame([id], 0.55, 80);
  }
  function setSelected(id: string | null): void {
    vs.selected = id;
    view?.select(id);
    renderChrome();
  }
  function goStep(i: number): void {
    vs.step = Math.max(0, Math.min(stops.length - 1, i));
    reached = Math.max(reached, vs.step + 1);
    vs.place = null;
    renderPanel();
    setSelected(stopSelection());
    frameStop(view, report, stops[vs.step]);
  }
  function pick(want: string | null): void {
    const id = want;
    if (id === null || id === vs.place) {
      vs.place = null;
      renderPanel();
      setSelected(stopSelection());
      return;
    }
    vs.place = id;
    renderPanel();
    setSelected(id);
  }

  async function renderMap(): Promise<void> {
    vs.step = Math.min(vs.step, stops.length - 1);
    view?.destroy();
    drawnEdges = visibleEdges(report, report.stations, vs.showMissing);
    view = createZones(canvas, {
      report, analysis,
      edges: drawnEdges,
      dots: flow.on(),
      onSelect: clickStation,
      onOpenFile: (path) => overlay?.open(path),
      onAssign: assignable ? assign : undefined,
    });
    view.setView(vs.when);
    legend.paint(report, full, drawnEdges, vs.when === "before");
    scope.paint();
    hint.textContent = mapHint(report);
    mini?.destroy();
    mini = createMinimap(view.mini() as MiniSource);
    view.mini().onMove(pill.paint);
    pill.paint();
    bl.replaceChildren(mini.el);
    if (vs.selected && vs.selected !== UNOWNED_ID && !view.has(vs.selected)) {
      vs.place = null;
      vs.selected = stopSelection();
    }
    view.select(vs.selected);
    renderPanel();
    renderChrome();
  }

  gapBtn.addEventListener("click", () => { vs.showMissing = !vs.showMissing; void renderMap(); });

  if (full.total === 0) {
    canvas.className = "empty";
    canvas.textContent = "No files changed between these revisions.";
    renderPanel();
    renderChrome();
    return;
  }
  // After a save the page reloads: come back to the same place, not the landing view.
  const back = takeView();
  if (back) {
    if (focused) vs.scope = back.scope;
    for (const z of back.opened) if (zones.includes(z)) vs.opened.add(z);
    setReport(vs.scope === "changed" && focused ? focused : fullView());
    Object.assign(vs, { step: back.step, ptab: back.ptab as PanelTab, place: back.place, selected: back.selected, showMissing: back.showMissing });
    if (back.when === "before" && full.beforeKnown) setWhen("before");
    if (back.tab === "classic") tabs.set("classic");
  }
  setViewStateProvider(() => ({ ...vs, opened: [...vs.opened], tab: classic.el.hidden ? "map" : "classic", cam: view?.camera() ?? null }));
  await renderMap();
  const v = view as MapView | null;
  if (back?.cam && v) v.setCamera(back.cam);
  showSavedNote(where);
}

const DATA = /<script id="diffora-data" type="application\/json">([\s\S]*?)<\/script>/;

/** After a save the server builds the page again. Fetch it and draw it in place, so the map never leaves the screen. */
async function refreshInPlace(): Promise<void> {
  // cover the map itself, so the wait is hard to miss; the new page replaces it when ready
  const note = h("div", "refreshing");
  note.setAttribute("role", "status");
  note.append(h("div", "ospin"), h("div", "rtitle", "Updating the map\u2026"), h("div", "rsub", "Your change is saved. Rebuilding the architecture diagram."));
  (document.getElementById("map") ?? document.body).append(note);
  for (let i = 0; i < 180; i++) {
    const res = await fetch(location.pathname, { cache: "no-store" });
    // an error page (failed, not found) is for the server to show
    if (!res.ok) { location.assign(location.pathname); return; }
    const t = DATA.exec(await res.text())?.[1]?.trim();
    if (t && t !== "null" && !/^__DIFFORA_[A-Z]+__$/.test(t)) { note.remove(); open(t); return; }
    await new Promise((r) => setTimeout(r, 600)); // still being built
  }
  location.assign(location.pathname);
}
setReloader(refreshInPlace);

const text = embedded();
if (text) open(text);
else showDrop();
