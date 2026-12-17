import test from "node:test";
import assert from "node:assert/strict";
import { analyze, deriveReport, focusReport, onlyNewFiles, groupsOf, codeChanges, edgeClasses, statusText, whyText, breakdown, buildStops, changeKind, counts, connections, degree, parseReport, summaryText, untested, visibleEdges, visibleStations } from "../src/model.ts";
import type { Report } from "../src/types.ts";

const st = (id: string, files: string[] = [], outside = false) => ({
  id,
  name: id.toUpperCase(),
  outside,
  changes: files.map((p) => ({ path: p, status: "M" as const })),
});

// a -> b -> c -> d,  e -> b,  f alone, x outside
const report: Report = {
  base: "main",
  head: "HEAD",
  stations: [st("a"), st("b", ["b/1.go", "b/2.go"]), st("c"), st("d"), st("e"), st("f"), st("x", [], true)],
  edges: [
    { from: "a", to: "b", label: "calls" },
    { from: "b", to: "c" },
    { from: "c", to: "d" },
    { from: "e", to: "b" },
    { from: "c", to: "x" },
    { from: "ghost", to: "b" }, // unknown station: ignored
  ],
  unowned: [{ path: "tools/x.sh", status: "A" }],
  ambiguous: [],
  hidden: 3,
  total: 6,
};

test("touched, neighbour and quiet roles", () => {
  const a = analyze(report);
  assert.deepEqual(
    Object.fromEntries(a.role),
    { a: "neighbor", b: "touched", c: "neighbor", d: "quiet", e: "neighbor", f: "quiet", x: "quiet" },
  );
  assert.deepEqual(a.touched.map((s) => s.id), ["b"]);
});

test("active edges are those with a touched end; unknown stations are skipped", () => {
  const a = analyze(report);
  assert.deepEqual([...a.activeEdges].sort(), [0, 1, 3]);
});

test("focus mode keeps touched and neighbours only", () => {
  const a = analyze(report);
  assert.equal(visibleStations(report, a, false).length, 7);
  const shown = visibleStations(report, a, true);
  assert.deepEqual(shown.map((s) => s.id), ["a", "b", "c", "e"]);
  assert.deepEqual(visibleEdges(report, shown).map((e) => e.index), [0, 1, 3]);
});

test("nothing touched lights nothing", () => {
  const r = { ...report, stations: report.stations.map((s) => ({ ...s, changes: [] })) };
  const a = analyze(r);
  assert.ok([...a.role.values()].every((v) => v === "quiet"));
  assert.equal(a.activeEdges.size, 0);
  assert.equal(visibleStations(r, a, true).length, 0);
});

test("summary text", () => {
  assert.equal(summaryText(report, analyze(report)), "6 files changed · 1 station touched · 1 unowned · 3 hidden");
  const one = { ...report, total: 1, unowned: [], hidden: 0 };
  assert.equal(summaryText(one, analyze(one)), "1 file changed · 1 station touched");
});

test("counts and connections", () => {
  assert.deepEqual(counts([{ path: "a", status: "A" }, { path: "b", status: "D" }, { path: "c", status: "A" }]), { A: 2, M: 0, D: 1 });
  assert.deepEqual(connections(report, "b").map(({ dir, other, label }) => ({ dir, other, label })), [
    { dir: "in", other: "a", label: "calls" },
    { dir: "out", other: "c", label: undefined },
    { dir: "in", other: "e", label: undefined },
    { dir: "in", other: "ghost", label: undefined },
  ]);
});

test("parseReport accepts match output and rejects other things", () => {
  const ok = parseReport(JSON.stringify({ stations: [{ id: "a", name: "A", outside: false, changes: null }], edges: [] }));
  assert.equal(ok.stations[0]!.changes.length, 0);
  assert.equal(ok.total, 0);
  assert.throws(() => parseReport("{nope"), /not valid JSON/);
  assert.throws(() => parseReport('{"hello": 1}'), /diffora match/);
  assert.throws(() => parseReport("null"), /diffora match/);
});

