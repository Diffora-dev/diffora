// The left panel: the review route (a stop per touched station) or, after a
// click on the map, the details of one place. Text is set with textContent only.

import { UNOWNED_ID, breakdown, changeKind, connections, plural, statusText, untested, whyText, type Analysis, type Stop } from "./model.ts";
import { button, h, prWhere } from "./dom.ts";
import { openPR } from "./openpr.ts";
import { avatarColor, initials } from "./comments.ts";
import type { Change, Decision, Recommendation, Report, Risk, StackPR, Why } from "./types.ts";

export type PanelTab = "route" | "files" | "summary";

export interface PanelCtx {
  report: Report;
  analysis: Analysis;
  stops: Stop[];
  step: number;
  place: string | null;
  onStep(i: number): void;
  onPlace(id: string | null): void;
  onZoom(id: string): void;
  onOpenFile?(path: string): void;
  /** Set when the page can save the author's edits (it was opened through `diffora serve`). */
  onEdit?(): void;
  tab: PanelTab;
  onTab(t: PanelTab): void;
  /** The map's colour for a station's zone. */
  colorOf?(stationId: string): string | undefined;
  /** Set when the page can save the station file: give unowned files an owner. */
  onAssign?(paths: string[]): void;
  /** Set when a server can read and write the PR's GitHub comments. */
  comments?: { count: number; authors: string[]; onOpen(): void; pending: number };
  /** Set with `comments`: the last stop of the route offers "Submit review". */
  onSubmitReview?(): void;
  postPR?(body: string): Promise<void>;
}

/** How many decisions the reviewer has answered, for the verdict summary. */
export function decisionStats(r: Report): { total: number; answered: number } {
  const ds = r.review?.decisions ?? [];
  return { total: ds.length, answered: ds.filter((d) => { const st = decisionState(d); return st.pick === "agree" || st.sent; }).length };
}

/** "3 PR-level comments from GitHub": two avatars and a line that opens the conversation. */
function commentsBar(c: NonNullable<PanelCtx["comments"]>): HTMLElement {
  const b = button("cbar", "", c.onOpen);
  const stack = h("span", "cbar-av");
  for (const name of c.authors.slice(0, 2)) {
    const a = h("span", "cm-av s", initials(name));
    a.style.background = avatarColor(name);
    stack.append(a);
  }
  const text = c.count === 0 ? "No PR-level comments yet, tap to add one" : `${c.count} PR-level ${c.count === 1 ? "comment" : "comments"} from GitHub`;
  b.append(stack, h("span", "cbar-t", text));
  if (c.pending) b.append(h("span", "cbar-p", `${c.pending} pending`));
  return b;
}

let stackOpen = true;

/** "STACK PR 2 of 3": the PRs this one is stacked with, each with where it stands. Folds to its header. */
function stackCard(r: Report): HTMLElement | null {
  const stack: StackPR[] = r.pr?.stack ?? [];
  const at = stack.findIndex((s) => s.current);
  if (stack.length < 2 || at < 0) return null;
  const card = h("div", "stack");
  const headBtn = button("stack-head", "", () => { stackOpen = !stackOpen; draw(); });
  headBtn.setAttribute("aria-expanded", String(stackOpen));
  const dots = h("span", "stack-dots");
  stack.forEach((s) => dots.append(h("span", `sd ${s.current ? "cur" : s.state}`)));
  headBtn.append(h("span", "stack-eyebrow", "STACK"), h("span", "stack-pr", "PR"), h("span", "stack-pos", `${at + 1} of ${stack.length}`), h("span", "stack-gap"), dots, h("span", "stack-caret", stackOpen ? "\u25be" : "\u25b8"));
  card.append(headBtn);
  function draw(): void { card.replaceWith(stackCard(r)!); }
  if (!stackOpen) return card;
  const list = h("div", "stack-list");
  stack.forEach((s, i) => {
    if (i) list.append(h("span", "stack-link"));
    const waiting = i > at;
    const row = h("div", `stack-row ${s.current ? "cur" : waiting ? "wait" : s.state}`);
    const badge = s.current ? "YOU ARE HERE" : s.state === "merged" ? "MERGED" : waiting ? `WAITING ON #${stack[i - 1].number}` : s.state === "closed" ? "CLOSED" : "OPEN";
    row.append(h("span", "stack-dot"), h("span", "stack-num", `#${s.number}`), h("span", "stack-title", s.title), h("span", "stack-badge", badge));
    if (!s.current) {
      // Served by diffora: the PR opens in this screen, at its own address. A saved page has no server, so GitHub.
      const here = prWhere();
      const gh = new URL(r.pr?.url ?? "", location.href);
      const there = r.pr?.url ? prWhere(gh.pathname) : null;
      const a = h("a", "stack-a");
      if (here) {
        a.href = `/${here.owner}/${here.repo}/pull/${s.number}`;
        a.title = `Review #${s.number}`;
        const to = a.href;
        a.addEventListener("click", (e) => {
          if (e.metaKey || e.ctrlKey || e.shiftKey || e.button !== 0) return; // let "open in a new tab" work
          e.preventDefault();
          void openPR(new URL(to).pathname, `#${s.number}`);
        });
      } else if (there) {
        a.href = `${gh.origin}/${there.owner}/${there.repo}/pull/${s.number}`;
        a.target = "_blank";
        a.rel = "noopener noreferrer";
        a.title = `Open #${s.number} on GitHub`;
      }
      if (a.href) row.append(a);
    }
    list.append(row);
  });
  list.append(h("div", "stack-foot", `Read from the GitHub stack \u00b7 base ${r.pr?.stackBase ?? r.pr?.base ?? ""}`));
  card.append(list);
  return card;
}

