// Pure logic: which stations are lit, which are their neighbours, what to show.
// No DOM here, so it can be tested with node.

import type { Change, EdgeData, Decision, Recommendation, Report, Review, Risk, StationData, Why } from "./types.ts";

/** The id of the pseudo-station that holds files no station owns. */
export const UNOWNED_ID = "__unowned__";

/** touched: has changed files. neighbor: one edge away from a touched station. quiet: the rest. */
export type Role = "touched" | "neighbor" | "quiet";

export interface Analysis {
  role: Map<string, Role>;
  /** Lit lines: crossed by the changed code (traced), or else any line at a touched station. */
  activeEdges: Set<number>;
  /** Lines at a touched station that are not lit: shown plainly, for context. */
  contextEdges: Set<number>;
  touched: StationData[];
}

/**
 * A touched station with more lines than this is a hub (a shared library that
 * everything uses). Its plain lines are not drawn as context, only the lit
 * ones, or every station would count as "next to a change".
 */
export const HUB_DEGREE = 8;

export function analyze(r: Report): Analysis {
  const known = new Set(r.stations.map((s) => s.id));
  const role = new Map<string, Role>();
  const touched: StationData[] = [];
  for (const s of r.stations) {
    if (s.changes.length > 0) {
      role.set(s.id, "touched");
      touched.push(s);
    } else {
      role.set(s.id, "quiet");
    }
  }
  const activeEdges = new Set<number>();
  const contextEdges = new Set<number>();
  const deg = new Map<string, number>();
  for (const e of r.edges) {
    if (e.gap) continue;
    deg.set(e.from, (deg.get(e.from) ?? 0) + 1);
    deg.set(e.to, (deg.get(e.to) ?? 0) + 1);
  }
  const plainEnd = (id: string) => role.get(id) === "touched" && (!r.traced || (deg.get(id) ?? 0) <= HUB_DEGREE);
  r.edges.forEach((e, i) => {
    if (!known.has(e.from) || !known.has(e.to)) return;
    const a = role.get(e.from);
    const b = role.get(e.to);
    const atTouched = r.traced ? e.lit || plainEnd(e.from) || plainEnd(e.to) : a === "touched" || b === "touched";
    // A lit gap (a line the file lacks) counts even when neither end has changed files.
    if (!atTouched && !(e.gap && e.lit)) return;
    if (e.gap && !e.lit) return; // missing lines are not context
    // Traced: only lines the changed code crosses are lit. The others at a
    // touched station stay plain, so the map still shows what the station connects to.
    if (r.traced && !e.lit) contextEdges.add(i);
    else activeEdges.add(i);
    if (a === "quiet") role.set(e.from, "neighbor");
    if (b === "quiet") role.set(e.to, "neighbor");
  });
  return { role, activeEdges, contextEdges, touched };
}

/** Stations to draw. In focus mode only touched stations and their neighbours. */
export function visibleStations(r: Report, a: Analysis, focus: boolean): StationData[] {
  if (!focus) return r.stations;
  return r.stations.filter((s) => a.role.get(s.id) !== "quiet");
}

/**
 * The report cut down to the changed files and the files one call or import
 * away, with only the stations that hold them. Null when it cannot be cut: no
 * file-level graph, no changes, or nothing would be left out.
 */
export function focusReport(r: Report): Report | null {
  if (!r.graph?.length) return null;
  const changed = new Set<string>([...r.stations.flatMap((s) => s.changes.map((c) => c.path)), ...r.unowned.map((c) => c.path)]);
  if (!changed.size) return null;
  const near = new Set(changed);
  for (const e of r.graph) {
    if (changed.has(e.a)) near.add(e.b);
    if (changed.has(e.b)) near.add(e.a);
  }
  const stations: StationData[] = [];
  for (const s of r.stations) {
    const unchanged = (s.unchanged ?? []).filter((p) => near.has(p) && !changed.has(p));
    if (s.changes.length || unchanged.length) stations.push({ ...s, unchanged });
  }
  if (stations.length >= r.stations.length && stations.every((s, i) => (s.unchanged?.length ?? 0) === (r.stations[i]?.unchanged?.length ?? 0))) return null;
  const ids = new Set(stations.map((s) => s.id));
  return { ...r, stations, edges: r.edges.filter((e) => ids.has(e.from) && ids.has(e.to)), unowned: r.unowned.filter((c) => near.has(c.path)), ambiguous: [], focus: true, named: true };
}

