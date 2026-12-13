import { analyze, buildStops, conflictText, connChange, deriveReport, edgeClasses, focusReport, groupsOf, onlyNewFiles, parseReport, UNOWNED_ID, visibleEdges, type Analysis, type Stop } from "./model.ts";
import { createClassic } from "./classic.ts";
import { createStore } from "./comments.ts";
import { openPRComments, openVerdict, paintPendingBanner, toast, type PanelHandle, type VerdictRow } from "./review.ts";
import { createMinimap, type MiniSource } from "./minimap.ts";
import { openEditor } from "./editor.ts";
import { openAssign, showSavedNote } from "./assign.ts";
import { capabilities } from "./caps.ts";
import { openMergeDialog, readMergeState, type MergeState, type OpenMergeState } from "./merge.ts";
import { createChat } from "./chat.ts";
import { reloadAfterSave, setReloader, setViewStateProvider, takeView } from "./viewstate.ts";
import { createOverlay, type Overlay } from "./overlay.ts";
import { decisionStats, drawPanel, type PanelTab } from "./panel.ts";
import type { EdgeData, Report } from "./types.ts";
import { createZones, readingOrder, untested, zoneStations, type AssignTarget, type MapView } from "./zones.ts";

const app = document.getElementById("app") as HTMLElement;

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}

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

let teardown: (() => void) | null = null;