/** "Give an owner…" for unowned files, and a line on dragging them, when the page can save. */
function assignRow(c: PanelCtx, paths: string[]): HTMLElement | null {
  if (!paths.length) return null;
  if (!c.onAssign) {
    // A saved page has nothing behind it that can write the station file: say how to open one that can.
    const box = h("div", "assign-off");
    box.append(h("span", "mini", "To give these files a station from this page, open it with"));
    const cmd = `diffora view ${c.report.pr?.number ?? "<PR>"} -edit`;
    const code = h("code", "assign-cmd", cmd);
    const copy = button("btn ghost", "Copy", () => { void navigator.clipboard?.writeText(cmd).then(() => { copy.textContent = "Copied"; }); });
    const row = h("div", "assign-row");
    row.append(code, copy);
    box.append(row);
    return box;
  }
  const row = h("div", "verdict assign-row");
  const b = button("btn primary", paths.length === 1 ? "Give an owner…" : `Give ${paths.length} files an owner…`, () => c.onAssign!(paths));
  b.title = "Add them to a station in .diffora/stations.yaml";
  row.append(b, h("span", "mini assign-tip", "or drag them onto a station on the map"));
  return row;
}

function fileItems(ul: HTMLUListElement, changes: Change[], open?: (path: string) => void): void {
  for (const c of changes) {
    const li = h("li", `f ${c.status}`);
    li.append(h("span", "fs", c.status), open ? button("fp link", c.path, () => open(c.path)) : h("span", "fp", c.path));
    ul.append(li);
  }
}

/** Code files first; test files are folded away, since they do not change what the system does. */
function fileList(changes: Change[], open?: (path: string) => void): HTMLElement {
  const code = changes.filter((c) => !c.test);
  const tests = changes.filter((c) => c.test);
  if (tests.length === 0) {
    const ul = h("ul", "files");
    fileItems(ul, changes, open);
    return ul;
  }
  const box = h("div", "filebox");
  const ul = h("ul", "files");
  fileItems(ul, code, open);
  if (code.length) box.append(ul);
  const d = h("details", "testfiles");
  d.append(h("summary", "", plural(tests.length, "test file")));
  const tl = h("ul", "files");
  fileItems(tl, tests, open);
  d.append(tl);
  box.append(d);
  return box;
}

/** The station's files the PR left alone, folded behind one row. */
function unchangedRow(paths: string[] | undefined): HTMLElement | null {
  if (!paths || paths.length === 0) return null;
  const d = h("details", "unchanged");
  d.append(h("summary", "", plural(paths.length, "unchanged file")));
  const ul = h("ul", "files");
  for (const p of paths) {
    const li = h("li", "f U");
    li.append(h("span", "fs", " "), h("span", "fp", p));
    ul.append(li);
  }
  d.append(ul);
  return d;
}

export function keptScroll(root: { dataset: DOMStringMap; querySelector(s: string): Element | null }, view: string): number {
  const keep = root.dataset.view === view ? root.querySelector(".p-body")?.scrollTop ?? 0 : 0;
  root.dataset.view = view;
  return keep;
}