/** In a focused report: a lit line whose every reason is a new file. Before the PR those files do not exist, so the line is not drawn. */
export function onlyNewFiles(r: Report, e: EdgeData): boolean {
  if (!r.focus || !e.lit || !e.why?.length) return false;
  const added = new Set(r.stations.flatMap((s) => s.changes.filter((c) => c.status === "A").map((c) => c.path)));
  return e.why.every((w) => added.has(w.file));
}

/** Edges whose two ends are both drawn, with their index in report.edges. */
export function visibleEdges(r: Report, shown: StationData[], showMissing = false): { index: number; edge: EdgeData }[] {
  const ids = new Set(shown.map((s) => s.id));
  const out: { index: number; edge: EdgeData }[] = [];
  r.edges.forEach((edge, index) => {
    if (edge.gap && !showMissing && !edge.lit) return; // missing lines show when the PR crosses them, or on request
    if (ids.has(edge.from) && ids.has(edge.to)) out.push({ index, edge });
  });
  return out;
}

/** The line style: dashed when the code does not back it, red when it runs the other way. */
export function edgeClasses(e: EdgeData): string {
  const c: string[] = [];
  if (e.gap) c.push("gap");
  else if (e.status === "reversed") c.push("rev");
  else if (e.status === "declared") c.push("dash", "warn");
  else if (e.status && !["solid", "package"].includes(e.status)) c.push("dash");
  return c.join(" ");
}

const BACKED = new Set(["solid", "imported", "package"]);

/** Whether the PR added a connection, removed it, or left it. null when the base was not scanned or the line stands for several. */
export function connChange(e: EdgeData, known: boolean | undefined): "added" | "removed" | "same" | null {
  if (!known || e.count) return null;
  const now = e.gap ? true : BACKED.has(e.status ?? "");
  const was = e.gap ? !!e.before : BACKED.has(e.before ?? "");
  return now && !was ? "added" : was && !now ? "removed" : "same";
}

/** One line of plain words on how well the code backs a line. */
export function statusText(e: EdgeData): string {
  if (e.gap) return "In the code, but not in the station file";
  switch (e.status) {
    case "solid": return "Backed by code";
    case "package": return "Backed by an import of the service's package";
    case "imported": return "Imported but never used";
    case "declared": return "Only in a package.json: may be a leftover that needs cleanup";
    case "external": return "An outside service: calls to it cannot be seen";
    case "unproven": return "Nothing in the code backs this line";
    case "asserted": return "Marked by a person (prov: asserted)";
    case "reversed": return "The code uses it the other way round";
    default: return "";
  }
}

/** "file:line fn uses name (other:line)" for one reason a line is lit. */
export function whyText(w: Why): string {
  const at = `${w.file}:${w.line}`;
  switch (w.kind) {
    case "caller": return `${at} ${w.def ?? "code"} is used by ${w.other}:${w.otherLine}`;
    case "callee": return `${at} ${w.def ?? "code"} uses ${w.symbol} (${w.other}:${w.otherLine})`;
    case "package": return w.def ? `${at} ${w.def} uses package ${w.other}` : `${at} imports package ${w.other}`;
    case "untraced": return `${at} ${w.symbol} from ${w.other}`;
    default: return `${at} imports ${w.symbol}`;
  }
}

/** Changed files that are not tests. */
export function codeChanges(changes: Change[]): Change[] {
  return changes.filter((c) => !c.test);
}

