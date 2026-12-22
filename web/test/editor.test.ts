import assert from "node:assert/strict";
import test from "node:test";
import { mapOps } from "../src/editor.ts";

const was = { names: new Map([["api", "API"], ["db", "DB"]]), groups: new Map([["api", "Core"], ["db", ""]]), edges: new Map<string, string>() };
const station = (id: string, name: string, group: string) => ({ id, name, group, outside: false });

test("choosing No zone for a zoned station sends a regroup to nothing", () => {
  assert.deepEqual(mapOps({ stations: [station("api", "API", ""), station("db", "DB", "")], was, edges: [], moves: [] }), { regroup: [{ id: "api", group: "" }] });
});

test("an untouched map has nothing to send, and a zone keeps its trimmed name", () => {
  assert.deepEqual(mapOps({ stations: [station("api", "API", "Core"), station("db", "DB", "")], was, edges: [], moves: [] }), {});
  assert.deepEqual(mapOps({ stations: [station("api", "API", "Core"), station("db", "DB", " Data ")], was, edges: [], moves: [] }), { regroup: [{ id: "db", group: "Data" }] });
});
