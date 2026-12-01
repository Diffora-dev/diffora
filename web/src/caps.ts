// What the server behind the page can do. The page asks once, GET /api/capabilities,
// and turns features on from the answer; a saved page (file://) has no server and
// shows none of them. Names the page does not know are kept in `extra`, so a newer
// server (a hosted one, say) can announce features such as comments or an agent
// panel without the public page changing. The Go side is pkg/page.Capabilities.

export interface Capabilities {
  /** The Edit button: the review and the diagram. */
  edit: boolean;
  /** Give unowned files a station. */
  assign: boolean;
  /** Put the station file back after a save. */
  undo: boolean;
  /** /api/file: any file of the PR's head. */
  files: boolean;
  /** /api/graph: callers and callees of any file. */
  graph: boolean;
  /** /api/comments: read the PR's GitHub comments, write comments and reviews back. */
  comments: boolean;
  /** Features a server adds beyond these. */
  extra: Record<string, boolean>;
}

export const NONE: Capabilities = Object.freeze({ edit: false, assign: false, undo: false, files: false, graph: false, comments: false, extra: {} });

/** Reads an answer from the server; anything missing or of the wrong type is off. */
export function parseCapabilities(raw: unknown): Capabilities {
  if (!raw || typeof raw !== "object") return NONE;
  const o = raw as Record<string, unknown>;
  const on = (k: string) => o[k] === true;
  const extra: Record<string, boolean> = {};
  if (o.extra && typeof o.extra === "object") for (const [k, v] of Object.entries(o.extra as Record<string, unknown>)) if (v === true) extra[k] = true;
  return { edit: on("edit"), assign: on("assign"), undo: on("undo"), files: on("files"), graph: on("graph"), comments: on("comments"), extra };
}

let asked: Promise<Capabilities> | null = null;

/** The server's capabilities, asked once per page. Never throws: no server, or an old one, means none. */
export function capabilities(): Promise<Capabilities> {
  if (asked) return asked;
  const served = location.protocol === "http:" || location.protocol === "https:";
  asked = !served
    ? Promise.resolve(NONE)
    : fetch("/api/capabilities", { cache: "no-store" })
        .then((r) => (r.ok ? r.json() : null))
        .then(parseCapabilities)
        .catch(() => NONE);
  return asked;
}
