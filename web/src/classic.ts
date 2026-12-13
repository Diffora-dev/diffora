// The Classic Diff tab: every changed file as one diff, top to bottom, like a
// pull request page. Built from report.diffs; text is set with textContent only.

import { rowsDiff, splitRows, type Row } from "./filerows.ts";
import { countFor, sideOf, type Store } from "./comments.ts";
import { createCommenter } from "./linecomments.ts";
import { baseName } from "./model.ts";
import type { Change, ConflictFile, ConflictHunk, Cover, Report } from "./types.ts";

export interface Classic {
  el: HTMLElement;
  /** Open a file's diff and scroll to it. */
  show(path: string): void;
}

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}

function btn(cls: string, text: string, on: () => void): HTMLButtonElement {
  const b = h("button", cls, text);
  b.type = "button";
  b.addEventListener("click", on);
  return b;
}

const untested = (c: Cover): boolean => !(c.tests && c.tests.length) && !(c.via && c.via.length);

type Zone = "owned" | "unowned" | "hidden";
type Section = { change: Change; head: HTMLElement; body: HTMLElement; open: boolean; chevron: HTMLElement; hidden: HTMLElement };

/** The files to list: every changed file once, hidden files last, code before tests, in path order. */
export function classicFiles(r: Report): { change: Change; zone: Zone }[] {
  const seen = new Set<string>();
  const out: { change: Change; zone: Zone }[] = [];
  const add = (c: Change, zone: Zone) => {
    if (seen.has(c.path)) return;
    seen.add(c.path);
    out.push({ change: c, zone });
  };
  for (const s of r.stations) for (const c of s.changes) add(c, "owned");
  for (const c of r.unowned) add(c, "unowned");
  for (const c of r.hiddenFiles ?? []) add(c, "hidden");
  const last = (f: { change: Change; zone: Zone }) => Number(f.zone === "hidden");
  return out.sort((a, b) => last(a) - last(b) || Number(!!a.change.test) - Number(!!b.change.test) || a.change.path.localeCompare(b.change.path));
}

/** A file's Conflict with the base tip: its conflicts' lines, or a plain reason when git has no lines to show. */
export function conflictOf(r: Report, c: Change): { hunks: ConflictHunk[] } | { reason: string } | null {
  const f = r.conflicts?.files?.find((x) => x.path === c.path);
  if (!f) return null;
  if (f.hunks?.length) return { hunks: f.hunks };
  const base = baseName(r);
  switch (f.kind) {
    case "modify/delete": return { reason: c.status === "D" ? `This PR deleted this file; ${base} changed it.` : `${base} deleted this file; this PR changed it.` };
    case "binary": return { reason: `This PR and ${base} both changed this binary file.` };
    case "rename/delete": return { reason: "One side renamed this file and the other deleted it." };
    case "rename/rename": return { reason: `This PR and ${base} renamed this file to different names.` };
    default: return { reason: `Git cannot merge this file with ${base} (${f.kind}).` };
  }
}

/** Conflicting paths that are not among the changed files, such as a file git followed through a rename. */
export function extraConflicts(r: Report): ConflictFile[] {
  const changed = new Set(classicFiles(r).map((f) => f.change.path));
  return (r.conflicts?.files ?? []).filter((f) => !changed.has(f.path));
}

/** The Conflict above a file's diff: one block per conflict, this PR's lines then the base branch's, or the plain reason. */
export function conflictBlocks(r: Report, c: Change): HTMLElement[] {
  const cf = conflictOf(r, c);
  if (!cf) return [];
  if ("reason" in cf) return [h("p", "cl-note cl-why", `Conflict: ${cf.reason}`)];
  return cf.hunks.map((hk, i) => {
    const box = h("div", "cl-conf");
    box.setAttribute("role", "group");
    box.setAttribute("aria-label", `Conflict ${i + 1} of ${cf.hunks.length}`);
    const side = (label: string, lines: string[]) => {
      box.append(h("div", "cl-hunk", label));
      for (const l of lines) {
        const line = h("div", "cl-line");
        line.append(h("span", "cl-c", l));
        box.append(line);
      }
    };
    side("This PR", hk.ours);
    side(baseName(r), hk.theirs);
    return box;
  });
}

