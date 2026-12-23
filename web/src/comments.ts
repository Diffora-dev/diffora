// Comments on the PR, kept in step with GitHub. The server behind the page (`diffora serve`
// or `diffora view -edit`) reads and writes them as the signed-in gh user; this file is the
// page's side: the shapes, the pure helpers, and a small store the views share.
//
// PR-level comments are posted at once. Comments on lines are drafted here (kept in
// localStorage, so a reload does not lose them) and sent together with the verdict, the way
// GitHub's own pending review works.

/** A comment as the server sends it. Inline ones have a path and line. */
export interface Comment {
  id: number;
  author: string;
  body: string;
  createdAt: string;
  mine?: boolean;
  path?: string;
  line?: number;
  /** First line of a comment on several lines: startLine..line. */
  startLine?: number;
  side?: "LEFT" | "RIGHT";
  inReplyTo?: number;
}

/** A comment on a line that has not reached GitHub yet. */
export interface Pending {
  id: string;
  path: string;
  line: number;
  /** Set when the comment covers startLine..line. */
  startLine?: number;
  side: "LEFT" | "RIGHT";
  body: string;
}

export type Verdict = "approve" | "changes" | "comment";

export interface Where { owner: string; repo: string; number: string }

export interface CommentsState {
  loaded: boolean;
  error: string;
  viewer: string;
  pr: Comment[];
  inline: Comment[];
  pending: Pending[];
  busy: boolean;
}

// ---- pure helpers

/** "just now", "5m ago", "3h ago", "2d ago", then the date. */
export function timeAgo(iso: string, now: number = Date.now()): string {
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "";
  const s = Math.max(0, Math.round((now - t) / 1000));
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  if (s < 86400 * 30) return `${Math.floor(s / 86400)}d ago`;
  return new Date(t).toISOString().slice(0, 10);
}

/** Two letters for an avatar: "Ananya Joshi" is AJ, "octocat" is OC. */
export function initials(name: string): string {
  const parts = name.split(/[\s._-]+/).filter(Boolean);
  const letters = parts.length >= 2 ? parts[0]![0]! + parts[1]![0]! : (parts[0] ?? "?").slice(0, 2);
  return letters.toUpperCase();
}

const AVATARS = ["#5b5bd6", "#e64d3c", "#1ab366", "#3c62e7", "#f28c1a"];
/** The same person always gets the same colour. */
export function avatarColor(name: string): string {
  let n = 0;
  for (const ch of name) n = (n * 31 + ch.charCodeAt(0)) >>> 0;
  return AVATARS[n % AVATARS.length]!;
}

/** "Line 5" or "Lines 5\u201312". */
export const rangeText = (start: number | undefined, line: number): string => (start && start < line ? `Lines ${start}\u2013${line}` : `Line ${line}`);

export const sideOf = (kind: "add" | "del" | "ctx"): "LEFT" | "RIGHT" => (kind === "del" ? "LEFT" : "RIGHT");
export const slot = (side: string, line: number): string => `${side === "LEFT" ? "L" : "R"}${line}`;

export interface Thread {
  path: string;
  line: number;
  side: "LEFT" | "RIGHT";
  /** Only for a thread opened to write a new comment on several lines. */
  startLine?: number;
  comments: Comment[];
  pending: Pending[];
}

/** Inline comments of one file, grouped by the line they sit on. Replies join their first comment's thread. */
export function threadsFor(path: string, inline: Comment[], pending: Pending[]): Map<string, Thread> {
  const byId = new Map<number, Comment>();
  for (const c of inline) byId.set(c.id, c);
  const rootOf = (c: Comment): Comment => {
    let cur = c;
    for (let i = 0; cur.inReplyTo && byId.has(cur.inReplyTo) && i < 50; i++) cur = byId.get(cur.inReplyTo)!;
    return cur;
  };
  const out = new Map<string, Thread>();
  const at = (side: "LEFT" | "RIGHT", line: number): Thread => {
    const k = slot(side, line);
    let t = out.get(k);
    if (!t) out.set(k, (t = { path, line, side, comments: [], pending: [] }));
    return t;
  };
  for (const c of [...inline].sort((a, b) => Date.parse(a.createdAt) - Date.parse(b.createdAt))) {
    if (c.path !== path) continue;
    const root = rootOf(c);
    if (!root.line) continue;
    at(root.side === "LEFT" ? "LEFT" : "RIGHT", root.line).comments.push(c);
  }
  for (const p of pending) if (p.path === path) at(p.side, p.line).pending.push(p);
  return out;
}

