import assert from "node:assert/strict";
import test from "node:test";
import { embed } from "../src/embed.ts";

test("embedded data cannot break the page", () => {
  const value = { path: "a/<!--<script>.ts", note: "</script><script>alert(1)</script>", price: "$& $1 $$" };
  const head = '<script id="diffora-data" type="application/json">';
  const page = embed(`${head}__DIFFORA_DATA__</script>`, JSON.stringify(value));
  const data = page.slice(head.length, -"</script>".length);
  assert.ok(!data.includes("<"));
  assert.deepEqual(JSON.parse(data), value);
});