export function drawPanel(root: HTMLElement, c: PanelCtx): void {
  const { report: r, analysis: a } = c;
  const scrolled = keptScroll(root, c.place ? `place:${c.place}` : c.tab);
  const head = h("header", "p-head");
  const eyebrow = h("div", "eyebrow");
  eyebrow.append(h("span", "", r.pr ? "Pull request" : "Change"), h("span", "pr", r.pr ? `#${r.pr.number}` : r.base ? `${r.head || "HEAD"} into ${r.base}` : r.head || "HEAD"));
  if (c.onEdit) {
    const e = button("btn ghost edit-open", "Edit", c.onEdit);
    e.title = "Edit the description and the diagram";
    eyebrow.append(e);
  }
  head.append(eyebrow, h("h1", "p-title", r.pr ? r.pr.title : `${plural(r.total, "file")} changed in ${plural(a.touched.length, "station")}`));
  let add = 0, del = 0;
  for (const d of Object.values(r.diffs ?? {})) { add += d.add; del += d.del; }
  head.append(h("div", "p-meta", [plural(r.total, "file"), r.diffs ? `+${add} \u2212${del}` : "", `${a.touched.length} of ${r.stations.length} stations touched`, r.hidden ? `${r.hidden} hidden` : ""].filter(Boolean).join(" \u00b7 ")));

  const sc = stackCard(r);
  if (sc) head.append(sc);
  if (r.tour?.edited && !r.review?.recommendation) head.append(editedBanner());
  if (c.comments) head.append(commentsBar(c.comments));
  const body = h("div", "p-body");
  const foot = h("footer", "p-foot");
  const tabs = h("div", "ptabs");
  tabs.setAttribute("role", "tablist");
  const tabList: [PanelTab, string][] = [["route", "Route"], ["files", "Files"]];
  if (r.review) tabList.unshift(["summary", "AI Summary"]);
  for (const [id, label] of tabList) {
    const b = button(`ptab${c.tab === id ? " on" : ""}`, label, () => c.onTab(id));
    b.setAttribute("role", "tab");
    b.setAttribute("aria-selected", String(c.tab === id));
    tabs.append(b);
  }
  if (c.place) {
    placeView(body, c);
    foot.hidden = true;
  } else {
    routeView(body, foot, c);
    if (c.tab === "files") {
      body.replaceChildren();
      filesView(body, c);
    } else if (c.tab === "summary" && r.review) {
      body.replaceChildren();
      foot.hidden = true;
      foot.replaceChildren();
      summaryView(body, c);
    }
  }
  root.replaceChildren(...(c.place ? [head, body, foot] : [head, tabs, body, foot]));
  body.scrollTop = scrolled;
  const cur = body.querySelector(".stop.current");
  if (cur && "scrollIntoView" in cur) (cur as HTMLElement).scrollIntoView({ block: "nearest" });
}

/** Every changed file, grouped by the zone its station sits in, tests last. */
function filesView(body: HTMLElement, c: PanelCtx): void {
  const r = c.report;
  const groups = new Map<string, { color: string; rows: { ch: Change; owned: boolean; color: string }[] }>();
  const add = (name: string, color: string, ch: Change, owned: boolean) => {
    const g = groups.get(name) ?? { color, rows: [] };
    g.rows.push({ ch, owned, color });
    groups.set(name, g);
  };
  for (const s of r.stations) for (const ch of s.changes) add(s.group || (s.outside ? "Outside this repo" : "Stations"), c.colorOf?.(s.id) ?? "#9e9ea8", ch, true);
  for (const ch of r.unowned) add("Unowned", c.colorOf?.(UNOWNED_ID) ?? "#e64d3c", ch, false);
  const row = ({ ch, owned, color }: { ch: Change; owned: boolean; color: string }): HTMLElement => {
    const d = r.diffs?.[ch.path];
    const b = h("button", "frow");
    b.type = "button";
    b.title = ch.path;
    b.style.setProperty("--z", color);
    b.append(h("span", `fdot ${!owned || ch.status === "D" ? "r" : ch.status === "A" ? "g" : "o"}`), h("span", "fname", ch.path.slice(ch.path.lastIndexOf("/") + 1)));
    if (ch.test) b.append(h("span", "tag2", "TEST"));
    if (d) b.append(h("span", "fstat", `+${d.add}${d.del ? ` \u2212${d.del}` : ""}`));
    if (c.onOpenFile) b.addEventListener("click", () => c.onOpenFile!(ch.path));
    return b;
  };
  for (const [name, g] of groups) {
    const lab = h("div", "zlabel");
    lab.style.setProperty("--z", g.color);
    lab.append(h("span", "", name.toUpperCase()), h("span", "zcount", String(g.rows.length)));
    body.append(lab);
    for (const x of g.rows.sort((a, b) => Number(!!a.ch.test) - Number(!!b.ch.test) || a.ch.path.localeCompare(b.ch.path))) body.append(row(x));
  }
  if (!groups.size) body.append(h("p", "narr", "No files changed."));
}

