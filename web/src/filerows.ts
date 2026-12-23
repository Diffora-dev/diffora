// Pure logic for the file overlay: the rows of a diff or of a whole file with
// its diff merged in, how rows pair up side by side, and a file's neighbours.
// No DOM here, so it can be tested with node.

import type { FileDiff, FileEdge } from "./types.ts";

/** A row of code. `hh` is a hunk header. o and n are line numbers in the base and the head. */
export interface Row {
  k: "add" | "del" | "ctx" | "hh";
  s: string;
  o?: number;
  n?: number;
}

/** The rows of a diff: each hunk's header, then its lines. Null when the file has no diff. */
export function rowsDiff(d: FileDiff | undefined): Row[] | null {
  if (!d) return null;
  const out: Row[] = [];
  for (const h of d.hunks) {
    out.push({ k: "hh", s: h.head });
    for (const l of h.lines) out.push({ k: l.k, s: l.s, o: l.o, n: l.n });
  }
  return out;
}

/**
 * Every line of the file at the head, with the diff merged in: added lines are
 * marked, and each deleted line sits before the head line that follows it.
 * Null when the file's text is not available.
 */
export function rowsFull(text: string | undefined, d: FileDiff | undefined): Row[] | null {
  if (text === undefined) return null;
  const lines = text.split("\n");
  if (lines.length > 0 && lines[lines.length - 1] === "") lines.pop();
  const added = new Set<number>();
  const before = new Map<number, string[]>(); // head line number -> deleted lines shown before it
  for (const h of d?.hunks ?? []) {
    let pending: string[] = [];
    let last = 0;
    for (const l of h.lines) {
      if (l.k === "del") {
        pending.push(l.s);
        continue;
      }
      const n = l.n ?? 0;
      if (pending.length) {
        before.set(n, [...(before.get(n) ?? []), ...pending]);
        pending = [];
      }
      if (l.k === "add") added.add(n);
      last = n;
    }
    if (pending.length) before.set(last + 1, [...(before.get(last + 1) ?? []), ...pending]);
  }
  const out: Row[] = [];
  let o = 1;
  for (let n = 1; n <= lines.length + 1; n++) {
    for (const s of before.get(n) ?? []) out.push({ k: "del", s, o: o++ });
    if (n > lines.length) break;
    if (added.has(n)) out.push({ k: "add", s: lines[n - 1]!, n });
    else out.push({ k: "ctx", s: lines[n - 1]!, o: o++, n });
  }
  return out;
}

/** A line of the split view: hunk header, or the old side and the new side. */
export interface SplitRow {
  hh?: string;
  l?: Row;
  r?: Row;
}

/** Old on the left, new on the right: a run of deleted lines pairs with the run of added lines after it. */
export function splitRows(rows: Row[]): SplitRow[] {
  const out: SplitRow[] = [];
  let i = 0;
  while (i < rows.length) {
    const r = rows[i]!;
    if (r.k === "hh") {
      out.push({ hh: r.s });
      i++;
    } else if (r.k === "ctx") {
      out.push({ l: r, r });
      i++;
    } else {
      const dels: Row[] = [];
      const adds: Row[] = [];
      while (i < rows.length && rows[i]!.k === "del") dels.push(rows[i++]!);
      while (i < rows.length && rows[i]!.k === "add") adds.push(rows[i++]!);
      for (let j = 0; j < Math.max(dels.length, adds.length); j++) out.push({ l: dels[j], r: adds[j] });
    }
  }
  return out;
}

export interface Neighbour {
  path: string;
  call: boolean;
}

/** Files that use `path` and files it uses. Null when the graph has nothing on the file. */
export function neighbours(graph: FileEdge[] | undefined, path: string): { callers: Neighbour[]; callees: Neighbour[] } | null {
  const callers: Neighbour[] = [];
  const callees: Neighbour[] = [];
  for (const e of graph ?? []) {
    if (e.b === path) callers.push({ path: e.a, call: !!e.call });
    if (e.a === path) callees.push({ path: e.b, call: !!e.call });
  }
  return callers.length || callees.length ? { callers, callees } : null;
}

/** A short label per file: the file name, or the last two folders' worth when two share a name. */
export function base(p: string): string {
  return p.slice(p.lastIndexOf("/") + 1);
}

export function labels(paths: string[]): string[] {
  return paths.map((p) => {
    if (paths.filter((q) => base(q) === base(p)).length < 2) return base(p);
    return p.split("/").slice(-2).join("/");
  });
}
