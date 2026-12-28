import assert from "node:assert/strict";
import test from "node:test";
import { UNOWNED_ID } from "../src/model.ts";
import { BAND, DOT, GAP, LABEL, dotPlan, NAMED, ZPAD, LATTICE, TILE, labelText, labelWidth, layoutTile, layoutZones, leaderPath, placeLabels, roadPath, roundPath, routeRoads, stationColumns, tilePlan, zoneColumns } from "../src/zones-layout.ts";

const st = (group: string, n: number, lit = false) => Array.from({ length: n }, (_, i) => ({ id: `${group}${i}`, group, lit: lit && i === 0 }));

test("zones per row: up to 3 in one row, else half, so rows stay even", () => {
  assert.deepEqual([1, 2, 3, 4, 5, 6, 7, 8].map(zoneColumns), [1, 2, 3, 2, 3, 3, 4, 4]);
});

test("stations per row in a zone", () => {
  assert.deepEqual([1, 2, 3, 4, 5, 7].map(stationColumns), [1, 2, 2, 2, 3, 3]);
});

test("zones are packed tight and keep their own size; none overlap", () => {
  const L = layoutZones([...st("A", 4, true), ...st("B", 6), ...st("C", 2), ...st("D", 7)]);
  assert.equal(L.zones.length, 4);
  for (let i = 0; i < 4; i++) for (let j = i + 1; j < 4; j++) assert.ok(!overlap(L.zones[i]!, L.zones[j]!));
  const right = Math.max(...L.zones.map((z) => z.x + z.w));
  const bottom = Math.max(...L.zones.map((z) => z.y + z.h));
  assert.equal(L.w, right);
  assert.equal(L.h, bottom);
});

test("the zone with changes comes first; the others keep their order", () => {
  const L = layoutZones([...st("A", 1), ...st("B", 1), ...st("C", 1, true)]);
  assert.deepEqual(L.zones.map((z) => z.name), ["C", "A", "B"]);
});

test("tiles sit inside their zone, at their natural size, and never overlapping", () => {
  const L = layoutZones([...st("A", 5), ...st("B", 3), ...st("C", 1)]);
  const boxes = [...L.tiles.entries()];
  for (const [, t] of boxes) {
    const z = L.zones[t.zone]!;
    assert.deepEqual([t.w, t.h], [TILE.w, TILE.h]);
    assert.ok(t.x >= z.x && t.x + t.w <= z.x + z.w && t.y >= z.y && t.y + t.h <= z.y + z.h);
  }
  for (let i = 0; i < boxes.length; i++) {
    for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i]![1];
      const b = boxes[j]![1];
      assert.ok(a.x + a.w + GAP - 1 <= b.x || b.x + b.w + GAP - 1 <= a.x || a.y + a.h + GAP - 1 <= b.y || b.y + b.h + GAP - 1 <= a.y);
    }
  }
});

test("roadPath: sideways between columns, vertical between rows", () => {
  const a = { x: 0, y: 0, w: 100, h: 50 };
  assert.equal(roadPath(a, { x: 200, y: 100, w: 100, h: 50 }), "M100,25 L150,25 L150,125 L200,125");
  assert.equal(roadPath({ x: 200, y: 100, w: 100, h: 50 }, a), "M200,125 L150,125 L150,25 L100,25");
  assert.equal(roadPath(a, { x: 0, y: 100, w: 100, h: 50 }), "M50,50 L50,75 L50,75 L50,100");
});

const inside = (b: { x: number; y: number; w: number; h: number }, t: { x: number; y: number; w: number; h: number }) =>
  b.x >= t.x && b.y >= t.y && b.x + b.w <= t.x + t.w + 1e-6 && b.y + b.h <= t.y + t.h + 1e-6;