const VERDICT: Record<Recommendation["verdict"], string> = { approve: "Looks fine to approve", discuss: "Discuss before approving", changes: "Needs changes" };

function sourceLine(text: string, by?: string): HTMLElement {
  return h("p", "src", `Source: ${text || "the diff"}${by ? ` \u00b7 ${by}` : ""}`);
}

function riskCard(k: Risk, c: PanelCtx): HTMLElement {
  const card = h("div", "risk");
  card.append(h("div", "risk-label", "\u26a0 RISK"));
  const head = button("risk-head", "", () => c.onOpenFile?.(k.path));
  head.append(h("span", "risk-title", k.title));
  card.append(head, h("p", "narr small", k.text), h("div", "pinned", k.at), sourceLine(k.source));
  return card;
}

interface DecisionState { pick: string; text: string; sent: boolean; saved: boolean; busy: boolean; error: string; paint?: () => void }

/** What the reviewer has picked on each decision card; kept so a redraw does not lose it. */
const picks = new Map<string, DecisionState>();

export function decisionState(d: Decision): DecisionState {
  const key = `${d.at}|${d.question}`;
  let st = picks.get(key);
  if (!st) picks.set(key, (st = { pick: "", text: "", sent: false, saved: false, busy: false, error: "" }));
  return st;
}

const PICKS: [string, string][] = [["agree", "Agree"], ["pushback", "Push back"], ["discuss", "Discuss"]];

export async function sendDecision(d: Decision, pick: string, text: string, post: (body: string) => Promise<void>): Promise<DecisionState> {
  const st = decisionState(d);
  Object.assign(st, { pick, text, busy: true, error: "" });
  const label = PICKS.find(([id]) => id === pick)?.[1] ?? pick;
  try {
    await post(`> **Decision:** ${d.question}\n> at \`${d.at}\`\n\n**${label}:** ${text}`);
    st.sent = true;
  } catch (e) {
    st.error = (e as Error).message || "Could not send this to GitHub.";
  } finally {
    st.busy = false;
  }
  st.paint?.();
  return st;
}

function decisionCard(d: Decision, post?: (body: string) => Promise<void>): HTMLElement {
  const st = decisionState(d);
  const card = h("div", "decision-card");
  card.append(h("div", "dec-label", "DECISION"), h("h4", "", d.question));
  if (d.context) card.append(h("p", "dec-ctx", d.context));
  card.append(h("div", "pinned", d.at), sourceLine(d.source));
  const pills = h("div", "pills");
  const ta = h("textarea", "decision-textarea");
  const send = button("decision-send", post ? "Send" : "Save note", () => {
    if (!ta.value.trim() || st.busy) return;
    if (post) void sendDecision(d, st.pick, ta.value, post);
    else { st.text = ta.value; st.saved = true; paint(); }
  });
  const note = h("p", "dec-note", post ? "" : "This note stays on this page. It is not sent to GitHub.");
  const err = h("p", "cm-err");
  const btns = PICKS.map(([id, label]) => {
    const b = button("pill", label, () => { if (st.sent || st.saved || st.busy) return; st.pick = id; paint(); if (id !== "agree") ta.focus(); });
    pills.append(b);
    return { id, b, label };
  });
  function paint(): void {
    const done = st.sent || st.saved;
    for (const x of btns) {
      x.b.className = `pill${st.pick === x.id ? (x.id === "agree" ? " selected-green" : " selected") : ""}`;
      x.b.textContent = x.label + (done && st.pick === x.id ? " \u2713" : "");
      x.b.disabled = done || st.busy;
    }
    const open = (st.pick === "pushback" || st.pick === "discuss") && !done;
    ta.classList.toggle("visible", open || (done && !!st.text));
    ta.disabled = done || st.busy;
    ta.value = st.text;
    ta.placeholder = st.pick === "pushback" ? "What are your concerns?" : "What would you like to discuss?";
    send.classList.toggle("visible", open);
    send.disabled = st.busy;
    note.hidden = !!post || !(open || st.saved);
    err.textContent = st.error;
    err.hidden = !st.error;
  }
  st.paint = paint;
  ta.addEventListener("input", () => { st.text = ta.value; });
  card.append(pills, ta, note, err, send);
  paint();
  return card;
}