test("parseReport drops a story without files", () => {
  const r = parseReport(JSON.stringify({
    stations: [],
    stories: [
      { title: "One", why: "", files: ["a"] },
      { title: "Bad", why: "" },
      null,
      { title: "Two", why: "", files: ["b"] },
    ],
  }));
  assert.deepEqual(r.stories!.map((s) => s.title), ["One", "Two"]);
});

test("parseReport drops bad stations", () => {
  const r = parseReport(JSON.stringify({ stations: [null, { name: "no id" }, { id: 7 }, { id: "a", name: "A" }, { id: "b", name: "B" }] }));
  assert.deepEqual(r.stations.map((s) => s.id), ["a", "b"]);
});

test("parseReport drops bad changes, edges and covers", () => {
  const r = parseReport(JSON.stringify({
    stations: [{ id: "a", name: "A", changes: [null, { status: "M" }, { path: "a/x", status: "M" }] }],
    edges: [null, { from: "a" }, { from: "a", to: 3 }, { from: "a", to: "b" }],
    missing: [null, { from: "b" }, { from: "b", to: "a" }],
    covers: [null, { file: "a/x" }, { def: "f" }, { file: "a/x", def: "f", line: 1 }],
  }));
  assert.deepEqual(r.stations[0]!.changes.map((c) => c.path), ["a/x"]);
  assert.deepEqual(r.edges.map((e) => `${e.from}>${e.to}`), ["a>b", "b>a"]);
  assert.deepEqual(r.covers!.map((c) => c.def), ["f"]);
});

test("change kind, degree and breakdown", () => {
  const added = { ...st("n"), changes: [{ path: "n/a", status: "A" as const }] };
  assert.equal(changeKind(added), "added");
  assert.equal(changeKind(report.stations[1]!), "modified");
  assert.equal(changeKind(report.stations[0]!), null);
  assert.equal(degree(report, "b"), 4);
  assert.equal(breakdown([{ path: "a", status: "A" }, { path: "b", status: "M" }, { path: "c", status: "M" }]), "1 added, 2 modified");
});

test("with stories the route is overview, the stories in the LLM's order, then attention; no station stops", () => {
  const r: Report = {
    ...report,
    stations: report.stations.map((s) => (s.id === "e" ? { ...s, changes: [{ path: "e/x", status: "D" as const }] } : s)),
    stories: [
      { title: "Second thing", why: "Why two.", files: ["e/x"], stations: ["e"] },
      { title: "First thing", why: "Why one.", files: ["b/1", "b/2"], stations: ["b"] },
    ],
  };
  const stops = buildStops(r, analyze(r), ["e", "b"]);
  assert.deepEqual(stops.map((x) => x.kind), ["overview", "story", "story", "attention"]); // stories come right after the overview, ahead of the lines and tests stops
  assert.deepEqual(stops.filter((x) => x.kind === "story").map((x) => x.title), ["Second thing", "First thing"]);
  assert.equal(stops[1]!.tag, "1 file");
  assert.equal(stops[2]!.tag, "2 files");
  assert.deepEqual(stops[2]!.files, ["b/1", "b/2"]);
  assert.deepEqual(stops[2]!.stations, ["b"]);
  assert.match(stops[0]!.text, /group the change by what it does/);
  // empty or missing stories fall back to station stops
  assert.ok(buildStops({ ...r, stories: [] }, analyze(r), ["e"]).some((x) => x.kind === "station"));
});

test("parseReport keeps stories and ignores a bad value", () => {
  const raw = JSON.stringify({ base: "a", head: "b", stations: [], edges: [], unowned: [], ambiguous: [], stories: [{ title: "t", why: "w", files: ["f"] }] });
  assert.equal(parseReport(raw).stories?.[0]?.title, "t");
  assert.equal(parseReport(JSON.stringify({ stations: [], edges: [], unowned: [], ambiguous: [], stories: "no" })).stories, undefined);
});

