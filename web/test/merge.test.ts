import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { dialogKey } from "../src/merge.ts";

test("Enter confirms the merge dialog and Escape cancels it", () => {
  assert.equal(dialogKey("Enter", false), "confirm");
  assert.equal(dialogKey("Escape", false), "cancel");
  assert.equal(dialogKey("a", false), null);
});

test("Enter on a focused button runs that button, so Enter on Cancel cancels", () => {
  assert.equal(dialogKey("Enter", true), null);
  assert.equal(dialogKey("Escape", true), "cancel");
});

test("once merged, review and comment actions are off", () => {
  const css = readFileSync(new URL("../src/style.css", import.meta.url), "utf8");
  const rule = css.split("\n").find((l) => l.startsWith(".merged .write"));
  assert.ok(rule, "style.css has no .merged rule");
  for (const sel of [".write", ".pbanner", ".cl-plus", ".cm-comp", ".cm-reply"]) assert.ok(rule.includes(`.merged ${sel}`), `${sel} stays on after a merge`);
  assert.match(rule, /display:\s*none/);
  for (const f of ["classic.ts", "overlay.ts"]) {
    const src = readFileSync(new URL(`../src/${f}`, import.meta.url), "utf8");
    assert.match(src, /"sbtn primary write", "Submit review"/, `${f}: Submit review is not marked write`);
  }
});
