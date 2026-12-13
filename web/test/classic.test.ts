import assert from "node:assert/strict";
import test from "node:test";
import { classicFiles } from "../src/classic.ts";
import type { Report } from "../src/types.ts";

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