test("review route: overview, touched stations in order, then attention", () => {
  const r: Report = { ...report, stations: report.stations.map((s) => (s.id === "e" ? { ...s, changes: [{ path: "e/x", status: "D" as const }] } : s)) };
  const a = analyze(r);
  const stops = buildStops(r, a, ["e", "b"]);
  assert.deepEqual(stops.map((x) => x.kind), ["overview", "station", "station", "attention"]);
  assert.deepEqual(stops.filter((x) => x.id).map((x) => x.id), ["e", "b"]);
  assert.match(stops[0]!.text, /7 files|6 files/);
  assert.equal(stops[2]!.tag, "2 files");
  assert.match(stops[2]!.text, /2 modified\. Connects to A, C, E\./);
  assert.equal(stops[3]!.tag, "Needs attention");
  // a touched station missing from `order` is still included
  assert.deepEqual(buildStops(r, a, ["b"]).filter((x) => x.id).map((x) => x.id), ["b", "e"]);
  // no changes: overview only
  const none = { ...report, stations: report.stations.map((s) => ({ ...s, changes: [] })), unowned: [] };
  const only = buildStops(none, analyze(none), []);
  assert.equal(only.length, 1);
  assert.match(only[0]!.text, /No station owns/);
});

test("parseReport accepts a report with no edges (null or missing)", () => {
  for (const edges of ['"edges":null,', ""]) {
    const r = parseReport(`{"base":"a","head":"b",${edges}"stations":[{"id":"x","name":"X","outside":false,"changes":[]}]}`);
    assert.deepEqual(r.edges, []);
  }
});

// ---- traced reports ----

const traced = (): Report => ({
  ...report,
  traced: true,
  verified: true,
  edges: [
    { from: "a", to: "b", lit: true, status: "solid", why: [{ kind: "caller", def: "f", file: "b/1.go", line: 3, other: "a/x.go", otherLine: 9 }] },
    { from: "b", to: "c", lit: false, status: "declared" },
    { from: "c", to: "d", lit: false },
    { from: "e", to: "b", lit: false },
  ],
});

test("traced: only lines the changed code crosses are lit; other lines at a touched station stay as context", () => {
  const a = analyze(traced());
  assert.deepEqual([...a.activeEdges], [0]);
  assert.deepEqual([...a.contextEdges].sort(), [1, 3]); // b-c and e-b touch b but are not crossed
  assert.equal(a.role.get("a"), "neighbor");
  assert.equal(a.role.get("c"), "neighbor");
  assert.equal(a.role.get("e"), "neighbor");
  assert.equal(a.role.get("d"), "quiet"); // c-d touches no changed station
});

test("missing lines become gap edges, shown only when lit or asked for", () => {
  const r = parseReport(JSON.stringify({
    ...traced(),
    missing: [{ from: "a", to: "d", lit: false }, { from: "b", to: "d", lit: true, why: [{ kind: "callee", file: "b/1.go", line: 1 }] }],
  }));
  assert.equal(r.edges.filter((e) => e.gap).length, 2);
  const a = analyze(r);
  assert.deepEqual([...a.activeEdges].sort(), [0, 5]); // the lit gap is active, the other is not
  const all = visibleStations(r, a, false);
  assert.deepEqual(visibleEdges(r, all, false).map((e) => e.index), [0, 1, 2, 3, 5]);
  assert.deepEqual(visibleEdges(r, all, true).map((e) => e.index), [0, 1, 2, 3, 4, 5]);
  assert.equal(connections(r, "a").some((c) => c.other === "d"), false);
  assert.equal(connections(r, "a", true).some((c) => c.other === "d"), true);
});

test("line styles and words", () => {
  assert.equal(edgeClasses({ from: "a", to: "b", status: "solid" }), "");
  assert.equal(edgeClasses({ from: "a", to: "b", status: "package" }), "");
  assert.equal(edgeClasses({ from: "a", to: "b", status: "imported" }), "dash");
  assert.equal(edgeClasses({ from: "a", to: "b", status: "declared" }), "dash warn");
  assert.equal(edgeClasses({ from: "a", to: "b", status: "reversed" }), "rev");
  assert.equal(edgeClasses({ from: "a", to: "b", gap: true }), "gap");
  assert.match(statusText({ from: "a", to: "b", status: "declared" }), /leftover/);
  assert.equal(whyText({ kind: "callee", def: "f", file: "x.ts", line: 3, symbol: "g", other: "y.ts", otherLine: 7 }), "x.ts:3 f uses g (y.ts:7)");
});