function editedBanner(): HTMLElement {
  const b = h("div", "pbanner edited");
  b.setAttribute("role", "status");
  b.append(h("span", "pbanner-dot"), h("span", "pbanner-t", "This review was edited after Diffora generated it"));
  return b;
}

function recCard(rec: Recommendation, by: string, edited?: boolean): HTMLElement {
  const card = h("div", `rec ${rec.verdict}`);
  card.append(h("div", "rec-verdict", VERDICT[rec.verdict]));
  if (edited) card.append(editedBanner());
  card.append(h("p", "narr small", rec.reason), sourceLine(rec.source, by));
  return card;
}

/** The AI Summary tab: what the change does, what to look at twice, the open decisions and the call. */
function summaryView(body: HTMLElement, c: PanelCtx): void {
  const rv = c.report.review;
  if (!rv) return;
  const by = rv.by ? `written by ${rv.by}` : "";
  if (rv.summary) {
    body.append(h("div", "zlabel plain", "WHAT THIS PR DOES"), h("p", "narr", rv.summary), sourceLine("the diff", by));
  }
  if (rv.keyChanges?.length) {
    body.append(h("div", "zlabel plain", "KEY CHANGES"));
    const ul = h("ul", "keys");
    for (const k of rv.keyChanges) ul.append(h("li", "", k));
    body.append(ul);
  }
  if (rv.risks?.length) {
    body.append(h("div", "zlabel plain", `RISKS \u00b7 ${rv.risks.length}`));
    for (const k of rv.risks) body.append(riskCard(k, c));
  }
  if (rv.decisions?.length) {
    body.append(h("div", "zlabel plain", `DECISIONS \u00b7 ${rv.decisions.length}`));
    for (const d of rv.decisions) body.append(decisionCard(d, c.postPR));
  }
  if (rv.recommendation) body.append(h("div", "zlabel plain", "RECOMMENDATION"), recCard(rv.recommendation, by, c.report.tour?.edited));
}