export function counts(changes: Change[]): { A: number; M: number; D: number } {
  const c = { A: 0, M: 0, D: 0 };
  for (const ch of changes) c[ch.status]++;
  return c;
}

export function plural(n: number, word: string): string {
  return `${n} ${word}${n === 1 ? "" : "s"}`;
}

/** "5 files changed · 2 stations touched · 1 unowned · 1 hidden" */
export function summaryText(r: Report, a: Analysis): string {
  const parts = [`${plural(r.total, "file")} changed`, `${plural(a.touched.length, "station")} touched`];
  if (r.unowned.length > 0) parts.push(`${r.unowned.length} unowned`);
  if (r.ambiguous.length > 0) parts.push(`${r.ambiguous.length} ambiguous`);
  if (r.hidden > 0) parts.push(`${r.hidden} hidden`);
  return parts.join(" · ");
}

/** The branch the PR merges into: `diffora view` maps against a fetched ref, so the PR's own base name wins. */
export const baseName = (r: Report): string => r.pr?.base || r.base;

export function conflictText(r: Report): string | null {
  const c = r.conflicts;
  if (!c) return null;
  if (!c.checked) return "could not check for conflicts";
  const n = c.files?.length ?? 0;
  if (!n) return null;
  return `${plural(n, "file")} ${n === 1 ? "conflicts" : "conflict"} with ${baseName(r)} (as of ${(c.tip ?? c.base ?? "").slice(0, 7)})`;
}

export function conflictStations(r: Report): Set<string> {
  const paths = new Set((r.conflicts?.files ?? []).map((f) => f.path));
  const out = new Set<string>();
  for (const s of r.stations) if (s.changes.some((c) => paths.has(c.path))) out.add(s.id);
  if (r.unowned.some((c) => paths.has(c.path))) out.add(UNOWNED_ID);
  return out;
}

/** Connections of one station, for the side panel. */
export function connections(r: Report, id: string, withGaps = false): { dir: "out" | "in"; other: string; label?: string; edge: EdgeData }[] {
  const out: { dir: "out" | "in"; other: string; label?: string; edge: EdgeData }[] = [];
  for (const e of r.edges) {
    if (e.gap && !withGaps && !e.lit) continue;
    if (e.from === id) out.push({ dir: "out", other: e.to, label: e.label, edge: e });
    else if (e.to === id) out.push({ dir: "in", other: e.from, label: e.label, edge: e });
  }
  return out;
}

const hasText = (x: unknown, key: string): boolean => !!x && typeof (x as Record<string, unknown>)[key] === "string";

/** Parses and sanity-checks report JSON. Throws an Error with a readable message. */
export function parseReport(text: string): Report {
  let v: unknown;
  try {
    v = JSON.parse(text);
  } catch (e) {
    throw new Error(`not valid JSON (${(e as Error).message})`);
  }
  const o = v as Partial<Report> | null;
  if (!o || typeof o !== "object" || !Array.isArray(o.stations) || (o.edges != null && !Array.isArray(o.edges))) {
    throw new Error("this does not look like the output of `diffora match -json`");
  }
  const edges = [...(o.edges ?? [])];
  const missing = (o.missing ?? []).filter((g) => hasText(g, "from") && hasText(g, "to"));
  // Lines the code has and the file lacks are drawn as extra lines, tagged gap.
  for (const g of missing) {
    edges.push({
      from: g.from,
      to: g.to,
      gap: true,
      lit: !!g.lit,
      before: g.before ? "solid" : undefined,
      why: g.why,
      whyTotal: g.whyTotal,
      site: g.file ? { file: g.file, line: g.line ?? 0, total: g.total ?? 0 } : undefined,
    });
  }
  return {
    base: String(o.base ?? ""),
    head: String(o.head ?? ""),
    stations: o.stations.filter((s) => hasText(s, "id")).map((s) => ({ ...s, changes: Array.isArray(s.changes) ? s.changes.filter((c) => hasText(c, "path")) : [] })),
    edges: edges.filter((e) => hasText(e, "from") && hasText(e, "to")),
    traced: !!o.traced,
    unlisted: o.unlisted ?? [],
    untraced: o.untraced ?? [],
    unattributed: o.unattributed ?? 0,
    loose: o.loose ?? [],
    verified: !!o.verified,
    missing,
    covers: (o.covers ?? []).filter((c) => hasText(c, "file") && hasText(c, "def")),
    diffs: o.diffs ?? {},
    conflicts: o.conflicts,
    lines: o.lines ?? {},
    graph: o.graph,
    stories: Array.isArray(o.stories) ? o.stories.filter((s) => s && Array.isArray(s.files)) : undefined,
    review: cleanReview(o.review),
    beforeKnown: !!o.beforeKnown,
    focus: o.focus === true ? true : undefined,
    pr: o.pr && typeof o.pr === "object" && typeof (o.pr as { number?: unknown }).number === "number" ? (o.pr as Report["pr"]) : undefined,
    tour: o.tour && typeof o.tour === "object" ? { file: typeof (o.tour as { file?: unknown }).file === "string" ? (o.tour as { file: string }).file : undefined, ...((o.tour as { edited?: unknown }).edited === true ? { edited: true } : {}) } : undefined,
    files: o.files,
    unowned: o.unowned ?? [],
    ambiguous: o.ambiguous ?? [],
    hidden: o.hidden ?? 0,
    hiddenFiles: o.hiddenFiles ?? [],
    total: o.total ?? 0,
  };
}