test("the route has a lines stop only for traced reports", () => {
  const a1 = analyze(report);
  assert.equal(buildStops(report, a1, ["b"]).some((s) => s.kind === "lines"), false);
  const t = traced();
  const stops = buildStops(t, analyze(t), ["b"]);
  assert.equal(stops[1]!.kind, "lines");
  assert.match(stops[1]!.text, /1 line/);
});

test("test files are counted apart from code, and the route gets a tests stop", () => {
  assert.equal(codeChanges([{ path: "a.ts", status: "M" }, { path: "a.test.ts", status: "A", test: true }]).length, 1);
  const t: Report = { ...traced(), covers: [{ file: "b/1.go", def: "f", line: 3, tests: ["b/1_test.go"] }, { file: "b/2.go", def: "g", line: 8 }] };
  const stop = buildStops(t, analyze(t), ["b"]).find((s) => s.kind === "tests")!;
  assert.equal(stop.tag, "1 without a test");
  assert.match(stop.text, /1 changed function of 2 is referenced/);
});

test("a changed function is untested when no test names it, whatever via holds", () => {
  const named = { file: "b/1.go", def: "f", line: 3, tests: ["b/1_test.go"] };
  const bare = { file: "b/2.go", def: "g", line: 8 };
  const viaOnly = { file: "b/2.go", def: "h", line: 20, tests: [], via: ["f"] };
  assert.equal(untested(named), false);
  assert.equal(untested(bare), true);
  assert.equal(untested(viaOnly), true);
  const t: Report = { ...traced(), covers: [named, bare, viaOnly] };
  assert.equal(buildStops(t, analyze(t), ["b"]).find((s) => s.kind === "tests")!.tag, "2 without a test");
});

test("a hub station's plain lines are not context, but its lit lines still are", () => {
  const stations = [st("hub", ["hub/x.ts"]), st("lone"), ...Array.from({ length: 10 }, (_, i) => st(`s${i}`))];
  const edges = [
    ...Array.from({ length: 10 }, (_, i) => ({ from: `s${i}`, to: "hub", lit: i === 0 })),
    { from: "lone", to: "s9", lit: false },
  ];
  const r: Report = { ...report, traced: true, stations, edges };
  const a = analyze(r);
  assert.deepEqual([...a.activeEdges], [0]);
  assert.equal(a.contextEdges.size, 0);
  assert.equal(a.role.get("s0"), "neighbor");
  assert.equal(a.role.get("s1"), "quiet");
});

// ---- groups ----

const grouped = (): Report => ({
  base: "m", head: "h", hidden: 0, total: 3, unowned: [], ambiguous: [],
  stations: [
    { ...st("a", ["a/1.ts"]), group: "Apps" },
    { ...st("b"), group: "Apps" },
    { ...st("c", ["c/1.ts"]), group: "Core" },
    { ...st("d"), group: "Core" },
    st("x", [], true),
  ],
  edges: [
    { from: "a", to: "b", status: "solid" },        // inside Apps
    { from: "a", to: "c", status: "solid", lit: true, why: [{ kind: "callee", file: "a/1.ts", line: 1 }], whyTotal: 1 },
    { from: "b", to: "c", status: "declared" },
    { from: "b", to: "d", status: "reversed" },
    { from: "d", to: "x", status: "external" },
  ],
  traced: true,
});

test("groups are listed in order of first appearance", () => {
  assert.deepEqual(groupsOf(grouped()), ["Apps", "Core"]);
});

test("collapsing a group makes one station, merges its lines and drops lines inside it", () => {
  const d = deriveReport(grouped(), new Set(["Core"])); // Apps collapsed, Core open
  assert.deepEqual(d.stations.map((s) => s.id), ["g:Apps", "c", "d", "x"]);
  const apps = d.stations[0]!;
  assert.equal(apps.collapsed, true);
  assert.deepEqual(apps.members, ["a", "b"]);
  assert.equal(apps.changes.length, 1);
  assert.equal(d.edges.some((e) => e.from === "g:Apps" && e.to === "g:Apps"), false);
  const toC = d.edges.find((e) => e.from === "g:Apps" && e.to === "c")!;
  assert.equal(toC.count, 2);
  assert.equal(toC.label, "2 lines");
  assert.equal(toC.lit, true);
  assert.equal(toC.status, "solid"); // best of solid and declared
  assert.equal(d.edges.find((e) => e.from === "g:Apps" && e.to === "d")!.status, "reversed");
  assert.ok(d.full && d.full.edges.length === 5);
});