const overlap = (a: { x: number; y: number; w: number; h: number }, b: { x: number; y: number; w: number; h: number }) =>
  a.x < b.x + b.w - 1e-6 && b.x < a.x + a.w - 1e-6 && a.y < b.y + b.h - 1e-6 && b.y < a.y + a.h - 1e-6;
const files = (p: string, n: number) => Array.from({ length: n }, (_, i) => ({ path: `${p}${i}` }));

test("file boxes keep one size however many files a station has", () => {
  const sizes = (c: number, q: number) => {
    const plan = tilePlan(c, q);
    const f = layoutTile({ x: 0, y: 0, w: plan.w, h: plan.h }, files("c", c), files("q", q));
    return [...new Set(f.changed.map((b) => `${b.w}x${b.h}`)), ...new Set(f.quiet.map((b) => `${b.w}x${b.h}`))];
  };
  assert.deepEqual(sizes(2, 5), [`${BAND.w}x${BAND.h}`, `${LATTICE.side}x${LATTICE.side}`]);
  assert.deepEqual(sizes(69, 404), [`${BAND.w}x${BAND.h}`, `${LATTICE.side}x${LATTICE.side}`]);
});

test("a tile is at least TILE and grows to hold its files", () => {
  const small = tilePlan(2, 10);
  assert.deepEqual([small.w, small.h], [TILE.w, TILE.h]);
  const big = tilePlan(69, 404);
  assert.ok(big.w > TILE.w && big.h > TILE.h);
  assert.deepEqual([tilePlan(0, 0).w, tilePlan(0, 0).h], [TILE.w, TILE.h]);
});

test("every file sits inside the tile planned for it, and nothing overlaps", () => {
  for (const [c, q] of [[0, 0], [1, 0], [0, 60], [11, 404], [69, 404], [600, 3000]] as const) {
    const plan = tilePlan(c, q);
    const tile = { x: 7, y: 9, w: plan.w, h: plan.h };
    const f = layoutTile(tile, files("c", c), files("q", q));
    const all = [...f.changed, ...f.quiet];
    assert.equal(all.length, c + q);
    for (const b of all) assert.ok(inside(b, tile), `${c}/${q}: ${b.path} sticks out`);
    const bandBottom = f.changed.length ? Math.max(...f.changed.map((b) => b.y + b.h)) : 0;
    assert.ok(f.quiet.every((b) => b.y >= bandBottom - 1e-6), `${c}/${q}: lattice starts below the band`);
    // neighbours in the lists are the likeliest to collide; check a window of each
    for (let i = 0; i < all.length; i++) for (let j = i + 1; j < Math.min(all.length, i + 80); j++) assert.ok(!overlap(all[i]!, all[j]!), `${c}/${q}: ${all[i]!.path} overlaps ${all[j]!.path}`);
  }
});

test("a wide block of files makes a wider tile, not a column of rows", () => {
  const p = tilePlan(69, 404);
  assert.ok(p.w > p.h * 0.8, `${p.w} x ${p.h}`);
  assert.ok(p.bandCols >= 5);
});

test("a big tile does not stretch its neighbours; the zone hugs its tiles", () => {
  const sts = [
    { id: "big", group: "G", lit: true, changed: 69, quiet: 404 },
    { id: "s1", group: "G", lit: false, changed: 0, quiet: 5 },
    { id: "s2", group: "G", lit: false, changed: 1, quiet: 3 },
    { id: "s3", group: "G", lit: false },
  ];
  const L = layoutZones(sts);
  const z = L.zones[0]!;
  const t = (id: string) => L.tiles.get(id)!;
  for (const s of sts) {
    const p = tilePlan(s.changed ?? 0, s.quiet ?? 0);
    assert.deepEqual([t(s.id).w, t(s.id).h], [p.w, p.h], `${s.id} natural size`);
    assert.ok(inside(t(s.id), z), `${s.id} inside the zone`);
  }
  assert.ok(t("big").w > TILE.w);
  assert.deepEqual([t("s1").w, t("s1").h], [TILE.w, TILE.h]);
  const ids = ["big", "s1", "s2", "s3"];
  for (let i = 0; i < 4; i++) for (let j = i + 1; j < 4; j++) assert.ok(!overlap(t(ids[i]!), t(ids[j]!)));
  assert.equal(Math.max(...ids.map((i) => t(i).x + t(i).w)) + ZPAD, z.x + z.w);
  assert.equal(Math.max(...ids.map((i) => t(i).y + t(i).h)) + ZPAD, z.y + z.h);
  assert.equal(L.w, z.w);
  assert.equal(L.h, z.h);
});