/** "added" when every changed file in the station is new, otherwise "modified". */
export function changeKind(st: StationData): "added" | "modified" | null {
  if (st.changes.length === 0) return null;
  return st.changes.every((c) => c.status === "A") ? "added" : "modified";
}

/** Number of edges at a station: three or more makes it an interchange. */
export function degree(r: Report, id: string): number {
  return r.edges.filter((e) => e.from === id || e.to === id).length;
}

export function breakdown(changes: Change[]): string {
  const c = counts(changes);
  return [c.A && `${c.A} added`, c.M && `${c.M} modified`, c.D && `${c.D} deleted`].filter(Boolean).join(", ");
}

/** One step of the walk through the PR, shown as a stop in the left panel. */
export interface Stop {
  kind: "overview" | "lines" | "tests" | "station" | "story" | "attention";
  title: string;
  tag: string;
  text: string;
  id?: string; // station id for kind "station"
  files?: string[]; // changed files a "story" covers
  stations?: string[]; // stations those files sit in
}

/**
 * The review route: an overview, then each touched station in `order`, then,
 * if any, the files nobody owns. `order` lists touched station ids, normally
 * left to right on the map.
 */
export function buildStops(r: Report, a: Analysis, order: string[]): Stop[] {
  const byId = new Map(r.stations.map((s) => [s.id, s]));
  const name = (id: string) => byId.get(id)?.name ?? id;
  const stops: Stop[] = [];
  const touched = a.touched.length;
  stops.push({
    kind: "overview",
    title: "Where this change lives",
    tag: "Network",
    text:
      touched === 0
        ? "No station owns a changed file."
        : `${plural(r.total, "file")} changed across ${plural(touched, "station")}. The pins show where the PR touches the system, and outlined stations sit next to a change. Step through the stops, or click any station.`,
  });
  if (r.stories?.length) {
    stops[0]!.text = `${plural(r.total, "file")} changed across ${plural(touched, "station")}. The steps below group the change by what it does, in the order to read it. Each one lights up its files on the map; click a station or a file to look closer.`;
    for (const sy of r.stories) {
      stops.push({ kind: "story", title: sy.title, tag: plural(sy.files.length, "file"), text: sy.why, files: sy.files, stations: sy.stations });
    }
  }
  const fullEdges = (r.full ?? r).edges;
  const lit = fullEdges.filter((e) => e.lit && !e.gap);
  const gapsLit = fullEdges.filter((e) => e.lit && e.gap);
  if (r.traced && (lit.length > 0 || gapsLit.length > 0 || (r.untraced?.length ?? 0) > 0 || (r.loose?.length ?? 0) > 0)) {
    stops.push({
      kind: "lines",
      title: "Lines this change crosses",
      tag: plural(lit.length + gapsLit.length, "line"),
      text:
        lit.length + gapsLit.length === 0
          ? "No line between stations is crossed by the changed code."
          : `Changed code crosses ${plural(lit.length, "line")} on the map${gapsLit.length ? `, and ${plural(gapsLit.length, "more")} that the station file does not list` : ""}. Only these are lit.`,
    });
  }
  const covers = r.covers ?? [];
  if (covers.length > 0) {
    const bare = covers.filter((c) => !(c.tests?.length));
    stops.push({
      kind: "tests",
      title: "Changed logic and tests",
      tag: bare.length === 0 ? "all referenced" : `${bare.length} without a test`,
      text: `${plural(covers.length - bare.length, "changed function")} of ${covers.length} ${covers.length - bare.length === 1 ? "is" : "are"} referenced by a test. This counts tests that call or mention the function, or a function in the same file that calls it; a test that reaches it any other way is not counted.`,
    });
  }
  if (!r.stories?.length) {
    const ids = order.filter((id) => byId.has(id));
    for (const s of a.touched) if (!ids.includes(s.id)) ids.push(s.id);
    for (const id of ids) {
      const st = byId.get(id)!;
      const next = connections(r, id).filter((c) => byId.has(c.other)).map((c) => name(c.other));
      const uniq = [...new Set(next)];
      const links = uniq.length === 0 ? "" : ` Connects to ${uniq.slice(0, 4).join(", ")}${uniq.length > 4 ? ` and ${uniq.length - 4} more` : ""}.`;
      stops.push({
        kind: "station",
        id,
        title: st.name,
        tag: plural(codeChanges(st.changes).length || st.changes.length, "file"),
        text: `${breakdown(codeChanges(st.changes).length ? codeChanges(st.changes) : st.changes)}${codeChanges(st.changes).length && codeChanges(st.changes).length < st.changes.length ? `, plus ${plural(st.changes.length - codeChanges(st.changes).length, "test file")}` : ""}.${links}`,
      });
    }
  }
  if (r.unowned.length > 0 || r.ambiguous.length > 0) {
    const n = r.unowned.length + r.ambiguous.length;
    stops.push({
      kind: "attention",
      title: "Files no station owns",
      tag: "Needs attention",
      text: `${plural(n, "changed file")} ${n === 1 ? "matches" : "match"} no single station, so the map cannot place ${n === 1 ? "it" : "them"}. Add ${n === 1 ? "it" : "them"} to a station in .diffora/stations.yaml, or to hide.`,
    });
  }
  return stops;
}

