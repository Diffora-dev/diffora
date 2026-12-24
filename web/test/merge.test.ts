import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { dialogKey, mergeView, type MergeState } from "../src/merge.ts";

test("Enter confirms the merge dialog and Escape cancels it", () => {
  assert.equal(dialogKey("Enter", false), "confirm");
  assert.equal(dialogKey("Escape", false), "cancel");
  assert.equal(dialogKey("a", false), null);
});

test("Enter on a focused button runs that button, so Enter on Cancel cancels", () => {
  assert.equal(dialogKey("Enter", true), null);
  assert.equal(dialogKey("Escape", true), "cancel");
});

const state = (extra: Partial<MergeState>): MergeState => ({ state: "open", methods: ["squash"], defaultMethod: "squash", head: "abc123", base: "main", messages: {}, blocked: "", url: "", ...extra });

test("an open PR whose head is the commit the page shows can be merged", () => {
  assert.deepEqual(mergeView(state({}), "abc123"), { merged: false, button: "merge" });
});

test("a page built before newer commits offers a rebuild, not a merge", () => {
  assert.deepEqual(mergeView(state({ head: "def456" }), "abc123"), { merged: false, button: "reload" });
  assert.deepEqual(mergeView(state({}), ""), { merged: false, button: "reload" });
});

test("a PR GitHub won't merge gets a greyed button, even on a page built before newer commits", () => {
  assert.deepEqual(mergeView(state({ blocked: "This PR is still a draft" }), "abc123"), { merged: false, button: "blocked" });
  assert.deepEqual(mergeView(state({ blocked: "This PR is still a draft", head: "def456" }), "abc123"), { merged: false, button: "blocked" });
});

test("once merged, review and comment actions are off and no button is left", () => {
  assert.deepEqual(mergeView(state({ state: "merged" }), "abc123"), { merged: true, button: null });
  const css = readFileSync(new URL("../src/style.css", import.meta.url), "utf8");
  for (const sel of [".write", ".pbanner", ".cl-plus", ".cm-comp", ".cm-reply"]) {
    assert.match(css, new RegExp(`\\.merged \\${sel}(?![\\w-])[^{]*\\{[^}]*display:\\s*none`), `${sel} stays on after a merge`);
  }
});

test("a closed, unmerged PR gets no button and keeps its actions", () => {
  assert.deepEqual(mergeView(state({ state: "closed" }), "abc123"), { merged: false, button: null });
});