test("routed roads never cross a tile, even with one in the way", () => {
  const tiles = [
    { x: 0, y: 0, w: 100, h: 60 },
    { x: 100 + GAP, y: 0, w: 100, h: 60 },
    { x: 2 * (100 + GAP), y: 0, w: 100, h: 60 },
    { x: 100 + GAP, y: 60 + GAP, w: 100, h: 60 },
  ];
  const out = routeRoads(tiles, [[0, 2], [0, 3]]);
  for (const d of out) {
    assert.ok(d);
    const pts = d!.slice(1).split(" L").map((p) => p.split(",").map(Number) as [number, number]);
    // a point strictly inside a tile means the road ran over it; stubs end on the border
    for (let k = 0; k + 1 < pts.length; k++) {
      const [a, b] = [pts[k]!, pts[k + 1]!];
      for (const t of tiles) {
        const x1 = Math.min(a[0], b[0]), x2 = Math.max(a[0], b[0]), y1 = Math.min(a[1], b[1]), y2 = Math.max(a[1], b[1]);
        const crosses = x1 < t.x + t.w && x2 > t.x && y1 < t.y + t.h && y2 > t.y && !(x1 === x2 && (x1 <= t.x || x1 >= t.x + t.w)) && !(y1 === y2 && (y1 <= t.y || y1 >= t.y + t.h));
        // only the first and last segment may touch their own tile
        if (crosses) assert.ok((k === 0 || k === pts.length - 2), d!);
      }
    }
  }
});

test("a road between unreachable boxes is null", () => {
  assert.deepEqual(routeRoads([{ x: 0, y: 0, w: 10, h: 10 }], [[0, 0]]), [null]);
});

test("a leader runs from the tile edge along a file gap and ends on the file", () => {
  const tile = { x: 0, y: 0, w: 300, h: 200 };
  const f = { x: 100, y: 60, w: 90, h: 24 };
  const g = BAND.gap / 2; // the leader runs along the middle of the gap between files
  assert.equal(leaderPath(tile, [40, 0], f, false), "M40,0 L40," + (60 - g) + " L145," + (60 - g) + " L145,60");
  assert.equal(leaderPath(tile, [40, 200], f, true), "M145,84 L145," + (84 + g) + " L40," + (84 + g) + " L40,200");
  assert.equal(leaderPath(tile, [300, 70], f, false), "M300,70 L" + (190 + g) + ",70 L" + (190 + g) + ",72 L190,72");
  assert.equal(leaderPath(tile, [50, 50], f, false), null);
});

test("named tiles hug their file rows: no minimum size, one column up to NAMED.cols files, rows inside the tile", () => {
  for (const [c, q] of [[0, 1], [7, 0], [0, 5], [3, 5], [7, 9]] as const) {
    const p = tilePlan(c, q, true);
    const tile = { x: 5, y: 8, w: p.w, h: p.h };
    const f = layoutTile(tile, files("c", c), files("q", q), true);
    const all = [...f.changed, ...f.quiet];
    assert.equal(all.length, c + q);
    assert.equal(p.bandCols, c + q > NAMED.cols ? Math.max(2, Math.ceil(Math.sqrt((c + q) * 0.243))) : 1);
    for (const b of all) assert.ok(inside(b, tile), c + "/" + q + ": " + b.path + " sticks out");
    for (let i = 0; i < all.length; i++) for (let j = i + 1; j < all.length; j++) assert.ok(!overlap(all[i]!, all[j]!));
    assert.equal(Math.max(...all.map((b) => b.y + b.h)) + 10, tile.y + tile.h, "no empty space under the last row");
  }
  assert.ok(tilePlan(0, 1, true).h < TILE.h && tilePlan(0, 1, true).w < TILE.w);
  const big = tilePlan(0, 300, true);
  assert.ok(big.bandCols > 2 && big.w < big.h * 3, "a long list is laid out in several columns, not one tall strip");
});

