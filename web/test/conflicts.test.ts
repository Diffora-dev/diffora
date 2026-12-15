import assert from "node:assert/strict";
import test from "node:test";
import { conflictStations, conflictText, parseReport, UNOWNED_ID } from "../src/model.ts";

const page = (conflicts: unknown) => parseReport(JSON.stringify({ base: "main", stations: [], conflicts }));
const tip = "0123456789abcdef0123456789abcdef01234567";

test("conflicts: the banner counts every conflicting file, hidden ones too, against the base tip", () => {
  const r = page({ tip, checked: true, files: [
    { path: "src/a.ts", kind: "contents", hunks: [{ ours: ["PR"], theirs: ["MAIN"] }] },
    { path: ".github/ci.yml", kind: "contents", hunks: [{ ours: ["x"], theirs: ["y"] }] },
    { path: "src/b.ts", kind: "modify/delete" },
  ] });
  assert.equal(conflictText(r), "3 files conflict with main (as of 0123456)");
  assert.equal(conflictText(page({ tip, checked: true, files: [{ path: "a", kind: "binary" }] })), "1 file conflicts with main (as of 0123456)");
});

test("conflicts: a pull request's banner names its base branch, not the ref diffora fetched it to", () => {
  const r = parseReport(JSON.stringify({
    base: "refs/diffora/pr/12/base", stations: [], pr: { number: 12, title: "t", base: "main", head: "feat" },
    conflicts: { tip, checked: true, files: [{ path: "a", kind: "binary" }] },
  }));
  assert.equal(conflictText(r), "1 file conflicts with main (as of 0123456)");
});

test("conflicts: a PR that merges cleanly, or a report without the check, shows no banner", () => {
  assert.equal(conflictText(page({ tip, checked: true })), null);
  assert.equal(conflictText(page(undefined)), null);
});

test("conflicts: a check that could not run is never shown as no conflicts", () => {
  assert.equal(conflictText(page({ tip: "", checked: false })), "could not check for conflicts");
});

test("conflicts: the map marks each station that owns a conflicting file, and the Unowned area for an unowned one", () => {
  const r = parseReport(JSON.stringify({
    base: "main",
    stations: [
      { id: "pay", name: "Payments", changes: [{ path: "pay/a.ts", status: "M" }] },
      { id: "web", name: "Web", changes: [{ path: "web/b.ts", status: "M" }] },
    ],
    unowned: [{ path: "tools/x.sh", status: "D" }],
    hiddenFiles: [{ path: ".github/ci.yml", status: "M" }],
    conflicts: { tip, checked: true, files: [
      { path: "pay/a.ts", kind: "contents" },
      { path: "tools/x.sh", kind: "modify/delete" },
      { path: ".github/ci.yml", kind: "contents" },
    ] },
  }));
  assert.deepEqual([...conflictStations(r)].sort(), ["pay", UNOWNED_ID].sort());
});

test("conflicts: a clean PR, or a check that could not run, marks nothing", () => {
  const r = (conflicts: unknown) => parseReport(JSON.stringify({ base: "main", stations: [{ id: "pay", name: "P", changes: [{ path: "pay/a.ts", status: "M" }] }], conflicts }));
  assert.equal(conflictStations(r({ tip, checked: true })).size, 0);
  assert.equal(conflictStations(r({ tip: "", checked: false })).size, 0);
  assert.equal(conflictStations(r(undefined)).size, 0);
});

test("conflicts: a report saved before the commit field was renamed (base, no tip) still shows its banner", () => {
  const r = page({ base: tip, checked: true, files: [{ path: "a", kind: "binary" }] });
  assert.equal(conflictText(r), "1 file conflicts with main (as of 0123456)");
});