function routeView(body: HTMLElement, foot: HTMLElement, c: PanelCtx): void {
  const untestedN = (c.report.covers ?? []).filter(untested).length;
  const tri = h("div", "triage");
  tri.append(h("span", "", plural(c.stops.length, "stop")));
  if (untestedN) tri.append(h("span", "tri-sep", "\u00b7"), h("span", "tri-risk", `${untestedN} without a test`));
  body.append(tri);
  const ol = h("ol", "route");
  c.stops.forEach((st, i) => {
    const li = h("li", `stop${i === c.step ? " current" : i < c.step ? " done" : ""}${st.kind === "attention" ? " warn" : ""}`);
    const headRow = h("div", "stop-head");
    headRow.append(h("span", "stop-dot"));
    const title = button("stop-title", st.title, () => c.onStep(i));
    if (i === c.step) title.setAttribute("aria-current", "step");
    headRow.append(title, h("span", `lvl-tag${st.kind === "attention" ? " red" : ""}`, st.tag));
    li.append(headRow);
    if (i !== c.step) li.append(h("p", "stop-sum", st.text));
    if (i === c.step) {
      const b = h("div", "stop-body");
      b.append(h("p", "narr", st.text));
      if (st.kind === "station" && st.id) {
        const s = c.report.stations.find((x) => x.id === st.id);
        if (s) b.append(fileList(s.changes, c.onOpenFile));
      } else if (st.kind === "story") {
        const want = new Set(st.files ?? []);
        const all = [...c.report.stations.flatMap((x) => x.changes), ...c.report.unowned];
        b.append(fileList(all.filter((x) => want.has(x.path)), c.onOpenFile));
      } else if (st.kind === "tests") {
        testsBody(b, c.report);
      } else if (st.kind === "lines") {
        linesBody(b, c.report.full ?? c.report, c.onPlace);
      } else if (st.kind === "attention") {
        b.append(fileList(c.report.unowned));
        const ar = assignRow(c, c.report.unowned.map((x) => x.path));
        if (ar) b.append(ar);
        for (const am of c.report.ambiguous) {
          const p = h("p", "narr small", `${am.change.path} is claimed by ${am.stations.join(", ")}.`);
          b.append(p);
        }
      }
      const here = new Set<string>(st.kind === "station" && st.id ? (c.report.stations.find((x) => x.id === st.id)?.changes ?? []).map((x) => x.path) : st.files ?? []);
      for (const k of c.report.review?.risks ?? []) if (here.has(k.path)) b.append(riskCard(k, c));
      for (const d of c.report.review?.decisions ?? []) if (here.has(d.path)) b.append(decisionCard(d));
      li.append(b);
    }
    ol.append(li);
  });
  body.append(ol);
  const rec = c.report.review?.recommendation;
  if (rec) {
    const box = h("div", "rec-end");
    box.append(h("div", "zlabel plain", "RECOMMENDATION"), recCard(rec, c.report.review?.by ? `written by ${c.report.review.by}` : "", c.report.tour?.edited));
    body.append(box);
  }

  const prev = button("btn", "\u2190 Back", () => c.onStep(c.step - 1));
  prev.disabled = c.step === 0;
  const last = c.step >= c.stops.length - 1;
  const next = c.onSubmitReview && last ? button("btn primary", "Submit review", c.onSubmitReview) : button("btn primary", "Next \u2192", () => c.onStep(c.step + 1));
  next.disabled = last && !c.onSubmitReview;
  foot.hidden = false;
  foot.append(prev, h("span", "spacer"), h("span", "foot-count", `Stop ${c.step + 1} of ${c.stops.length}`), h("span", "spacer"), next);
}

function testsBody(b: HTMLElement, r: Report): void {
  const covers = r.covers ?? [];
  const bare = covers.filter(untested);
  const covered = covers.filter((c) => !untested(c));
  if (bare.length) {
    b.append(h("span", "mini", "No test references these"));
    const ul = h("ul", "whys bare");
    for (const c of bare) ul.append(h("li", "", `${c.file}:${c.line} ${c.def}`));
    b.append(ul);
  }
  if (covered.length) {
    b.append(h("span", "mini", "Referenced by a test"));
    const ul = h("ul", "whys");
    for (const c of covered) {
      const t = c.tests!;
      const via = c.via?.length ? ` (through ${c.via.join(", ")})` : "";
      ul.append(h("li", "", `${c.file}:${c.line} ${c.def} ← ${t.slice(0, 2).join(", ")}${t.length > 2 ? ` and ${t.length - 2} more` : ""}${via}`));
    }
    b.append(ul);
  }
}

function whyList(why: Why[], total: number | undefined): HTMLUListElement {
  const ul = h("ul", "whys");
  for (const w of why) ul.append(h("li", "", whyText(w)));
  if (total && total > why.length) ul.append(h("li", "muted", `...and ${total - why.length} more`));
  return ul;
}

function linesBody(b: HTMLElement, r: Report, onPlace: (id: string | null) => void): void {
  const name = (id: string) => r.stations.find((s) => s.id === id)?.name ?? id;
  const row = (e: { from: string; to: string }, tag = "") => {
    const hd = h("div", "line-head");
    hd.append(button("link", `${name(e.from)} → ${name(e.to)}`, () => onPlace(e.from)));
    if (tag) hd.append(h("span", "lvl-tag", tag));
    return hd;
  };
  for (const e of r.edges.filter((x) => x.lit && !x.gap)) {
    const d = h("div", "line-item");
    d.append(row(e, e.status && e.status !== "solid" && e.status !== "package" ? statusText(e) : ""));
    if (e.why) d.append(whyList(e.why, e.whyTotal));
    b.append(d);
  }
  const gaps = r.edges.filter((x) => x.lit && x.gap);
  if (gaps.length) {
    b.append(h("span", "mini", "Crossed, but not in the station file"));
    for (const e of gaps) {
      const d = h("div", "line-item gapi");
      d.append(row(e));
      if (e.why) d.append(whyList(e.why, e.whyTotal));
      b.append(d);
    }
    b.append(h("p", "narr small", "Add these to .diffora/stations.yaml, or leave them out on purpose."));
  }
  const un = r.untraced ?? [];
  if (un.length) {
    b.append(h("span", "mini", "Could not be traced"));
    b.append(h("p", "narr small", `${plural(un.length, "use")} in changed code could not be followed to the code it calls, so any line it crosses is not lit.`));
    const ul = h("ul", "whys");
    for (const w of un.slice(0, 8)) ul.append(h("li", "", whyText(w)));
    if (un.length > 8) ul.append(h("li", "muted", `...and ${un.length - 8} more`));
    b.append(ul);
  }
  const loose = r.loose ?? [];
  if (loose.length) {
    b.append(h("span", "mini", "Changed lines outside any function"));
    b.append(h("p", "narr small", "These light no line. Module-level code is not followed."));
    const ul = h("ul", "whys");
    for (const l of loose.slice(0, 8)) ul.append(h("li", "", l.start === l.end ? `${l.file}:${l.start}` : `${l.file}:${l.start}-${l.end}`));
    if (loose.length > 8) ul.append(h("li", "muted", `...and ${loose.length - 8} more`));
    b.append(ul);
  }
}

