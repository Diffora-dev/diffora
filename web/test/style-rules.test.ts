// Style rules the pages hold themselves to, taken from the diagram-design
// style guide: structural geometry on a 4px grid, and a contrast contract
// (text 4.5:1, essential marks 3:1) in both the light and dark skins.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { BAND, GAP, LATTICE, TILE, ZGAP, ZHEAD, ZPAD } from "../src/zones-layout.ts";

const read = (rel: string): string => readFileSync(new URL(rel, import.meta.url), "utf8");

// ---- 4px grid ----

test("structural sizes of the map sit on the 4px grid", () => {
  const sizes: Record<string, number> = {
    "TILE.w": TILE.w, "TILE.h": TILE.h, GAP, ZPAD, ZHEAD, ZGAP,
    "BAND.w": BAND.w, "BAND.h": BAND.h, "BAND.gap": BAND.gap,
    "LATTICE.pitch": LATTICE.pitch, "LATTICE.side": LATTICE.side,
  };
  const off = Object.entries(sizes).filter(([, v]) => v % 4 !== 0).map(([k, v]) => k + "=" + v);
  assert.deepEqual(off, [], "these are not multiples of 4");
});

// ---- contrast ----

type Tokens = Record<string, string>;

/** Custom properties with a #rrggbb value in one CSS block. */
function tokens(block: string): Tokens {
  const out: Tokens = {};
  for (const m of block.matchAll(/--([a-z0-9-]+)\s*:\s*(#[0-9a-fA-F]{6})\b/g)) out[m[1]!] = m[2]!.toLowerCase();
  return out;
}

function luminance(hex: string): number {
  const c = [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16) / 255).map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * c[0]! + 0.7152 * c[1]! + 0.0722 * c[2]!;
}
const ratio = (a: string, b: string): number => {
  const [x, y] = [luminance(a), luminance(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
};

function check(skin: string, T: Tokens, pairs: [fg: string, bgs: string[], min: number][]): void {
  const fails: string[] = [];
  for (const [fg, bgs, min] of pairs) {
    for (const bg of bgs) {
      if (!T[fg] || !T[bg]) {
        fails.push(skin + ": missing token " + (!T[fg] ? fg : bg));
        continue;
      }
      const r = ratio(T[fg]!, T[bg]!);
      if (r < min) fails.push(skin + ": " + fg + " " + T[fg] + " on " + bg + " " + T[bg] + " is " + r.toFixed(2) + ":1, needs " + min + ":1");
    }
  }
  assert.deepEqual(fails, []);
}

const css = read("../src/style.css");
const light = tokens(css.slice(css.indexOf(":root"), css.indexOf("@media (prefers-color-scheme: dark)")));
const darkBlock = css.slice(css.indexOf("@media (prefers-color-scheme: dark)"));
const dark = { ...light, ...tokens(darkBlock.slice(0, darkBlock.indexOf("html, body"))) };

const surfaces = ["page", "panel", "panel-2", "land"];
const mapPairs = (): [string, string[], number][] => [
  ["ink", [...surfaces, "route-soft"], 4.5],
  ["ink-2", [...surfaces, "route-soft"], 4.5],
  ["ink-3", [...surfaces, "route-soft", "added-soft", "modified-soft", "incident-soft"], 4.5],
  ["route", [...surfaces, "route-soft"], 4.5],
  ["added-ink", [...surfaces, "added-soft"], 4.5],
  ["modified-ink", [...surfaces, "modified-soft"], 4.5],
  ["incident-ink", [...surfaces, "incident-soft"], 4.5],
  // Lines that carry meaning must stay visible against the map ground.
  ["l-event", ["ground", "land"], 3],
];

test("map page: text and marks clear the contrast contract (light)", () => check("light", light, mapPairs()));
test("map page: text and marks clear the contrast contract (dark)", () => check("dark", dark, mapPairs()));

test("map page: no text uses a colour that is only meant for fills and borders", () => {
  // The base status colours and gray-400 are too pale for text; text uses -ink and ink-3.
  const bad = [...css.matchAll(/(?<![-\w])color:\s*var\(--(added|modified|incident|gray-400|l-quiet)\)/g)].map((m) => m[0]);
  assert.deepEqual(bad, []);
});

test("home page: text and field borders clear the contrast contract", () => {
  const html = read("../../internal/home/home.html");
  const H = tokens(html.slice(html.indexOf(":root"), html.indexOf("*{box-sizing")));
  const bgs = ["white", "g50", "g100"];
  check("home", H, [
    ["g500", bgs, 4.5],
    ["g600", bgs, 4.5],
    ["g800", bgs, 4.5],
    ["purple", [...bgs, "purple-light"], 4.5],
    ["blue", [...bgs, "blue-light"], 4.5],
    ["green-ink", ["white", "g50", "green-light"], 4.5],
    ["red-ink", ["white", "g50"], 4.5],
    // The field's edge is what tells you where to type.
    ["field", ["white"], 3],
    ["green-ink", ["white"], 3],
    ["red-ink", ["white"], 3],
    ["purple", ["white"], 3],
  ]);
  const badText = [...html.matchAll(/(?<![-\w])color:\s*var\(--(g400|g300|green|red)\)/g)].map((m) => m[0]);
  assert.deepEqual(badText, [], "text must not use the pale g400/g300 or the base green/red");
});