test("a line between two open groups' stations is kept as it was", () => {
  const r = grouped();
  const d = deriveReport(r, new Set(["Apps"])); // Core collapsed
  assert.equal(d.edges.find((e) => e.from === "a" && e.to === "b")!.status, "solid");
  const toCore = d.edges.find((e) => e.from === "a" && e.to === "g:Core")!;
  assert.equal(toCore.count, 1); // only a -> c; b -> c belongs to the other pair
  assert.equal(d.edges.find((e) => e.from === "b" && e.to === "g:Core")!.count, 2); // b -> c and b -> d
  assert.equal(d.edges.find((e) => e.from === "g:Core" && e.to === "x")!.status, "external");
});

test("expanding everything returns the same report", () => {
  const r = grouped();
  assert.equal(deriveReport(r, "all"), r);
  assert.equal(deriveReport(r, new Set(["Apps", "Core"])), r);
});

test("the lines stop counts lit lines of the full report even when groups are collapsed", () => {
  const d = deriveReport(grouped(), new Set()); // everything collapsed
  const a = analyze(d);
  const stops = buildStops(d, a, a.touched.map((t) => t.id));
  assert.match(stops.find((s) => s.kind === "lines")!.text, /1 line/);
});

test("parseReport keeps the diff text and the method coverage for the page", () => {
  const r = parseReport(JSON.stringify({
    stations: [{ id: "a", name: "A", outside: false, changes: [{ path: "a/x.ts", status: "M" }], unchanged: ["a/y.ts"] }],
    edges: [],
    covers: [{ file: "a/x.ts", def: "f", line: 3 }],
    diffs: { "a/x.ts": { add: 1, del: 0, hunks: [{ head: "@@ -1 +1 @@", lines: [{ k: "add", s: "x", n: 1 }] }] } },
  }));
  assert.equal(r.covers?.length, 1);
  assert.equal(r.diffs?.["a/x.ts"]?.hunks[0]?.lines[0]?.s, "x");
  assert.deepEqual(r.stations[0]?.unchanged, ["a/y.ts"]);
});

test("parseReport keeps the file graph and file texts, and leaves them unset when the report has none", () => {
  const base = { stations: [], edges: [] };
  const r = parseReport(JSON.stringify({ ...base, graph: [{ a: "x.ts", b: "y.ts", call: true }], files: { "x.ts": "let a;\n" } }));
  assert.deepEqual(r.graph, [{ a: "x.ts", b: "y.ts", call: true }]);
  assert.equal(r.files?.["x.ts"], "let a;\n");
  const bare = parseReport(JSON.stringify(base));
  assert.equal(bare.graph, undefined);
  assert.equal(bare.files, undefined);
});

import { cleanReview } from "../src/model.ts";

test("cleanReview keeps what the page can draw and drops the rest", () => {
  const rv = cleanReview({ summary: " Does a thing. ", risks: [{ title: "T", text: "x", path: "a.go", source: "diff" }, { title: "", path: "b.go" }, { title: "no path" }], recommendation: { verdict: "discuss", reason: "why", source: "diff" } });
  assert.equal(rv?.summary, "Does a thing.");
  assert.equal(rv?.risks?.length, 1);
  assert.equal(rv?.risks?.[0].at, "a.go");
  assert.equal(rv?.recommendation?.verdict, "discuss");
  assert.equal(cleanReview({ recommendation: { verdict: "ship", reason: "r" } }), undefined);
  assert.equal(cleanReview(null), undefined);
});

test("cleanReview keeps decisions and key changes", () => {
  const rv = cleanReview({ keyChanges: ["a", " ", "b"], decisions: [{ question: "Q?", context: "c", path: "a.go", at: "fn:a.go#F", source: "s" }, { question: "", path: "a.go" }] });
  assert.deepEqual(rv?.keyChanges, ["a", "b"]);
  assert.equal(rv?.decisions?.length, 1);
  assert.equal(rv?.decisions?.[0].at, "fn:a.go#F");
});