test("a named zone is as big as its tiles need", () => {
  const L = layoutZones([{ id: "a", group: "G", lit: true, changed: 7, quiet: 0, named: true }, { id: "b", group: "G", lit: false, changed: 0, quiet: 1, named: true }]);
  const [a, b] = [L.tiles.get("a")!, L.tiles.get("b")!];
  assert.ok(b.h < a.h);
  assert.equal(L.zones[0]!.h, L.h);
});


// ---- the connector rules the diagram-design style guide sets, as checks

type Seg = { road: number; vert: boolean; fixed: number; lo: number; hi: number };
const segmentsOf = (paths: (string | null)[]): Seg[] =>
  paths.flatMap((d, road) => {
    const pts = d!.slice(1).split(" L").map((p) => p.split(",").map(Number) as [number, number]);
    const out: Seg[] = [];
    for (let k = 0; k + 1 < pts.length; k++) {
      const [a, b] = [pts[k]!, pts[k + 1]!];
      const vert = Math.abs(a[0] - b[0]) < 1e-6;
      if (!vert && Math.abs(a[1] - b[1]) > 1e-6) assert.fail("a diagonal: " + d);
      out.push({ road, vert, fixed: vert ? a[0] : a[1], lo: Math.min(vert ? a[1] : a[0], vert ? b[1] : b[0]), hi: Math.max(vert ? a[1] : a[0], vert ? b[1] : b[0]) });
    }
    return out;
  });

test("roads are square-cornered, and parallel runs in one gutter are at least 12px apart", () => {
  // five roads from a column of tiles on the left to a column on the right: they all want the one gutter between
  const tiles = [0, 1, 2].map((i) => ({ x: 0, y: i * 200, w: 120, h: 120 })).concat([0, 1, 2].map((i) => ({ x: 120 + GAP, y: i * 200, w: 120, h: 120 })));
  const out = routeRoads(tiles, [[0, 3], [0, 4], [1, 3], [1, 5], [2, 4]]);
  const segs = segmentsOf(out);
  for (let i = 0; i < segs.length; i++) {
    for (let j = i + 1; j < segs.length; j++) {
      const [a, b] = [segs[i]!, segs[j]!];
      if (a.road === b.road || a.vert !== b.vert) continue;
      const overlap = Math.min(a.hi, b.hi) - Math.max(a.lo, b.lo);
      if (overlap > 2) assert.ok(Math.abs(a.fixed - b.fixed) >= 12 - 1e-6, "roads " + a.road + " and " + b.road + " run " + Math.abs(a.fixed - b.fixed) + "px apart");
    }
  }
});

test("roundPath turns each corner into a curve and leaves the ends where they were", () => {
  const d = "M0,0 L100,0 L100,60 L200,60";
  const r = roundPath(d, 8);
  assert.ok(r.startsWith("M0,0") && r.endsWith("L200,60"));
  assert.equal((r.match(/Q/g) ?? []).length, 2);
  assert.ok(r.includes("L92,0 Q100,0 100,8") && r.includes("L100,52 Q100,60 108,60"));
  // a stretch too short for the radius takes a smaller curve, and a straight path is untouched
  assert.ok(roundPath("M0,0 L10,0 L10,10", 8).includes("Q10,0 10,5"));
  assert.equal(roundPath("M0,0 L50,0", 8), "M0,0 L50,0");
});

