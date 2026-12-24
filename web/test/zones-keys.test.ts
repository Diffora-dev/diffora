import test from "node:test";
import assert from "node:assert/strict";
import { parseHTML } from "linkedom";
import type { Report } from "../src/types.ts";

const dom = parseHTML("<!doctype html><html><body><div id=map></div><input id=box></body></html>");
Object.assign(globalThis, { document: dom.document, window: dom.window });

const { createZones } = await import("../src/zones.ts");
const { analyze } = await import("../src/model.ts");

const report: Report = {
  base: "main",
  head: "HEAD",
  stations: [
    { id: "a", name: "A", outside: false, changes: [{ path: "a/x.go", status: "M" }] },
    { id: "b", name: "B", outside: false, changes: [] },
  ],
  edges: [],
  unowned: [],
  ambiguous: [],
  hidden: 0,
  total: 1,
};

function setup() {
  const container = dom.document.getElementById("map")!;
  container.replaceChildren();
  const selected: (string | null)[] = [];
  const view = createZones(container as unknown as HTMLElement, { report, analysis: analyze(report), edges: [], onSelect: (id) => selected.push(id), onOpenFile: () => {} });
  const svg = container.querySelector("svg")!;
  return { view, svg, selected };
}

function press(target: { dispatchEvent(e: Event): boolean }, key: string, mods: Partial<Record<"ctrlKey" | "metaKey" | "altKey", boolean>> = {}): Event {
  const e = new dom.window.Event("keydown", { bubbles: true, cancelable: true });
  Object.assign(e, { key, ...mods });
  target.dispatchEvent(e);
  return e as Event;
}

test("map keys: the map can take focus", () => {
  const { svg, view } = setup();
  assert.equal(svg.getAttribute("tabindex"), "0");
  view.destroy();
});

test("map keys: each arrow moves the camera one step that way, and +/- zoom", () => {
  const { svg, view } = setup();
  const moves: [string, "x" | "y", 1 | -1][] = [["ArrowLeft", "x", 1], ["ArrowRight", "x", -1], ["ArrowUp", "y", 1], ["ArrowDown", "y", -1]];
  for (const [key, axis, sign] of moves) {
    const before = view.camera();
    const e = press(svg, key);
    const after = view.camera();
    assert.equal(Math.sign(after[axis] - before[axis]), sign, `${key} moves ${axis}`);
    assert.equal(after.k, before.k, `${key} does not zoom`);
    assert.ok(e.defaultPrevented, `${key} does not scroll the page`);
  }
  for (const key of ["+", "="]) {
    const before = view.camera().k;
    press(svg, key);
    assert.ok(view.camera().k > before, `${key} zooms in`);
  }
  const before = view.camera().k;
  press(svg, "-");
  assert.ok(view.camera().k < before, "- zooms out");
  view.destroy();
});

test("map keys: numpad + and - zoom too", () => {
  const { svg, view } = setup();
  let k = view.camera().k;
  press(svg, "Add");
  assert.ok(view.camera().k > k, "numpad + (Add) zooms in");
  k = view.camera().k;
  press(svg, "Subtract");
  assert.ok(view.camera().k < k, "numpad - (Subtract) zooms out");
  view.destroy();
});

test("map keys: Ctrl/Cmd with - or + is the browser's zoom, not the map's", () => {
  const { svg, view } = setup();
  const before = view.camera();
  const e = press(svg, "-", { ctrlKey: true });
  press(svg, "=", { metaKey: true });
  assert.deepEqual(view.camera(), before);
  assert.equal(e.defaultPrevented, false);
  view.destroy();
});

test("map keys: Tab reaches each station tile, and Enter on one opens it like a click", () => {
  const { svg, view, selected } = setup();
  const tiles = Array.from(svg.querySelectorAll(".tile"));
  assert.equal(tiles.length, 2);
  for (const t of tiles) {
    assert.equal(t.getAttribute("tabindex"), "0");
    assert.equal(t.getAttribute("role"), "button");
    assert.ok(t.getAttribute("aria-label"), "a tile names its station");
  }
  const b = tiles.find((t) => t.getAttribute("data-id") === "b")!;
  press(b, "Enter");
  assert.deepEqual(selected, ["b"]);
  view.destroy();
});

test("map keys: keys typed outside the map, in a text box or the file overlay, leave the camera alone", () => {
  const { view } = setup();
  const before = view.camera();
  const box = dom.document.getElementById("box")!;
  for (const key of ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "+", "-"]) press(box, key);
  press(dom.window as unknown as { dispatchEvent(e: Event): boolean }, "ArrowLeft");
  assert.deepEqual(view.camera(), before);
  view.destroy();
});

test("map keys ignore a focused dialog", async () => {
  const { openLayer } = await import("../src/modal.ts");
  const { view, svg } = setup();
  (svg as unknown as HTMLElement).focus();
  const root = dom.document.createElement("div");
  const btn = dom.document.createElement("button");
  root.append(btn);
  dom.document.body.append(root);
  const close = openLayer({ root: root as unknown as HTMLElement, close: () => {}, trap: true });
  btn.focus();
  const before = view.camera();
  for (const key of ["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "+", "=", "-", "Add", "Subtract"]) {
    assert.equal(press(btn, key).defaultPrevented, false, `${key} is left to the dialog`);
  }
  assert.deepEqual(view.camera(), before);
  close();
  root.remove();
  view.destroy();
});