test("parseReport keeps the review file's path and ignores any status an older page carried", () => {
  const base = { stations: [], changes: [] };
  assert.deepEqual(parseReport(JSON.stringify({ ...base, tour: { status: "approved", file: "f.yaml" } }))?.tour, { file: "f.yaml" });
  assert.equal(parseReport(JSON.stringify(base))?.tour, undefined);
});

import { connChange } from "../src/model.ts";

test("connChange says what the PR did to a connection", () => {
  assert.equal(connChange({ from: "a", to: "b", status: "solid", before: "unproven" }, true), "added");
  assert.equal(connChange({ from: "a", to: "b", status: "unproven", before: "solid" }, true), "removed");
  assert.equal(connChange({ from: "a", to: "b", status: "solid", before: "solid" }, true), "same");
  assert.equal(connChange({ from: "a", to: "b", gap: true }, true), "added");
  assert.equal(connChange({ from: "a", to: "b", gap: true, before: "solid" }, true), "same");
  assert.equal(connChange({ from: "a", to: "b", status: "solid" }, false), null);
  assert.equal(connChange({ from: "a", to: "b", status: "solid", count: 3 }, true), null);
});

test("parseReport keeps the pull request that view sets", () => {
  const base = { stations: [], changes: [] };
  const r = parseReport(JSON.stringify({ ...base, pr: { number: 7, title: "Add refunds", base: "main", head: "refund-flow" } }));
  assert.equal(r.pr?.number, 7);
  assert.equal(parseReport(JSON.stringify({ ...base, pr: { title: "no number" } })).pr, undefined);
});

test("focusReport keeps changed files, the files one hop away, and only the stations that hold them", () => {
  const r: Report = {
    base: "m", head: "h", total: 2, hidden: 0, ambiguous: [], unowned: [{ path: "t/x_test.py", status: "A" }],
    stations: [
      { ...st("a", ["a/new.py"]), unchanged: ["a/old.py", "a/far.py"] },
      { ...st("b"), unchanged: ["b/used.py", "b/far.py"] },
      { ...st("c"), unchanged: ["c/far.py"] },
    ],
    edges: [{ from: "a", to: "b", lit: true }, { from: "b", to: "c" }],
    graph: [{ a: "a/new.py", b: "b/used.py", call: true }, { a: "t/x_test.py", b: "a/new.py" }, { a: "a/old.py", b: "a/far.py" }],
  };
  const f = focusReport(r)!;
  assert.deepEqual(f.stations.map((s) => s.id), ["a", "b"]);
  assert.deepEqual(f.stations.map((s) => s.unchanged), [[], ["b/used.py"]]);
  assert.deepEqual(f.edges.map((e) => e.to), ["b"]);
  assert.deepEqual(f.unowned.map((c) => c.path), ["t/x_test.py"]);
  assert.equal(f.focus, true);
  assert.equal(r.stations.length, 3, "the full report is not changed");
  assert.equal(focusReport({ ...r, graph: undefined }), null, "no graph, nothing to cut by");
  assert.equal(focusReport({ ...r, stations: [st("a", ["a/new.py"])], edges: [], unowned: [], graph: [{ a: "a/new.py", b: "a/new.py" }] }), null, "nothing left out");
});

test("a lit line whose reasons are all new files is not drawn before the PR, in a focused report only", () => {
  const r: Report = { base: "m", head: "h", total: 1, hidden: 0, ambiguous: [], unowned: [], stations: [{ id: "a", name: "A", outside: false, changes: [{ path: "a/new.py", status: "A" }, { path: "a/mod.py", status: "M" }] }], edges: [], focus: true };
  const why = (file: string) => ({ kind: "callee" as const, file, line: 1 });
  assert.equal(onlyNewFiles(r, { from: "a", to: "b", lit: true, why: [why("a/new.py")] }), true);
  assert.equal(onlyNewFiles(r, { from: "a", to: "b", lit: true, why: [why("a/new.py"), why("a/mod.py")] }), false);
  assert.equal(onlyNewFiles(r, { from: "a", to: "b", lit: false, why: [why("a/new.py")] }), false);
  assert.equal(onlyNewFiles({ ...r, focus: undefined }, { from: "a", to: "b", lit: true, why: [why("a/new.py")] }), false);
});