/** `store` and `onSubmit` are set when a server can sync comments with GitHub: lines then take comments and the footer sends the review. */
export function createClassic(report: Report, onBack: () => void, store?: Store, onSubmit?: () => void): Classic {
  const el = h("section", "classic");
  el.setAttribute("aria-label", "Classic diff");
  const files = classicFiles(report);
  const state = { split: false };
  const sections = new Map<string, Section>();

  // ---- toolbar
  const bar = h("div", "cl-bar");
  const seg = h("div", "seg2");
  const mk = (label: string, split: boolean) => {
    const b = btn("", label, () => { state.split = split; paintSeg(); renderAll(); });
    b.dataset.split = String(split);
    seg.append(b);
  };
  mk("Unified", false);
  mk("Split", true);
  const paintSeg = () => seg.querySelectorAll("button").forEach((b) => b.classList.toggle("on", (b as HTMLElement).dataset.split === String(state.split)));
  bar.append(seg, btn("sbtn", "Collapse all", () => setAll(false)), btn("sbtn", "Expand all", () => setAll(true)));

  const body = h("div", "cl-body");
  const foot = h("div", "cl-foot");
  const pendingText = h("span", "cl-pend");
  foot.append(h("span", "", `Classic diff view · ${files.length === 1 ? "1 file" : `all ${files.length} files`}`), h("span", "grow"));
  if (store) foot.append(pendingText);
  foot.append(btn("sbtn", "Back to map", onBack));
  if (store && onSubmit) foot.append(btn("sbtn primary write", "Submit review", onSubmit));
  const paintPending = (): void => {
    const n = store?.state.pending.length ?? 0;
    pendingText.textContent = n ? `${n} pending ${n === 1 ? "comment" : "comments"} · syncs to GitHub` : "";
  };
  el.append(bar, body, foot);

  function setAll(open: boolean): void {
    for (const s of sections.values()) setOpen(s, open);
  }
  function setOpen(s: Section, open: boolean): void {
    s.open = open;
    s.chevron.textContent = open ? "▾" : "▸";
    s.body.hidden = !open;
    s.hidden.hidden = open;
    if (open && !s.body.firstChild) s.body.append(...conflictBlocks(report, s.change), diffTable(s.change.path));
    s.head.setAttribute("aria-expanded", String(open));
  }

  function diffTable(path: string): HTMLElement {
    const d = report.diffs?.[path];
    const rows = rowsDiff(d);
    if (!rows || rows.length === 0) {
      return h("p", "cl-note", d?.binary ? "Binary file, no text diff." : "No text diff for this file.");
    }
    const covers = (report.covers ?? []).filter((c) => c.file === path);
    const tagAt = new Map<number, Cover>();
    for (const c of covers) tagAt.set(c.line, c);
    const wrap = h("div", "cl-code");
        const cm = store ? createCommenter({ path, store, host: wrap }) : null;
    const commentable = (row: HTMLElement, side: "LEFT" | "RIGHT", n: number | undefined): void => cm?.line(row, side, n);
    const tag = (row: HTMLElement, n: number | undefined) => {
      const c = n ? tagAt.get(n) : undefined;
      if (c && untested(c)) row.append(h("span", "ctag2", "no test"));
    };
    if (!state.split) {
      for (const r of rows) {
        if (r.k === "hh") { wrap.append(h("div", "cl-hunk", r.s)); continue; }
        const line = h("div", `cl-line ${r.k}`);
        line.append(h("span", "cl-n", String((r.k === "del" ? r.o : r.n) ?? "")), h("span", "cl-s", r.k === "add" ? "+" : r.k === "del" ? "−" : " "), h("span", "cl-c", r.s));
        tag(line, r.n);
        wrap.append(line);
        commentable(line, sideOf(r.k), r.k === "del" ? r.o : r.n);
      }
    } else {
      for (const r of splitRows(rows as Row[])) {
        if (r.hh !== undefined) { wrap.append(h("div", "cl-hunk", r.hh)); continue; }
        const ctx = r.l && r.r && r.l === r.r;
        const line = h("div", "cl-split");
        const side = (x: typeof r.l, kind: string) => {
          const c = h("div", `cl-half ${x ? (ctx ? "ctx" : kind) : "void"}`);
          c.append(h("span", "cl-n", String(x ? (kind === "del" ? x.o : x.n) ?? "" : "")), h("span", "cl-c", x?.s ?? ""));
          return c;
        };
        const right = side(r.r, "add");
        tag(right, r.r?.n);
        const left = side(r.l, "del");
        line.append(left, right);
        wrap.append(line);
        // a removed line takes its comments on the left; any other on the right (the side GitHub calls RIGHT)
        if (r.l && !r.r) commentable(left, "LEFT", r.l.o);
        else commentable(right, "RIGHT", r.r?.n);
      }
    }
    cm?.finish();
    return wrap;
  }

  function renderAll(): void {
    const openNow = new Set([...sections].filter(([, s]) => s.open).map(([p]) => p));
    body.replaceChildren();
    sections.clear();
    if (files.length === 0) body.append(h("p", "cl-note", "No files changed between these revisions."));
    const extra = extraConflicts(report);
    if (extra.length) {
      const box = h("section", "cl-extra");
      box.append(h("p", "cl-note cl-why", `Also in conflict with ${baseName(report)}, though not among this PR's changed files:`));
      for (const f of extra) box.append(h("p", "cl-note cl-name", f.path), ...conflictBlocks(report, { path: f.path, status: "M" }));
      body.append(box);
    }
    files.forEach(({ change: c, zone }, i) => {
      const d = report.diffs?.[c.path];
      const sec = h("section", "cl-file");
      sec.dataset.p = c.path;
      const head = h("button", "cl-head");
      head.type = "button";
      const chevron = h("span", "cl-chev");
      const dot = h("span", `cl-dot ${zone === "unowned" || c.status === "D" ? "r" : c.status === "A" ? "g" : "o"}`);
      head.append(chevron, dot, h("span", "cl-name", c.path));
      if (zone === "unowned") head.append(h("span", "tag2 red", "NO OWNER"));
      if (zone === "hidden") head.append(h("span", "tag2", "HIDDEN"));
      if (conflictOf(report, c)) head.append(h("span", "tag2 red", "CONFLICT"));
      const nc = store ? countFor(c.path, store.state.inline, store.state.pending) : 0;
      if (nc) head.append(h("span", "tag2 blue", `${nc} ${nc === 1 ? "comment" : "comments"}`));
      head.append(h("span", "grow"));
      const hidden = h("span", "cl-hid", d ? `${d.add + d.del} changed ${d.add + d.del === 1 ? "line" : "lines"} hidden` : "");
      head.append(hidden);
      if (d) {
        head.append(h("span", "cl-add", `+${d.add}`));
        if (d.del) head.append(h("span", "cl-del", `−${d.del}`));
      }
      const bodyEl = h("div", "cl-fbody");
      sec.append(head, bodyEl);
      const s = { change: c, head, body: bodyEl, open: false, chevron, hidden };
      sections.set(c.path, s);
      head.addEventListener("click", () => setOpen(s, !s.open));
      setOpen(s, openNow.size ? openNow.has(c.path) : i === 0);
      body.append(sec);
    });
  }
  paintSeg();
  renderAll();
  paintPending();
  // Comments arriving or leaving redraw the open files; a box being typed in is left alone.
  store?.subscribe(() => {
    paintPending();
    if (!el.querySelector(".cm-ta:focus") && !store.state.busy) renderAll();
  });

  return {
    el,
    show(path) {
      const s = sections.get(path);
      if (!s) return;
      setOpen(s, true);
      s.head.scrollIntoView({ block: "start" });
    },
  };
}
