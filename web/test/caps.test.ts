import assert from "node:assert/strict";
import test from "node:test";
import { NONE, parseCapabilities } from "../src/caps.ts";

test("capabilities: only a plain true turns a feature on", () => {
  assert.deepEqual(parseCapabilities(null), NONE);
  assert.deepEqual(parseCapabilities("yes"), NONE);
  const c = parseCapabilities({ edit: true, assign: "true", undo: 1, files: true, graph: false });
  assert.equal(c.edit, true);
  assert.equal(c.assign, false, "a string is not true");
  assert.equal(c.undo, false, "a number is not true");
  assert.equal(c.files, true);
  assert.equal(c.graph, false);
});

test("capabilities: features a newer server adds are kept, not dropped", () => {
  const c = parseCapabilities({ edit: true, extra: { comments: true, agent: true, beta: "on" }, somethingNew: true });
  assert.deepEqual(c.extra, { comments: true, agent: true });
  assert.equal(c.edit, true);
});
