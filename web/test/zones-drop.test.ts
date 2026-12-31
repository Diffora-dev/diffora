import test from "node:test";
import assert from "node:assert/strict";
import { parseHTML } from "linkedom";
import type { Report } from "../src/types.ts";

const dom = parseHTML("<!doctype html><html><body><div id=map></div></body></html>");
Object.assign(globalThis, { document: dom.document, window: dom.window });

const { createZones } = await import("../src/zones.ts");
const { analyze } = await import("../src/model.ts");

test("dragging unowned files over a user group named Unowned highlights only that zone", () => {
  const container = dom.document.getElementById("map")!;
  container.replaceChildren();
  const report: Report = {
    base: "main",
    head: "HEAD",
    stations: [
      { id: "a", name: "A", group: "Unowned", outside: false, changes: [{ path: "a/x.go", status: "M" }] },
    ],
    edges: [],
    unowned: [{ path: "loose.go", status: "M" }],
    ambiguous: [],
    hidden: 0,
    total: 2,
  };
  const assigned: unknown[] = [];
  const view = createZones(container as unknown as HTMLElement, {
    report,
    analysis: analyze(report),
    edges: [],
    onSelect: () => {},
    onOpenFile: () => {},
    onAssign: (paths, target) => assigned.push({ paths, target }),
  });

  const svg = container.querySelector("svg")!;
  Object.defineProperty(svg, "getBoundingClientRect", {
    value: () => ({ left: 0, top: 0, width: 1000, height: 800, right: 1000, bottom: 800, x: 0, y: 0, toJSON() {} }),
  });

  const zones = Array.from(svg.querySelectorAll("g.z-zone"));
  assert.equal(zones.length, 2, "expected built-in unowned zone and user Unowned zone");
  const redZone = zones.find((g) => g.classList.contains("unowned"))!;
  const userZone = zones.find((g) => !g.classList.contains("unowned"))!;
  assert.ok(redZone && userZone);

  const userRect = userZone.querySelector("rect.z-r")!;
  const cam = view.camera();
  // Aim near the zone's top-left corner (inside zone padding, clear of the station tile).
  const wx = Number(userRect.getAttribute("x")) + 6;
  const wy = Number(userRect.getAttribute("y")) + 6;
  const tx = wx * cam.k + cam.x;
  const ty = wy * cam.k + cam.y;

  const unownedTile = svg.querySelector('.tile[data-id="__unowned__"]')!;
  const down = new dom.window.Event("pointerdown", { bubbles: true, cancelable: true });
  Object.assign(down, { button: 0, clientX: 0, clientY: 0 });
  unownedTile.dispatchEvent(down);

  const move = new dom.window.Event("pointermove", { bubbles: true, cancelable: true });
  Object.assign(move, { clientX: tx, clientY: ty });
  dom.window.dispatchEvent(move);

  assert.equal(userZone.classList.contains("drop"), true, "user Unowned zone should highlight");
  assert.equal(redZone.classList.contains("drop"), false, "red built-in Unowned zone must not highlight");

  const up = new dom.window.Event("pointerup", { bubbles: true, cancelable: true });
  dom.window.dispatchEvent(up);
  assert.deepEqual(assigned, [{ paths: ["loose.go"], target: { zone: "Unowned" } }]);

  view.destroy();
});
