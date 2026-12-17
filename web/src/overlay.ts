// The file overlay: a changed (or neighbouring) file read in the diff only or
// in full, unified or split, beside the files that use it and that it uses.
// Either pane can fill the overlay. Clicking a file in the graph opens it.

import { NONE, type Capabilities } from "./caps.ts";
import { classicFiles, conflictBlocks } from "./classic.ts";
import { labels, neighbours, rowsDiff, rowsFull, splitRows, type Neighbour, type Row } from "./filerows.ts";
import { sideOf, type Store } from "./comments.ts";
import { createCommenter, type Commenter } from "./linecomments.ts";
import type { Cover, Report } from "./types.ts";
import { untested } from "./zones.ts";

export interface Overlay {
  destroy(): void;
  open(path: string): void;
  close(): void;
  isOpen(): boolean;
}

const NS = "http://www.w3.org/2000/svg";

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}

/** Something is being fetched: a spinner, no words. */
function spinner(): HTMLElement {
  const e = h("div", "ospin");
  e.setAttribute("role", "status");
  e.setAttribute("aria-label", "Loading");
  return e;
}

function btn(cls: string, text: string, on: () => void): HTMLButtonElement {
  const b = h("button", cls, text);
  b.type = "button";
  b.addEventListener("click", on);
  return b;
}

