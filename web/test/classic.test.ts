import assert from "node:assert/strict";
import test from "node:test";
import { classicFiles, conflictOf } from "../src/classic.ts";
import type { Change, Report } from "../src/types.ts";

test("classic: hidden files are listed last, after owned and unowned ones", () => {
  const r = {
    stations: [{ id: "a", name: "A", changes: [{ path: "z.go", status: "M" }] }],
    unowned: [{ path: "tools/x.sh", status: "A" }],
    hiddenFiles: [{ path: ".github/ci.yml", status: "M" }],
  } as unknown as Report;
  assert.deepEqual(classicFiles(r).map((f) => [f.change.path, f.zone]), [
    ["tools/x.sh", "unowned"],
    ["z.go", "owned"],
    [".github/ci.yml", "hidden"],
  ]);
});

test("classic: a conflicting file gets one block per conflict, or a plain reason when there are no lines", () => {
  const r = {
    base: "main",
    conflicts: { base: "0123456", checked: true, files: [
      { path: "a.go", kind: "contents", hunks: [{ ours: ["pr 1"], theirs: ["main 1"] }, { ours: ["pr 2"], theirs: [] }] },
      { path: "gone.go", kind: "modify/delete" },
      { path: "mine.go", kind: "modify/delete" },
      { path: "logo.png", kind: "binary" },
      { path: "old.go", kind: "rename/delete" },
      { path: "x", kind: "file/directory" },
      { path: "both.go", kind: "rename/rename" },
    ] },
  } as unknown as Report;
  const at = (path: string, status = "M") => conflictOf(r, { path, status } as Change);
  assert.deepEqual(at("a.go"), { hunks: [{ ours: ["pr 1"], theirs: ["main 1"] }, { ours: ["pr 2"], theirs: [] }] });
  assert.deepEqual(at("gone.go"), { reason: "main deleted this file; this PR changed it." });
  assert.deepEqual(at("mine.go", "D"), { reason: "This PR deleted this file; main changed it." });
  assert.deepEqual(at("logo.png"), { reason: "This PR and main both changed this binary file." });
  assert.deepEqual(at("old.go"), { reason: "One side renamed this file and the other deleted it." });
  assert.deepEqual(at("both.go"), { reason: "This PR and main renamed this file to different names." });
  assert.deepEqual(at("x"), { reason: "Git cannot merge this file with main (file/directory)." });
  assert.equal(at("clean.go"), null);
  assert.equal(conflictOf({ ...r, conflicts: undefined }, { path: "a.go", status: "M" } as Change), null);
});