test("a line label is at most 14 characters, in capitals", () => {
  assert.equal(labelText("registers tools"), "REGISTERS TOO\u2026");
  assert.equal(labelText("  uses   code "), "USES CODE");
  assert.ok(["a", "a much longer description of a line", "3 lines"].every((s) => [...labelText(s)].length <= 14 && labelText(s) === labelText(s).toUpperCase()));
});

test("labels sit 8px off their line, over no tile and no other label", () => {
  const tiles = [{ x: 0, y: 0, w: 120, h: 80 }, { x: 120 + GAP, y: 0, w: 120, h: 80 }];
  const road = (y: number): [number, number][] => [[120, y], [120 + GAP, y]];
  const long: [number, number][] = [[0, 200], [400, 200]];
  const jobs = [
    { pts: long, text: labelText("calls"), lit: false },
    { pts: [[0, 200], [400, 200]] as [number, number][], text: labelText("registers tools"), lit: true },
    { pts: road(40), text: labelText("too wide for the gap"), lit: false },
  ];
  const placed = placeLabels(tiles, jobs);
  const find = (text: string) => placed.find((p) => p.job.text === text);
  assert.ok(find(labelText("registers tools")), "a lit line chooses first");
  for (const p of placed) {
    assert.equal(p.box.w, labelWidth(p.job.text));
    assert.ok(!tiles.some((t) => p.box.x < t.x + t.w && t.x < p.box.x + p.box.w && p.box.y < t.y + t.h && t.y < p.box.y + p.box.h), p.job.text + " covers a tile");
    if (!p.vert) assert.ok(Math.abs(p.box.y + p.box.h - 200) === LABEL.gap || Math.abs(p.box.y - 200) === LABEL.gap || p.job.pts[0]![1] !== 200, "the gap to the line is " + LABEL.gap);
  }
  for (let i = 0; i < placed.length; i++) for (let j = i + 1; j < placed.length; j++) {
    const [a, b] = [placed[i]!.box, placed[j]!.box];
    assert.ok(!(a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h), "two labels overlap");
  }
  assert.equal(find(labelText("too wide for the gap")), undefined, "a label that would sit on a tile is left out");
});


test("dots: longer roads get more of them, spaced evenly, and none runs faster than the others", () => {
  const short = dotPlan([[0, 0], [60, 0]]);
  const long = dotPlan([[0, 0], [300, 0], [300, 200]]);
  assert.equal(short.count, 1);
  assert.equal(long.len, 500);
  assert.equal(long.count, Math.min(DOT.most, Math.round(500 / DOT.apart)));
  assert.ok(short.dur >= DOT.minDur, "a short road is not a blur");
  assert.ok(Math.abs(long.len / long.dur - DOT.speed) < 1e-9, "the same speed on a long road");
  long.offsets.forEach((o, i) => assert.ok(Math.abs(-o * long.count / long.dur - i) < 1e-9, "evenly spaced along the road"));
  assert.ok(long.offsets.every((o) => o <= 0));
  assert.equal(dotPlan([[5, 5]]).len, 0, "a road with no length still gets a dot and no NaN");
  assert.ok(Number.isFinite(dotPlan([[5, 5]]).dur));
});

test("an author group named Unowned stays separate from the unowned files in either order", () => {
  const owned = st("Unowned", 2);
  const files = { id: UNOWNED_ID, group: "Unowned", lit: true };
  for (const input of [[files, ...owned], [...owned, files]]) {
    const { zones, tiles } = layoutZones(input);
    assert.equal(zones.length, 2);
    assert.deepEqual(zones[tiles.get(UNOWNED_ID)!.zone]!.ids, [UNOWNED_ID]);
    assert.deepEqual(zones[tiles.get(owned[0]!.id)!.zone]!.ids, owned.map((s) => s.id));
  }
});