// ---- groups ----

/** The groups in the report, in order of first appearance. */
export function groupsOf(r: Report): string[] {
  const out: string[] = [];
  for (const s of r.stations) if (s.group && !out.includes(s.group)) out.push(s.group);
  return out;
}

export const GROUP_PREFIX = "g:";

/**
 * The report as drawn when some groups are collapsed: each collapsed group is
 * one station holding its members' changed files, and the lines between its
 * members and another station become one line. Lines inside a collapsed group
 * disappear. Everything downstream (roles, layout, route) then works on this
 * report as if it were the real one; `full` keeps the original for the details.
 */
export function deriveReport(r: Report, expanded: Set<string> | "all"): Report {
  const isOpen = (g: string) => expanded === "all" || expanded.has(g);
  const groups = groupsOf(r).filter((g) => !isOpen(g));
  if (groups.length === 0) return r;
  const nodeOf = new Map<string, string>(); // member id -> group node id
  const stations: StationData[] = [];
  const made = new Set<string>();
  for (const s of r.stations) {
    if (!s.group || isOpen(s.group)) {
      stations.push(s);
      continue;
    }
    nodeOf.set(s.id, GROUP_PREFIX + s.group);
    if (made.has(s.group)) continue;
    made.add(s.group);
    const members = r.stations.filter((x) => x.group === s.group);
    stations.push({
      id: GROUP_PREFIX + s.group,
      name: `${s.group} (${members.length})`,
      group: s.group,
      outside: members.every((m) => m.outside),
      changes: members.flatMap((m) => m.changes),
      unchanged: members.flatMap((m) => m.unchanged ?? []),
      collapsed: true,
      members: members.map((m) => m.id),
    });
  }
  const rank = (e: EdgeData): number => (e.status === "reversed" ? 0 : e.gap ? 4 : e.status === "solid" || e.status === "package" ? 1 : 2);
  const merged = new Map<string, EdgeData[]>();
  const order: string[] = [];
  for (const e of r.edges) {
    const from = nodeOf.get(e.from) ?? e.from;
    const to = nodeOf.get(e.to) ?? e.to;
    if (from === to) continue;
    const key = `${from}\u0000${to}`;
    if (!merged.has(key)) { merged.set(key, []); order.push(key); }
    merged.get(key)!.push(e);
  }
  const edges: EdgeData[] = order.map((key) => {
    const [from, to] = key.split("\u0000") as [string, string];
    const es = merged.get(key)!;
    if (es.length === 1 && !nodeOf.has(es[0]!.from) && !nodeOf.has(es[0]!.to)) return es[0]!;
    const lit = es.filter((e) => e.lit);
    const best = [...es].sort((a, b) => rank(a) - rank(b))[0]!;
    const why = lit.flatMap((e) => e.why ?? []).slice(0, 5);
    return {
      from,
      to,
      label: es.length > 1 ? `${es.length} lines` : es[0]!.label,
      count: es.length,
      lit: lit.length > 0,
      why,
      whyTotal: lit.reduce((n, e) => n + (e.whyTotal ?? e.why?.length ?? 0), 0),
      status: best.status,
      gap: es.every((e) => e.gap),
    };
  });
  return { ...r, stations, edges, full: r.full ?? r };
}