function s<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>, text?: string): SVGElementTagNameMap[K] {
  const e = document.createElementNS(NS, tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
  if (text !== undefined) e.textContent = text;
  return e;
}

const base = (p: string) => p.slice(p.lastIndexOf("/") + 1);
const plural = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
const SIGN = { add: "+", del: "−", ctx: " ", hh: "" } as const;

type Focus = "file" | "graph" | null;

export function pollGraph(url: string, signal: AbortSignal, wait = 1500, tries = 240): Promise<Response> {
  return fetch(url, { signal }).then((r) => r.status === 202 && --tries > 0
    ? new Promise((ok) => setTimeout(ok, wait)).then(() => pollGraph(url, signal, wait, tries))
    : r);
}

/** `store` and `onSubmit` are set when a server can sync comments with GitHub: lines then take comments and the card gets a review bar. */
export function createOverlay(host: HTMLElement, report: Report, stationOf: (path: string) => string, caps: Capabilities = NONE, store?: Store, onSubmit?: () => void): Overlay {
  const state = { mode: "diff" as "diff" | "full", layout: "unified" as "unified" | "split", focus: null as Focus, cover: true };
  const history: string[] = [];
  let cur: string | null = null;
  const life = new AbortController();

  const root = h("div", "ovl");
  root.hidden = true;
  const card = h("div", "ovl-card");
  card.setAttribute("role", "dialog");
  card.setAttribute("aria-modal", "true");
  root.append(card);
  host.append(root);

  // Files whose text is not in the report are read from the server that opened the page, when there is one
  // (`diffora serve`: the repo is on its disk). A saved `diffora map` file has no server, so it only has what it embeds.
  const asked = new Map<string, { text?: string; error?: string }>();
  const where = /^\/([^/]+)\/([^/]+)\/pull\/(\d+)/.exec(location.pathname);
  const canFetch = !!where && caps.files;
  const canGraph = !!where && caps.graph;
  const canComment = !!store;
  function textOf(p: string): { text?: string; note?: string; loading?: boolean } {
    const own = report.files?.[p];
    if (own !== undefined) return { text: own };
    if (!canFetch) return { note: "The full text of this file is not in this report. A saved `diffora map` page embeds the changed files and the files around them; open the pull request through `diffora serve` to read any file." };
    const got = asked.get(p);
    if (got?.text !== undefined) return { text: got.text };
    if (got?.error) return { note: got.error };
    if (!got) {
      asked.set(p, {});
      fetch(`/api/file/${where![1]}/${where![2]}/${where![3]}?path=${encodeURIComponent(p)}`)
        .then(async (r) => {
          if (r.ok) asked.set(p, { text: await r.text() });
          else asked.set(p, { error: r.status === 413 ? "This file is too large to show here." : r.status === 415 ? "A binary file: there is no text to show." : "Could not read this file from the repository." });
        })
        .catch(() => asked.set(p, { error: "Could not reach the server to read this file." }))
        .finally(() => { if (cur === p && !root.hidden) render(); });
    }
    return { loading: true };
  }

  // Callers and callees of a file the PR did not change are not in the report. The server works them out
  // for the whole repo the first time anyone asks (it answers 202 until then), and every later file is instant.
  type Graph = { callers: Neighbour[]; callees: Neighbour[] };
  const graphs = new Map<string, { n?: Graph; error?: string }>();
  function graphOf(p: string): { n?: Graph; note?: string; loading?: boolean } {
    const got = graphs.get(p);
    if (got?.n) return { n: got.n };
    if (got?.error) return { note: got.error };
    if (!got) {
      graphs.set(p, {});
      const done = (): void => { if (cur === p && !root.hidden) render(); };
      pollGraph("/api/graph/" + where![1] + "/" + where![2] + "/" + where![3] + "?path=" + encodeURIComponent(p), life.signal)
        .then(async (r) => {
          if (r.ok) {
            const j = (await r.json()) as Partial<Graph>;
            graphs.set(p, { n: { callers: j.callers ?? [], callees: j.callees ?? [] } });
          } else graphs.set(p, { error: "Could not work out callers and callees for this file." });
          done();
        })
        .catch(() => { if (life.signal.aborted) return; graphs.set(p, { error: "Could not reach the server to look up callers and callees." }); done(); });
    }
    return { loading: true };
  }

  const covers = (p: string): Cover[] => (report.covers ?? []).filter((c) => c.file === p);

  function seg<T extends string>(label: string, value: T, opts: [T, string][], set: (v: T) => void): HTMLElement {
    const g = h("div", "oseg");
    g.setAttribute("role", "group");
    g.setAttribute("aria-label", label);
    for (const [v, text] of opts) {
      const b = h("button", "", text);
      b.type = "button";
      b.setAttribute("aria-pressed", String(v === value));
      b.addEventListener("click", () => { set(v); render(); });
      g.append(b);
    }
    return g;
  }

  /** What the coverage gutter says about a line: its colour class and what it means when hovered. */
  type Shade = (n: number | undefined) => { cls: string; title: string } | null;

  function codeTable(rows: Row[], split: boolean, shade: Shade | null, comments?: (host: HTMLElement, cols: number) => Commenter): HTMLElement {
    const tbl = h("table", "cd" + (split ? " sp" : "") + (shade ? " wcov" : ""));
    const body = h("tbody");
    const td = (cls: string, text: string) => { const c = h("td", cls); c.textContent = text; return c; };
    // The coverage gutter is a narrow cell beside the line numbers: a bar in the line's colour, with the reason on hover.
    const gutter = (n: number | undefined): HTMLElement => {
      const s = shade?.(n) ?? null;
      const c = h("td", "cvg" + (s ? " " + s.cls : ""));
      if (s) c.title = s.title;
      return c;
    };
    const span = shade ? 1 : 0;
    // Comments sit in a row of their own under the line; the "+" goes in the line-number cell.
    const cm = comments?.(tbl, (split ? 4 : 3) + span) ?? null;
    if (!split) {
      for (const r of rows) {
        const s = r.k === "hh" ? null : shade?.(r.n) ?? null;
        const tr = h("tr", r.k === "hh" ? r.k : (r.k + " " + (s?.cls ?? "")).trim());
        if (r.k === "hh") {
          const c = td("", r.s);
          c.colSpan = 3 + span;
          tr.append(c);
        } else {
          const code = td("cc", SIGN[r.k] + " " + r.s);
          const lo = td("ln", r.o ? String(r.o) : ""), ln = td("ln", r.n ? String(r.n) : "");
          tr.append(lo, ln);
          if (shade) tr.append(gutter(r.n));
          tr.append(code);
          body.append(tr);
          cm?.line(tr, sideOf(r.k), r.k === "del" ? r.o : r.n, r.k === "del" ? lo : ln);
          continue;
        }
        body.append(tr);
      }
    } else {
      for (const r of splitRows(rows)) {
        const tr = h("tr");
        if (r.hh !== undefined) {
          tr.className = "hh";
          const c = td("", r.hh);
          c.colSpan = 4 + span;
          tr.append(c);
        } else {
          const l = r.l, n = r.r;
          const ctx = l && n && l === n;
          const s = shade?.(n?.n) ?? null;
          tr.className = ((ctx ? "ctx " : "") + (s?.cls ?? "")).trim();
          const lc = td("cc " + (l ? (ctx ? "" : "del") : "void"), l?.s ?? "");
          const rc = td("cc " + (n ? (ctx ? "" : "add") : "void"), n?.s ?? "");
          const lln = td("ln " + (l ? (ctx ? "" : "del") : "void"), l?.o ? String(l.o) : ""), rln = td("ln " + (n ? (ctx ? "" : "add") : "void"), n?.n ? String(n.n) : "");
          tr.append(lln, lc, rln);
          if (shade) tr.append(gutter(n?.n));
          tr.append(rc);
          body.append(tr);
          // a removed line with nothing opposite takes its comments on the left; any other on the right
          if (l && !n) cm?.line(tr, "LEFT", l.o, lln);
          else cm?.line(tr, "RIGHT", n?.n, rln);
          continue;
        }
        body.append(tr);
      }
    }
    tbl.append(body);
    cm?.finish();
    return tbl;
  }

  function filePane(p: string): HTMLElement {
    const d = report.diffs?.[p];
    const mode = d ? state.mode : "full";
    const sec = h("section", "opane pf");
    const bar = h("div", "osh");
    bar.append(h("h4", "", "File"));
    const change = classicFiles(report).find((f) => f.change.path === p)?.change;
    const conflict = change ? conflictBlocks(report, change) : [];
    if (conflict.length) bar.append(h("span", "tag2 red", "CONFLICT"));
    if (d && !d.binary) {
      const st = h("span", "ostat");
      st.append(h("b", "add", `+${d.add}`), " ", h("b", "del", `−${d.del}`));
      bar.append(st);
    } else if (!d) {
      bar.append(h("span", "omute", "not changed in this PR"));
    }
    bar.append(h("span", "grow"));
    const cv = covers(p);
    if (cv.length) {
      const t = h("button", "oxp cov-btn", "Coverage");
      t.type = "button";
      t.setAttribute("aria-pressed", String(state.cover));
      t.title = "Colour the lines of the changed functions: green when a test calls or names the function, red when none does. It reads the code; it is not a coverage run.";
      t.addEventListener("click", () => { state.cover = !state.cover; render(); });
      bar.append(t);
    }
    if (d) bar.append(seg("Show", mode, [["diff", "Diff only"], ["full", "Full file"]], (v) => { state.mode = v; }));
    bar.append(seg("Layout", state.layout, [["unified", "Unified"], ["split", "Split"]], (v) => { state.layout = v; }));
    bar.append(expandButton("file"));
    sec.append(bar);

    const body = h("div", "obody code");
    body.append(...conflict);
    const full = mode === "full" ? textOf(p) : {};
    const rows = mode === "diff" ? rowsDiff(d) : rowsFull(full.text, d);
    if (d?.binary) {
      body.append(h("p", "onote", "A binary file: there is no text to show."));
    } else if (!rows) {
      if (full.loading) body.append(spinner());
      else body.append(h("p", "onote", mode === "full"
        ? full.note ?? "The full text of this file is not available."
        : "This report has no code for the file. Run `diffora map` to get it."));
    } else {
      // Lines of a changed function: green when a test reaches it, red when none does. The smallest function around a line decides.
      // A report from an older build has no function extents; then only the first changed line of each function can be marked.
      const shade: Shade | null = state.cover && cv.length
        ? (n) => {
            if (!n) return null;
            let best: Cover | undefined;
            const size = (c: Cover) => (c.end ?? c.line) - (c.start ?? c.line);
            for (const c of cv) if (n >= (c.start ?? c.line) && n <= (c.end ?? c.line) && (!best || size(c) < size(best))) best = c;
            if (!best) return null;
            const names = [...(best.tests ?? []), ...(best.via ?? [])];
            return untested(best)
              ? { cls: "cov-bad", title: "No test calls or names " + best.def }
              : { cls: "cov-ok", title: best.def + " is reached by: " + [...new Set(names)].join(", ") };
          }
        : null;
      // GitHub takes comments only on lines inside the diff: in the full file, the unchanged lines outside it have no "+".
      const inDiff = new Set<number>();
      for (const hk of d?.hunks ?? []) for (const l of hk.lines) if (l.n) inDiff.add(l.n);
      const comments = store && canComment && d
        ? (tbl: HTMLElement, cols: number): Commenter => {
            const c = createCommenter({
              path: p, store, host: tbl,
              mount: (t) => {
                const tr = h("tr", "cm-trow");
                const cell = h("td");
                cell.colSpan = cols;
                cell.append(t);
                tr.append(cell);
                return tr;
              },
            });
            return { line: (row, side, n, plus) => { if (side === "LEFT" || mode === "diff" || (n && inDiff.has(n))) c.line(row, side, n, plus); }, finish: c.finish };
          }
        : undefined;
      body.append(codeTable(rows, state.layout === "split", shade, comments));
      if (d?.truncated && mode === "diff") body.append(h("p", "onote", "Only the first part of this file's diff is shown; it is very long."));
    }
    sec.append(body);
    sec.dataset.scrollTo = mode === "full" ? "change" : "";
    return sec;
  }

  function graphPane(p: string): HTMLElement {
    const sec = h("section", "opane pg");
    const bar = h("div", "osh");
    bar.append(h("h4", "", "Callers and callees"), h("span", "grow"), expandButton("graph"));
    sec.append(bar);
    const body = h("div", "obody");
    // Files the PR changed use the report's graph, which has the traced calls. Others, when a server is there, are looked up.
    let n = neighbours(report.graph, p);
    let note = report.diffs ? "No callers or callees were traced for this file." : "This report has no file graph. Run `diffora map` to get it.";
    let loading = false;
    if (canGraph && !report.diffs?.[p]) {
      const lazy = graphOf(p);
      if (lazy.n) {
        n = lazy.n.callers.length || lazy.n.callees.length ? lazy.n : null;
        if (!n) note = "No other file in the repository imports or calls this one, and it uses no other file.";
      } else if (lazy.loading) {
        loading = true;
      } else if (lazy.note) {
        note = lazy.note;
      }
    }
    if (!n) {
      body.append(loading ? spinner() : h("p", "onote", note));
      sec.append(body);
      return sec;
    }
    const total = { callers: n.callers.length, callees: n.callees.length };
    const CAP = 24; // a file used all over the repo would otherwise draw a graph taller than the screen
    n = { callers: n.callers.slice(0, CAP), callees: n.callees.slice(0, CAP) };
    body.append(h("div", "omute", plural(total.callers, "caller") + " · " + plural(total.callees, "callee") + " · click a file to open it"));
    if (total.callers > CAP || total.callees > CAP) body.append(h("div", "omute", "Showing the first " + CAP + " of each, calls before imports."));
    const W = 560, bw = 150, bh = 26, gap = 8;
    const rowsN = Math.max(n.callers.length, n.callees.length, 1);
    const H = rowsN * (bh + gap) + 20, mid = H / 2;
    const svg = s("svg", { viewBox: `0 0 ${W} ${H}`, width: "100%", class: "ograph" });
    svg.style.maxWidth = state.focus === "graph" ? "980px" : "640px";
    const defs = s("defs", {});
    const mk = s("marker", { id: "oa", viewBox: "0 0 10 10", refX: 9, refY: 5, markerWidth: 6, markerHeight: 6, orient: "auto" });
    mk.append(s("path", { d: "M1 1L9 5L1 9z", class: "oah" }));
    defs.append(mk);
    svg.append(defs);
    const column = (list: { path: string; call: boolean }[], x: number, callers: boolean) => {
      const lab = labels(list.map((c) => c.path));
      list.forEach((c, i) => {
        const y = 10 + i * (bh + gap) + (H - 20 - list.length * (bh + gap) + gap) / 2;
        const x1 = callers ? x + bw : x;
        const x2 = callers ? W / 2 - 80 : W / 2 + 80;
        const xm = (x1 + x2) / 2;
        const d = callers ? `M${x1},${y + bh / 2} C${xm},${y + bh / 2} ${xm},${mid} ${x2},${mid}` : `M${x2},${mid} C${xm},${mid} ${xm},${y + bh / 2} ${x1},${y + bh / 2}`;
        svg.append(s("path", { d, class: "oe" + (c.call ? " call" : ""), "marker-end": "url(#oa)" }));
        const g = s("g", { class: "nd", tabindex: 0, role: "link", "data-p": c.path });
        g.append(s("title", {}, c.path), s("rect", { x, y, width: bw, height: bh, rx: 5 }), s("text", { x: x + 8, y: y + 17 }, lab[i]));
        svg.append(g);
      });
    };
    column(n.callers, 0, true);
    column(n.callees, W - bw, false);
    svg.append(s("rect", { x: W / 2 - 80, y: mid - 20, width: 160, height: 40, rx: 6, class: "oself" }), s("text", { x: W / 2, y: mid + 5, "text-anchor": "middle", class: "oselft" }, base(p)));
    body.append(svg);
    sec.append(body);
    return sec;
  }

  function expandButton(which: "file" | "graph"): HTMLElement {
    const b = h("button", "oxp", state.focus === which ? "Show both" : "Expand");
    b.type = "button";
    b.setAttribute("aria-pressed", String(state.focus === which));
    b.addEventListener("click", () => { state.focus = state.focus === which ? null : which; render(); });
    return b;
  }

  function render(keepScroll = false): void {
    const p = cur!;
    const scrolled = keepScroll ? card.querySelector<HTMLElement>(".pf .obody")?.scrollTop : undefined;
    card.replaceChildren();
    const head = h("div", "ovl-head");
    if (history.length) {
      const back = h("button", "oback", "← Back");
      back.type = "button";
      back.addEventListener("click", goBack);
      head.append(back);
    }
    const t = h("div", "ovl-title");
    const st = stationOf(p);
    t.append(h("div", "ovl-name", base(p)), h("div", "ovl-path", st ? `${p} · ${st}` : p));
    const x = h("button", "oclose", "Esc");
    x.type = "button";
    x.addEventListener("click", close);
    head.append(t, x);
    const grid = h("div", `ovl-grid${state.focus ? " f-" + state.focus : ""}`);
    const fp = filePane(p);
    grid.append(fp, graphPane(p));
    card.append(head, grid);
    if (store) {
      const n = store.state.pending.length;
      const foot = h("div", "cl-foot");
      foot.append(h("span", "grow"));
      if (n) foot.append(h("span", "cl-pend", `${n} pending ${n === 1 ? "comment" : "comments"} · syncs to GitHub`));
      foot.append(btn("sbtn", "Close", close));
      if (onSubmit) foot.append(btn("sbtn primary", "Submit review", onSubmit));
      card.append(foot);
    }
    const first = fp.querySelector<HTMLElement>("tr.add, tr.del, td.add, td.del");
    const body = fp.querySelector<HTMLElement>(".obody");
    if (scrolled !== undefined && body) body.scrollTop = scrolled;
    else if (first && body && fp.dataset.scrollTo === "change") body.scrollTop = Math.max(0, first.closest("tr")!.offsetTop - 90);
  }

  function open(p: string): void {
    if (cur && cur !== p && !root.hidden) history.push(cur);
    if (root.hidden) history.length = 0;
    cur = p;
    root.hidden = false;
    render();
    card.querySelector<HTMLElement>(".oclose")?.focus();
  }
  function goBack(): void {
    const p = history.pop();
    if (p) { cur = p; render(); }
  }
  function close(): void {
    root.hidden = true;
    history.length = 0;
  }

  root.addEventListener("click", (e) => {
    if (e.target === root) { close(); return; }
    const n = (e.target as Element).closest<SVGElement>(".nd");
    if (n) open(n.dataset.p!);
  });
  root.addEventListener("keydown", (e) => {
    const n = (e.target as Element).closest<SVGElement>(".nd");
    if (n && (e.key === "Enter" || e.key === " ")) { e.preventDefault(); open(n.dataset.p!); }
  });
  // Comments arriving or leaving redraw the open file where it was; a box being typed in is left alone.
  store?.subscribe(() => { if (!root.hidden && cur && !store.state.busy && !card.querySelector(".cm-ta:focus")) render(true); });
  const onKey = (e: KeyboardEvent): void => { if (e.key === "Escape" && !root.hidden) close(); };
  window.addEventListener("keydown", onKey);

  return { open, close, isOpen: () => !root.hidden, destroy: () => { window.removeEventListener("keydown", onKey); life.abort(); } };
}
