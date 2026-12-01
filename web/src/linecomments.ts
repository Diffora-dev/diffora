// Commenting on lines of a diff, shared by the Classic Diff tab and the map's file overlay.
// Each view draws its own rows (divs or table rows) and hands them over; this adds the "+" on a
// line (press it, drag to another line, or shift-click a second one to cover a range), lights the
// lines while a comment is being written, and puts GitHub's threads and the draft box under them.

import { slot, threadsFor, type Store, type Thread } from "./comments.ts";
import { threadRow } from "./review.ts";

export interface Commenter {
  /**
   * Make one line commentable. `row` lights up and gets its thread after it; `plus` is where the "+" goes
   * (default: the row itself). `n` is the line's number on `side` (the old file for LEFT, the new one for RIGHT).
   */
  line(row: HTMLElement, side: "LEFT" | "RIGHT", n: number | undefined, plus?: HTMLElement): void;
  /** Call once every line has been added: lights the lines of comments that cover several. */
  finish(): void;
}

export interface CommenterOptions {
  path: string;
  store: Store;
  /** Contains every row; the drag listens here. */
  host: HTMLElement;
  /** Wraps a thread so it can sit among the rows (a table row for a table). Default: the thread itself. */
  mount?: (thread: HTMLElement) => HTMLElement;
}

/** The last line a comment was started on, so a shift-click can extend from it. */
let anchor: { path: string; side: "LEFT" | "RIGHT"; line: number } | null = null;

export function createCommenter(o: CommenterOptions): Commenter {
  const { path, store, host } = o;
  const mount = o.mount ?? ((t) => t);
  const threads = new Map<string, Thread>(threadsFor(path, store.state.inline, store.state.pending));
  const rowAt = new Map<string, HTMLElement>();
  const letter = (side: "LEFT" | "RIGHT"): string => (side === "LEFT" ? "L" : "R");

  const mark = (side: "LEFT" | "RIGHT", a: number, b: number): void => {
    const [lo, hi] = a <= b ? [a, b] : [b, a];
    for (const [k, r] of rowAt) r.classList.toggle("cl-sel", k[0] === letter(side) && Number(k.slice(1)) >= lo && Number(k.slice(1)) <= hi);
  };
  const isThread = (el: Element | null, k: string): el is HTMLElement =>
    !!el && (el.classList.contains("cm-thread") || el.classList.contains("cm-trow")) && (el as HTMLElement).dataset.tslot === k;

  function compose(side: "LEFT" | "RIGHT", from: number, to: number): void {
    const [lo, hi] = from <= to ? [from, to] : [to, from];
    const row = rowAt.get(slot(side, hi));
    if (!row) return;
    if (lo === hi) {
      const next = row.nextElementSibling;
      if (isThread(next, slot(side, hi))) {
        next.querySelector<HTMLElement>(".cm-reply button")?.click();
        return;
      }
    }
    mark(side, lo, hi); // the lines stay lit while the box is open, so it is clear what the comment is about
    const t = threadRow({ path, line: hi, startLine: lo < hi ? lo : undefined, side, comments: [], pending: [] }, store, true, () => mark(side, 0, -1));
    const el = mount(t);
    el.dataset.tslot = slot(side, hi);
    row.after(el);
  }

  let drag: { side: "LEFT" | "RIGHT"; from: number; to: number } | null = null;
  const release = (e: MouseEvent): void => {
    document.removeEventListener("mouseup", release);
    if (!drag) return;
    const d = drag;
    drag = null;
    mark(d.side, 0, -1);
    const from = e.shiftKey && anchor && anchor.path === path && anchor.side === d.side ? anchor.line : d.from;
    anchor = { path, side: d.side, line: d.to };
    compose(d.side, from, d.to);
  };
  host.addEventListener("mouseover", (e) => {
    if (!drag) return;
    const k = (e.target as Element).closest<HTMLElement>("[data-slot]")?.dataset.slot;
    if (!k || k[0] !== letter(drag.side)) return;
    drag.to = Number(k.slice(1));
    mark(drag.side, drag.from, drag.to);
  });

  return {
    line(row, side, n, plus = row) {
      if (!n) return;
      row.dataset.slot = slot(side, n);
      rowAt.set(slot(side, n), row);
      const add = document.createElement("button");
      add.className = "cl-plus";
      add.textContent = "+";
      add.type = "button";
      add.title = "Comment on this line. Drag to comment on several lines, or shift-click another +";
      add.setAttribute("aria-label", `Comment on line ${n}`);
      add.addEventListener("mousedown", (e) => {
        if (e.button !== 0) return;
        e.preventDefault();
        drag = { side, from: n, to: n };
        mark(side, n, n);
        document.addEventListener("mouseup", release);
      });
      add.addEventListener("click", (e) => { if (e.detail === 0) compose(side, n, n); }); // the keyboard; a mouse press is handled above
      plus.append(add);
      const t = threads.get(slot(side, n));
      if (t) {
        const el = mount(threadRow(t, store));
        el.dataset.tslot = slot(side, n);
        row.after(el);
      }
    },
    finish() {
      for (const t of threads.values()) {
        const start = Math.min(t.line, ...t.comments.map((c) => c.startLine || t.line), ...t.pending.map((c) => c.startLine || t.line));
        if (start < t.line) for (let l = start; l <= t.line; l++) rowAt.get(slot(t.side, l))?.classList.add("cl-range");
      }
    },
  };
}