/** Keeps what the page can draw: strings, a known verdict, risks with a path. */
export function cleanReview(x: unknown): Review | undefined {
  if (!x || typeof x !== "object") return undefined;
  const o = x as Record<string, unknown>;
  const str = (v: unknown) => (typeof v === "string" ? v.trim() : "");
  const risks: Risk[] = [];
  for (const g of Array.isArray(o.risks) ? o.risks : []) {
    const r = (g ?? {}) as Record<string, unknown>;
    if (!str(r.title) || !str(r.path)) continue;
    risks.push({ title: str(r.title), text: str(r.text), at: str(r.at) || str(r.path), path: str(r.path), name: str(r.name) || undefined, line: typeof r.line === "number" ? r.line : undefined, source: str(r.source) });
  }
  const decisions: Decision[] = [];
  for (const g of Array.isArray(o.decisions) ? o.decisions : []) {
    const r = (g ?? {}) as Record<string, unknown>;
    if (!str(r.question) || !str(r.path)) continue;
    decisions.push({ question: str(r.question), context: str(r.context), at: str(r.at) || str(r.path), path: str(r.path), name: str(r.name) || undefined, line: typeof r.line === "number" ? r.line : undefined, source: str(r.source) });
  }
  const keyChanges = (Array.isArray(o.keyChanges) ? o.keyChanges : []).map(str).filter(Boolean);
  const rec = (o.recommendation ?? {}) as Record<string, unknown>;
  const v = str(rec.verdict);
  const recommendation = (v === "approve" || v === "discuss" || v === "changes") && str(rec.reason) ? { verdict: v as Recommendation["verdict"], reason: str(rec.reason), source: str(rec.source) } : undefined;
  const summary = str(o.summary) || undefined;
  if (!summary && !risks.length && !decisions.length && !keyChanges.length && !recommendation) return undefined;
  return { summary, keyChanges, decisions, risks, recommendation, by: str(o.by) || undefined };
}
