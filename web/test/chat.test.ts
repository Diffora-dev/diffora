import assert from "node:assert/strict";
import test from "node:test";
import { greeting } from "../src/chat.ts";
import type { Report } from "../src/types.ts";

const base = { total: 6, pr: { number: 438 } } as unknown as Report;

test("greeting uses the review summary and the first risk", () => {
  const r = { ...base, review: { summary: "Adds refunds.", risks: [{ title: "No timeout" }] } } as unknown as Report;
  assert.equal(greeting(r), "I have analyzed PR #438. Adds refunds. Main risk: No timeout.");
});

test("greeting falls back to the file count", () => {
  assert.equal(greeting(base), "I have analyzed PR #438. 6 files changed.");
});