/** How many inline comments (sent or pending) sit on this file. */
export const countFor = (path: string, inline: Comment[], pending: Pending[]): number =>
  inline.filter((c) => c.path === path).length + pending.filter((p) => p.path === path).length;

// ---- store

export interface Store {
  readonly state: CommentsState;
  where: Where;
  subscribe(fn: () => void): () => void;
  refresh(): Promise<void>;
  postPR(body: string): Promise<void>;
  /** Post one comment on code to GitHub now, or a reply in a thread (`inReplyTo`). Drafts are left as they are. */
  postLine(c: Omit<Pending, "id"> & { inReplyTo?: number }): Promise<void>;
  addPending(p: Omit<Pending, "id">): void;
  removePending(id: string): void;
  submitReview(verdict: Verdict, body: string): Promise<void>;
}

type StorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

function localStore(): StorageLike | undefined {
  try {
    return typeof localStorage === "undefined" ? undefined : localStorage;
  } catch {
    return undefined; // storage blocked
  }
}

export function createStore(where: Where, fetchFn: typeof fetch = (...a) => fetch(...a), storage: StorageLike | undefined = localStore()): Store {
  const base = `/api/comments/${where.owner}/${where.repo}/${where.number}`;
  const key = `diffora-pending:${where.owner}/${where.repo}#${where.number}`;
  const listeners = new Set<() => void>();
  const state: CommentsState = { loaded: false, error: "", viewer: "", pr: [], inline: [], pending: [], busy: false };
  try {
    const saved = JSON.parse(storage?.getItem(key) ?? "[]");
    if (Array.isArray(saved)) state.pending = saved.filter((p) => p && typeof p.path === "string" && typeof p.body === "string" && p.line > 0);
  } catch { /* a damaged draft is not worth failing for */ }
  const emit = (): void => listeners.forEach((f) => f());
  const keep = (): void => {
    try {
      if (state.pending.length) storage?.setItem(key, JSON.stringify(state.pending));
      else storage?.removeItem(key);
    } catch { /* storage full or blocked: drafts live until reload */ }
  };
  const take = (j: { viewer?: string; pr?: Comment[]; inline?: Comment[] }): void => {
    state.viewer = j.viewer ?? state.viewer;
    state.pr = j.pr ?? [];
    state.inline = j.inline ?? [];
    state.loaded = true;
    state.error = "";
  };
  async function call(path: string, init?: RequestInit): Promise<void> {
    state.busy = true;
    emit();
    try {
      const r = await fetchFn(base + path, { cache: "no-store", ...init });
      const j = (await r.json().catch(() => ({}))) as { error?: string };
      if (!r.ok) throw new Error(j.error || `GitHub did not accept that (${r.status})`);
      take(j as never);
    } finally {
      state.busy = false;
      emit();
    }
  }
  const post = (path: string, body: unknown): Promise<void> =>
    call(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  let seq = 0;
  return {
    state,
    where,
    subscribe(fn) { listeners.add(fn); return () => listeners.delete(fn); },
    async refresh() {
      try { await call(""); } catch (e) { state.error = (e as Error).message || "Could not reach GitHub for the comments."; state.loaded = true; emit(); }
    },
    postPR: (body) => post("/pr", { body }),
    postLine: ({ inReplyTo, ...c }) => post("/line", inReplyTo ? { inReplyTo, body: c.body } : c),
    addPending(p) {
      state.pending = [...state.pending, { ...p, id: `p${Date.now().toString(36)}${seq++}` }];
      keep();
      emit();
    },
    removePending(id) {
      state.pending = state.pending.filter((p) => p.id !== id);
      keep();
      emit();
    },
    async submitReview(verdict, body) {
      const sent = state.pending;
      await post("/review", { event: verdict, body, comments: sent.map(({ path, line, startLine, side, body }) => ({ path, line, side, body, ...(startLine && startLine < line ? { start_line: startLine } : {}) })) });
      state.pending = state.pending.filter((p) => !sent.includes(p));
      keep();
      emit();
    },
  };
}