function appendConnections(body: HTMLElement, c: PanelCtx, id: string): void {
  const { report: r } = c;
  const conns = connections(r, id, true);
  if (conns.length) {
    body.append(h("span", "mini", "Connections"));
    const ul = h("ul", "calls-out");
    for (const cn of conns) {
      const li = h("li");
      const other = r.stations.find((x) => x.id === cn.other);
      li.append(h("span", "lb", cn.dir === "out" ? "→" : "←"));
      const name = other ? button("link", other.name, () => c.onPlace(other.id)) : h("span", "", cn.other);
      li.append(h("span", "", cn.dir === "out" ? "Calls " : "Called by "), name);
      if (cn.label) li.append(h("span", "muted", ` · ${cn.label}`));
      const sx = statusText(cn.edge);
      if (cn.edge.lit) li.append(h("span", "litmark", " · crossed by this PR"));
      if (sx && cn.edge.status !== "solid" && cn.edge.status !== "package") li.append(h("div", "muted small", sx));
      if (cn.edge.lit && cn.edge.why) li.append(whyList(cn.edge.why, cn.edge.whyTotal));
      ul.append(li);
    }
    body.append(ul);
  }
}

function placeView(body: HTMLElement, c: PanelCtx): void {
  const { report: r, analysis: a } = c;
  body.append(button("back", "← Back to the review", () => c.onPlace(null)));

  if (c.place === UNOWNED_ID) {
    body.append(h("div", "place-kind", "Needs attention"), h("h2", "place-name", "Unowned files"));
    body.append(h("span", "status warn", `${plural(r.unowned.length, "file")} no station owns`));
    body.append(h("p", "place-desc", c.onAssign
      ? "These changed files match no station, so the map cannot place them. Give them to a station here; Diffora writes the change into .diffora/stations.yaml for you."
      : "These changed files match no station, so the map cannot place them. Add them to a station in .diffora/stations.yaml, or to hide if they are not part of the system. Open the PR with `diffora view -edit` to do it from this page."));
    body.append(h("span", "mini", "Changed files"), fileList(r.unowned));
    const ar = assignRow(c, r.unowned.map((x) => x.path));
    if (ar) body.append(ar);
    return;
  }
  const st = r.stations.find((x) => x.id === c.place);
  if (!st) return;
  const role = a.role.get(st.id);
  body.append(h("div", "place-kind", `Station${st.outside ? " · outside this repo" : ""}`), h("h2", "place-name", st.name));
  const kind = changeKind(st);
  if (kind) body.append(h("span", `status ${kind}`, kind === "added" ? "New files in this PR" : "Changed in this PR"));
  else if (role === "neighbor") body.append(h("span", "status none", "Next to a changed station"));
  else body.append(h("span", "status none", "Not changed by this PR"));
  if (st.changes.length) {
    body.append(h("p", "place-desc", `${plural(st.changes.length, "file")} changed: ${breakdown(st.changes)}.`));
    body.append(h("span", "mini", "Changed files"), fileList(st.changes));
  }
  const rest = unchangedRow(st.unchanged);
  if (rest) body.append(rest);
  appendConnections(body, c, st.id);
  const v = h("div", "verdict");
  v.append(button("btn", "Zoom to it", () => c.onZoom(st.id)));
  body.append(v);
}