async function show(full: Report): Promise<void> {
  teardown?.();
  const life = new AbortController();
  // What the server behind the page can do (nothing, for a saved page). Asked before anything is drawn.
  const caps = await capabilities();
  // Which pull request this is, from the address a server gave the page ("/owner/repo/pull/123"). A saved page has none.
  const where = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(location.pathname);
  // The PR's GitHub comments, when the server behind the page can read and write them.
  const comments = where && caps.comments ? createStore({ owner: where[1]!, repo: where[2]!, number: where[3]! }) : null;
  // The map starts on what changed and what is one call away; "Full architecture" shows every station.
  const focused = focusReport(full);
  let scope: "changed" | "full" = focused ? "changed" : "full";
  // A big repo opens as an overview, one node for each zone (an architecture diagram should hold about 9 nodes and 12 lines);
  // a click on a zone opens its stations, and a button opens them all.
  const zones = groupsOf(full);
  const overviewable = zones.length >= 2 && full.stations.length > 12;
  const opened = new Set<string>(overviewable ? [] : zones);
  const fullView = (): Report => {
    const d = deriveReport(full, opened);
    return d === full ? full : { ...d, stations: d.stations.map((s) => (s.collapsed ? { ...s, unchanged: [] } : s)) }; // a zone node lists its changed files, not its hundreds of others
  };
  let report: Report = focused ?? fullView();
  let analysis: Analysis = analyze(report);
  let showMissing = false; // lines the code has and the station file lacks
  let stops: Stop[] = buildStops(report, analysis, readingOrder(report, analysis.touched.map((t) => t.id)));
  let step = 0;
  let place: string | null = null;
  let selected: string | null = null;
  let view: MapView | null = null;
  let overlay: Overlay | null = null;
  let ptab: PanelTab = report.review ? "summary" : "route";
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
  const brand = h("span", "tb-name");
  const logo = h("span", "tb-logo");
  logo.setAttribute("aria-hidden", "true");
  logo.innerHTML = '<svg viewBox="0 0 28 28" width="22" height="22"><path d="M7 20 L12 20 L17 9 L21 9" fill="none" stroke="#fff" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/><circle cx="7" cy="20" r="2.5" fill="#fff"/><circle cx="21" cy="9" r="2.5" fill="#fff"/></svg>';
  brand.append(logo, "Diffora");
  tb.append(brand, h("span", "tb-range", report.pr ? `${report.pr.base}\u2026${report.pr.head}` : report.base ? `${report.base}…${report.head || "HEAD"}` : report.head || "HEAD"), h("span", "grow"));
  const chip = (text: string, cls: string) => tb.append(h("span", `schip ${cls}`, text));
  let added = 0, removed = 0;
  for (const d of Object.values(full.diffs ?? {})) { added += d.add; removed += d.del; }
  const gapCount = full.edges.filter((e) => e.gap).length;
  chip(`${full.total} ${full.total === 1 ? "file" : "files"}`, "gray");
  chip(`${analysis.touched.length} touched`, "orange");
  if (full.unowned.length) chip(`${full.unowned.length} unowned`, "red");
  if (full.hidden) chip(`${full.hidden} hidden`, "gray");
  if (full.diffs) chip(`+${added} \u2212${removed}`, "green");
  const gapBtn = h("button", "sbtn", `Missing lines (${gapCount})`);
  gapBtn.type = "button";
  gapBtn.title = "Connections the code has that the station file does not list";
  if (gapCount > 0) tb.append(gapBtn);

  // ---- Changed | Full architecture: how much of the repo the map draws
  const scopeSeg = h("div", "seg scopeseg");
  scopeSeg.setAttribute("role", "group");
  scopeSeg.setAttribute("aria-label", "How much of the repo to draw");
  const scopeBtn = (id: "changed" | "full", label: string, hint: string) => {
    const b = h("button", `segb${id === scope ? " on" : ""}`, label);
    b.type = "button";
    b.dataset.scope = id;
    b.title = hint;
    b.addEventListener("click", () => setScope(id));
    scopeSeg.append(b);
    return b;
  };
  const scopeChanged = scopeBtn("changed", "Changed", "Only the changed files and the files one call or import away");
  const scopeFull = scopeBtn("full", "Full architecture", "Every station in the repo");
  if (focused) tb.append(scopeSeg);
  const openAll = h("button", "sbtn", "Open all zones");
  openAll.type = "button";
  openAll.hidden = true;
  openAll.addEventListener("click", () => {
    const every = opened.size >= zones.length;
    if (every) opened.clear(); else for (const z of zones) opened.add(z);
    report = fullView();
    analysis = analyze(report);
    place = null;
    selected = null;
    void renderMap().then(() => view?.fit());
  });
  if (overviewable) tb.append(openAll);
  /** The button follows the map: only in the full view, and it says what a click does. */
  function paintOpenAll(): void {
    openAll.hidden = !(overviewable && scope === "full");
    openAll.textContent = opened.size >= zones.length ? "Collapse to zones" : "Open all zones";
  }
  function setScope(s: "changed" | "full"): void {
    if (s === scope || !focused) return;
    scope = s;
    report = s === "changed" ? focused : fullView();
    analysis = analyze(report);
    scopeChanged.classList.toggle("on", s === "changed");
    scopeFull.classList.toggle("on", s === "full");
    paintOpenAll();
    overlay?.close();
    place = null;
    selected = null;
    step = 0;
    void renderMap();
  }

  // ---- Dots: they run along the lines the PR touches, so the eye follows what changed
  const reduceMotion = typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;
  let showDots = !reduceMotion;
  const dotsBtn = h("button", "sbtn dotsbtn", "Flow");
  dotsBtn.type = "button";
  dotsBtn.title = reduceMotion ? "Your system asks for less motion, so the dots stay off" : "Dots running along the lines this PR touches";
  dotsBtn.disabled = reduceMotion;
  const paintDots = (): void => dotsBtn.setAttribute("aria-pressed", String(showDots));
  dotsBtn.addEventListener("click", () => { showDots = !showDots; paintDots(); view?.setDots(showDots); });
  paintDots();
  tb.append(dotsBtn);

  // ---- Before | After: the same layout, the PR not applied or applied
  let when: "before" | "after" = "after";
  const seg = h("div", "seg viewseg");
  const segBtn = (id: "before" | "after", label: string) => {
    const b = h("button", `segb${id === when ? " on" : ""}`, label);
    b.type = "button";
    b.dataset.view = id;
    b.disabled = id === "before" && !full.beforeKnown;
    if (b.disabled) b.title = "Needs a build with the code parser: the base commit is scanned to show the map before the PR";
    b.addEventListener("click", () => setWhen(id));
    return b;
  };
  const segBefore = segBtn("before", "Before"), segAfter = segBtn("after", "After");
  seg.append(segBefore, segAfter);
  let prc: PanelHandle | null = null;
  if (comments) {
    const cb = h("button", "sbtn outline write", "Comment on PR");
    cb.type = "button";
    cb.title = "Read and add to the PR's conversation on GitHub";
    cb.addEventListener("click", () => openComments());
    tb.append(cb);
  }
  if (full.beforeKnown || full.diffs) tb.append(seg);
  function setWhen(w: "before" | "after"): void {
    when = w;
    segBefore.classList.toggle("on", w === "before");
    segAfter.classList.toggle("on", w === "after");
    view?.setView(w);
    paintLegend();
  }

  // ---- tabs
  const tabs = h("div", "tabs");
  tabs.setAttribute("role", "tablist");
  const tabBtn = (id: "map" | "classic", label: string) => {
    const b = h("button", "tab", label);
    b.type = "button";
    b.setAttribute("role", "tab");
    b.dataset.tab = id;
    b.addEventListener("click", () => setTab(id));
    tabs.append(b);
    return b;
  };
  tabBtn("map", "Map");
  tabBtn("classic", "Classic Diff");
  const stage = h("div", "stage");
  const classic = createClassic(full, () => setTab("map"), comments ?? undefined, comments ? () => void submitReview() : undefined);
  classic.el.hidden = true;
  stage.append(mapEl, classic.el);
  // The PR chat: only when the server behind the page has an LLM to answer with.
  const chatAt = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(location.pathname);
  if (chatAt && caps.extra.ask) {
    const chat = createChat({ report: full, where: { owner: chatAt[1]!, repo: chatAt[2]!, number: chatAt[3]! } });
    stage.append(chat.fab, chat.panel);
  }
  function setTab(id: "map" | "classic"): void {
    mapEl.hidden = id !== "map";
    classic.el.hidden = id !== "classic";
    tabs.querySelectorAll<HTMLElement>(".tab").forEach((t) => { const on = t.dataset.tab === id; t.classList.toggle("on", on); t.setAttribute("aria-selected", String(on)); });
  }
  setTab("map");

  // ---- zoom level pill: shows how far in the map is; each level jumps there
  const LEVELS = ["Repo", "Zone", "File", "Code"] as const;
  let forced: number | null = null; // the level last jumped to, until the person moves the map themselves
  const pill = h("div", "lvlpill");
  pill.setAttribute("role", "group");
  pill.setAttribute("aria-label", "Zoom level");
  const lvBtns = LEVELS.map((n) => {
    const b = h("button", "lv", n);
    b.type = "button";
    b.addEventListener("click", () => jump(n));
    pill.append(b);
    return b;
  });

  const crumbs = h("nav", "crumbs");
  crumbs.setAttribute("aria-label", "Where you are");
  const tl = h("div", "ov tl");
  tl.append(pill, crumbs);

  // zoom controls, top right
  const tr = h("div", "ov tr");
  tr.append(
    iconButton("toChange", "Show what changed", ICON.target, () => view?.frameTouched()),
    iconButton("zin", "Zoom in", ICON.plus, () => view?.zoomBy(1.6)),
    iconButton("zout", "Zoom out", ICON.minus, () => view?.zoomBy(1 / 1.6)),
    iconButton("fit", "Show the whole network", ICON.fit, () => { view?.fit(); }),
  );

  // legend, bottom right: only what the map is showing now
  const br = h("div", "ov br legend");
  let drawnEdges: { index: number; edge: EdgeData }[] = [];
  function paintLegend(): void {
    const before = when === "before";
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
  if (typeof ResizeObserver !== "undefined") new ResizeObserver(() => mapEl.style.setProperty("--lgh", (br.hidden ? 0 : br.offsetHeight) + "px")).observe(br);

  const bl = h("div", "ov bl"); // the minimap goes here once the map exists
  const hint = h("div", "hint", "Scroll to zoom, drag to move. Click a station to zoom to it, then a file to read it");
  mapEl.append(tl, tr, bl, br, hint);
  setWhen(when);
  // Unsent line comments are announced above every view (map, file view, Classic Diff), with the way to send them.
  const unsent = h("div");
  const paintUnsent = (): void => { if (comments) paintPendingBanner(unsent, comments, () => void submitReview()); else unsent.hidden = true; };
  paintUnsent();
  comments?.subscribe(paintUnsent);
  const conflict = h("div", "pbanner cbanner");
  const ct = conflictText(full);
  conflict.hidden = !ct;
  conflict.setAttribute("role", "status");
  if (ct) conflict.append(h("span", "pbanner-dot"), h("span", "pbanner-t", ct));
  main.append(tb, tabs, conflict, unsent, stage);
  wrap.append(panel, main);
  app.replaceChildren(wrap);
  const stationNameOf = (path: string): string => {
    const st = report.stations.find((x) => x.changes.some((c) => c.path === path) || x.unchanged?.includes(path));
    return st?.name ?? (report.unowned.some((c) => c.path === path) ? "Unowned files" : "");
  };
  overlay = createOverlay(mapEl, full, stationNameOf, caps, comments ?? undefined, comments ? () => void submitReview() : undefined);
  const hideHint = () => hint.classList.add("gone");
  mapEl.addEventListener("pointerdown", hideHint);
  mapEl.addEventListener("wheel", hideHint, { passive: true });
  setTimeout(hideHint, 9000);

  // ---- behaviour ----
  function stopSelection(): string | null {
    const st = stops[step];
    if (!st) return null;
    if (st.kind === "station") return st.id ?? null;
    if (st.kind === "attention" && report.unowned.length) return UNOWNED_ID;
    return null;
  }
  /** How far in the map is: 0 Repo, 1 Zone, 2 File, 3 Code (a file is open). */
  function level(): number {
    if (mapEl.querySelector(".ovl:not([hidden])")) return 3;
    if (forced !== null) return forced;
    if (!view) return 0;
    const { k, fit } = view.scales();
    const z = Number(canvas.querySelector<SVGElement>(".zv")?.dataset.z ?? 0);
    if (z >= 2) return 2;
    return k > 1.4 * fit ? 1 : 0;
  }
  function paintLevel(): void {
    const at = level();
    lvBtns.forEach((b, i) => { b.classList.toggle("on", i === at); b.setAttribute("aria-pressed", String(i === at)); });
  }
  function jump(name: (typeof LEVELS)[number]): void {
    if (!view) return;
    overlay?.close();
    const all = zoneStations(report);
    // Jump from where the map is looking, not from the last station clicked.
    const at = view.focus();
    const id = at.station ?? selected ?? analysis.touched[0]?.id ?? (report.unowned.length ? UNOWNED_ID : undefined);
    const st = all.find((s) => s.id === id);
    forced = LEVELS.indexOf(name);
    if (name === "Repo") view.fit();
    else if (!id || !st) { forced = null; return; }
    else if (name === "Zone") view.frame(all.filter((s) => s.group === st.group).map((s) => s.id).filter((x) => view!.has(x)), 0.95, 20);
    else {
      const file = at.file ?? (st.changes.find((c) => !c.test) ?? st.changes[0])?.path;
      if (name === "File") { if (!file || !view.frameFile(file)) view.frame([id], 0.95, 10); }
      else { forced = null; if (file) overlay?.open(file); }
    }
    setTimeout(paintLevel, 0);
  }
  // a hand zoom or drag on the map ends the jump
  mapEl.addEventListener("wheel", () => { forced = null; paintLevel(); }, { passive: true });
  mapEl.addEventListener("pointerdown", (e) => { if (!(e.target as Element).closest(".lvlpill")) { forced = null; paintLevel(); } });
  mapEl.addEventListener("click", () => setTimeout(paintLevel, 0));
  window.addEventListener("keyup", () => setTimeout(paintLevel, 0), { signal: life.signal });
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
      start: { tab: "description", sub: ptab === "route" ? "route" : "summary", scope: scope },
      where: { owner: where![1]!, repo: where![2]!, number: where![3]! },
      onSaved: reloadAfterSave,
    });
  }
  /** Give unowned files an owner: only when a server that can save the station file is behind the page. */
  function assign(paths: string[], target: AssignTarget | null = null): void {
    if (!assignable || !paths.length) return;
    openAssign({ paths, target, stations: full.stations, where: { owner: where![1]!, repo: where![2]!, number: where![3]! }, colorOf });
  }
  /** The PR-level comments panel: Back returns to whatever was on screen. */
  function openComments(): void {
    if (!comments || prc) return;
    prc = openPRComments(stage, comments, () => { prc = null; });
  }
  // What the verdict modal says about this review: only things the page knows.
  let reached = 1;
  function verdictRows(): VerdictRow[] {
    const rows: VerdictRow[] = [{ mark: "\u2713", tone: "green", text: `${Math.min(reached, stops.length)} / ${stops.length} stops visited` }];
    const d = decisionStats(full);
    if (d.total) rows.push({ mark: "\u2713", tone: "green", text: `${d.answered} of ${d.total} ${d.total === 1 ? "decision" : "decisions"} answered` });
    const risks = full.review?.risks?.length ?? 0;
    if (risks) rows.push({ mark: "\u26a0", tone: "orange", text: `${risks} ${risks === 1 ? "risk" : "risks"} flagged` });
    return rows;
  }
  async function submitReview(): Promise<void> {
    if (!comments || merged) return;
    const sent = await openVerdict(comments, verdictRows(), full.review?.recommendation?.verdict === "changes" ? "changes" : "approve");
    if (sent) toast(sent === "approve" ? "Review submitted \u00b7 approved on GitHub" : sent === "changes" ? "Review submitted \u00b7 changes requested on GitHub" : "Review submitted \u00b7 comments sent to GitHub");
  }
  if (comments) {
    comments.subscribe(() => renderPanel());
    void comments.refresh();
  }
  if (where && caps.extra.merge) {
    const at = { owner: where[1]!, repo: where[2]!, number: where[3]! };
    let head = "";
    const mb = h("button", "sbtn primary", "Merge");
    mb.type = "button";
    mb.hidden = true;
    tb.append(mb);
    const banner = h("div", "mbanner");
    banner.setAttribute("role", "status");
    banner.hidden = true;
    unsent.after(banner);
    const markMerged = (base: string): void => {
      merged = true;
      wrap.classList.add("merged");
      mb.remove();
      banner.className = "mbanner";
      banner.textContent = `Merged into ${base}`;
      banner.hidden = false;
      overlay?.close();
      renderPanel();
    };
    const take = (s: MergeState): OpenMergeState | null => {
      if (s.state === "merged") markMerged(s.base);
      head ||= s.head;
      if (banner.classList.contains("blocked")) banner.hidden = true;
      if (s.state !== "open" || !s.canMerge) {
        mb.hidden = true;
        return null;
      }
      mb.hidden = false;
      mb.setAttribute("aria-disabled", String(!!s.blocked));
      mb.title = s.blocked;
      if (s.blocked) {
        const link = h("a", "", "Open on GitHub");
        link.href = s.url;
        link.target = "_blank";
        link.rel = "noopener";
        banner.className = "mbanner blocked";
        banner.replaceChildren(`Can't merge: ${s.blocked.replace(/\.$/, "")}. `, link);
        banner.hidden = false;
      }
      return s.blocked ? null : s;
    };
    readMergeState(at).then(take, () => {});
    mb.addEventListener("click", async () => {
      try {
        const s = take(await readMergeState(at));
        if (!s) return;
        const done = await openMergeDialog(at, s, head);
        if (done?.state === "merged") markMerged(s.base);
      } catch (e) {
        toast((e as Error).message);
      }
    });
  }
  function renderPanel(): void {
    const cs = comments?.state;
    drawPanel(panel, {
      comments: comments && cs ? { count: cs.pr.length, authors: [...new Set(cs.pr.map((x) => x.author))], pending: cs.pending.length, onOpen: openComments } : undefined,
      onSubmitReview: comments && !merged ? () => void submitReview() : undefined, report, tab: ptab, onTab: (t) => { ptab = t; renderPanel(); }, colorOf, analysis, stops, step, place, onStep: goStep, onPlace: pick, onZoom: (id) => view?.frame([id], 0.5, 120), onOpenFile: (path) => overlay?.open(path), onEdit: editable ? edit : undefined, onAssign: assignable ? (paths) => assign(paths) : undefined });
  }
  function renderChrome(): void {
    gapBtn.setAttribute("aria-pressed", String(showMissing));
    crumbs.replaceChildren();
    const root = h("button", "crumb", "Network");
    root.type = "button";
    root.addEventListener("click", () => { overlay?.close(); view?.fit(); });
    crumbs.append(root);
    if (selected) {
      const name = selected === UNOWNED_ID ? "Unowned files" : report.stations.find((s) => s.id === selected)?.name ?? selected;
      const c = h("button", "crumb", name);
      c.type = "button";
      const id = selected;
      c.addEventListener("click", () => { overlay?.close(); view?.frame([id], 0.5, 120); });
      crumbs.append(h("span", "crumb-sep", "›"), c);
      c.setAttribute("aria-current", "true");
    }
  }
  /** A click on the map: select the station and zoom to it. */
  function clickStation(id: string | null): void {
    const zone = id ? report.stations.find((s) => s.id === id && s.collapsed) : undefined;
    if (zone?.group) {
      // a zone node: open it into its stations and look at them
      opened.add(zone.group);
      report = fullView();
      analysis = analyze(report);
      place = null;
      selected = null;
      const members = zone.members ?? [];
      void renderMap().then(() => { view?.frame(members.filter((x) => view!.has(x)), 0.9, 30); paintOpenAll(); });
      return;
    }
    pick(id);
    if (id && place === id) view?.frame([id], 0.55, 80);
  }
  function setSelected(id: string | null): void {
    selected = id;
    view?.select(id);
    renderChrome();
  }
  function frameStop(): void {
    const st = stops[step];
    if (!view || !st) return;
    if (st.kind === "story") view.mark(st.files ?? [], st.stations ?? []);
    else view.mark(null);
    if (st.kind === "overview") view.fit();
    else if (st.kind === "story") {
      const ids = (st.stations ?? []).filter((id) => view!.has(id));
      if (ids.length) view.frame(ids, 0.8, 60);
    }
    else if (st.kind === "lines") {
      const ids = new Set<string>();
      for (const e of report.edges) if (e.lit) { ids.add(e.from); ids.add(e.to); }
      view.frame([...ids].filter((id) => view!.has(id)), 0.8, 60);
    }
    else if (st.kind === "attention") view.frame([UNOWNED_ID], 0.5, 120);
    else if (st.id) {
      const ids = new Set<string>([st.id]);
      for (const e of report.edges) {
        if (e.from === st.id) ids.add(e.to);
        if (e.to === st.id) ids.add(e.from);
      }
      view.frame([...ids].filter((id) => view!.has(id)), 0.78, 60);
    }
  }
  function goStep(i: number): void {
    step = Math.max(0, Math.min(stops.length - 1, i));
    reached = Math.max(reached, step + 1);
    place = null;
    renderPanel();
    setSelected(stopSelection());
    frameStop();
  }
  function pick(want: string | null): void {
    const id = want;
    if (id === null || id === place) {
      place = null;
      renderPanel();
      setSelected(stopSelection());
      return;
    }
    place = id;
    renderPanel();
    setSelected(id);
  }

  async function renderMap(): Promise<void> {
    stops = buildStops(report, analysis, readingOrder(report, analysis.touched.map((t) => t.id)));
    step = Math.min(step, stops.length - 1);
    view?.destroy();
    drawnEdges = visibleEdges(report, report.stations, showMissing);
    view = createZones(canvas, {
      report, analysis,
      edges: drawnEdges,
      dots: showDots,
      onSelect: clickStation,
      onOpenFile: (path) => overlay?.open(path),
      onAssign: assignable ? assign : undefined,
    });
    view.setView(when);
    paintLegend();
    paintOpenAll();
    hint.textContent = report.stations.some((s) => s.collapsed) ? "Each box is a zone of stations. Click one to open it, or use Open all zones. Scroll to zoom, drag to move." : "Scroll to zoom, drag to move. Click a station to zoom to it, then a file to read it";
    mini?.destroy();
    mini = createMinimap(view.mini() as MiniSource);
    view.mini().onMove(paintLevel);
    paintLevel();
    bl.replaceChildren(mini.el);
    if (selected && selected !== UNOWNED_ID && !view.has(selected)) {
      place = null;
      selected = stopSelection();
    }
    view.select(selected);
    renderPanel();
    renderChrome();
  }

  gapBtn.addEventListener("click", () => { showMissing = !showMissing; void renderMap(); });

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
    if (focused && back.scope !== scope) { scope = back.scope; scopeChanged.classList.toggle("on", scope === "changed"); scopeFull.classList.toggle("on", scope === "full"); }
    for (const z of back.opened) if (zones.includes(z)) opened.add(z);
    report = scope === "changed" && focused ? focused : fullView();
    analysis = analyze(report);
    step = back.step; ptab = back.ptab as PanelTab; place = back.place; selected = back.selected;
    showMissing = back.showMissing;
    if (back.when === "before" && full.beforeKnown) setWhen("before");
    if (back.tab === "classic") setTab("classic");
  }
  setViewStateProvider(() => ({
    scope, opened: [...opened], step, ptab, place, selected, when, showMissing,
    tab: classic.el.hidden ? "map" : "classic",
    cam: view?.camera() ?? null,
  }));
  await renderMap();
  const v = view as MapView | null;
  if (back?.cam && v) v.setCamera(back.cam);
  showSavedNote(where ? { owner: where[1]!, repo: where[2]!, number: where[3]! } : null);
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
