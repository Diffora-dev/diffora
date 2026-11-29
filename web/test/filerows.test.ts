import assert from "node:assert/strict";
import test from "node:test";
import { labels, neighbours, rowsDiff, rowsFull, splitRows } from "../src/filerows.ts";
import type { FileDiff } from "../src/types.ts";

// head file: a b X c d   (base: a b Y Z c d)  -> Y,Z deleted, X added
const diff: FileDiff = {
  add: 1,
  del: 2,
  hunks: [{
    head: "@@ -1,6 +1,5 @@",
    lines: [
      { k: "ctx", s: "a", o: 1, n: 1 },
      { k: "ctx", s: "b", o: 2, n: 2 },
      { k: "del", s: "Y", o: 3 },
      { k: "del", s: "Z", o: 4 },
      { k: "add", s: "X", n: 3 },
      { k: "ctx", s: "c", o: 5, n: 4 },
      { k: "ctx", s: "d", o: 6, n: 5 },
    ],
  }],
};

test("rowsDiff: header then lines; null without a diff", () => {
  const r = rowsDiff(diff)!;
  assert.equal(r[0]!.k, "hh");
  assert.equal(r.length, 8);
  assert.equal(rowsDiff(undefined), null);
});

test("rowsFull: whole file, deletions before the line that follows them", () => {
  const r = rowsFull("a\nb\nX\nc\nd\n", diff)!;
  assert.deepEqual(r.map((x) => `${x.k}:${x.s}`), ["ctx:a", "ctx:b", "del:Y", "del:Z", "add:X", "ctx:c", "ctx:d"]);
  // old line numbers run on through deletions and context, new numbers skip deletions
  assert.deepEqual(r.map((x) => x.o ?? 0), [1, 2, 3, 4, 0, 5, 6]);
  assert.deepEqual(r.map((x) => x.n ?? 0), [1, 2, 0, 0, 3, 4, 5]);
});

test("rowsFull: lines outside any hunk stay context with the right old numbers", () => {
  const d: FileDiff = { add: 1, del: 0, hunks: [{ head: "@@", lines: [{ k: "add", s: "new", n: 2 }] }] };
  const r = rowsFull("one\nnew\ntwo\nthree", d)!; // no trailing newline
  assert.deepEqual(r.map((x) => [x.k, x.o ?? 0, x.n ?? 0]), [["ctx", 1, 1], ["add", 0, 2], ["ctx", 2, 3], ["ctx", 3, 4]]);
});

test("rowsFull: a deletion at the end of the file", () => {
  const d: FileDiff = { add: 0, del: 1, hunks: [{ head: "@@", lines: [{ k: "ctx", s: "a", o: 1, n: 1 }, { k: "del", s: "gone", o: 2 }] }] };
  const r = rowsFull("a\n", d)!;
  assert.deepEqual(r.map((x) => `${x.k}:${x.s}`), ["ctx:a", "del:gone"]);
});

test("rowsFull: no text means null; no diff means all context", () => {
  assert.equal(rowsFull(undefined, diff), null);
  assert.ok(rowsFull("x\ny\n", undefined)!.every((r) => r.k === "ctx"));
});

test("splitRows pairs a deleted run with the added run after it", () => {
  const s = splitRows(rowsFull("a\nb\nX\nc\nd\n", diff)!);
  assert.equal(s.length, 6);
  assert.equal(s[2]!.l!.s, "Y");
  assert.equal(s[2]!.r!.s, "X");
  assert.equal(s[3]!.l!.s, "Z");
  assert.equal(s[3]!.r, undefined);
  assert.equal(s[0]!.l, s[0]!.r);
});

test("splitRows: a lone addition leaves the old side empty; headers pass through", () => {
  const s = splitRows([{ k: "hh", s: "@@" }, { k: "add", s: "n", n: 1 }]);
  assert.deepEqual(s.map((x) => [x.hh, x.l, x.r?.s]), [["@@", undefined, undefined], [undefined, undefined, "n"]]);
});

test("neighbours: callers and callees, null when the graph has nothing", () => {
  const g = [{ a: "x", b: "m", call: true }, { a: "m", b: "y" }, { a: "q", b: "z" }];
  const n = neighbours(g, "m")!;
  assert.deepEqual(n.callers, [{ path: "x", call: true }]);
  assert.deepEqual(n.callees, [{ path: "y", call: false }]);
  assert.equal(neighbours(g, "nope"), null);
  assert.equal(neighbours(undefined, "m"), null);
});

test("labels: file name, with a folder when two files share one", () => {
  assert.deepEqual(labels(["a/x/index.ts", "b/y/index.ts", "c/z.ts"]), ["x/index.ts", "y/index.ts", "z.ts"]);
});
