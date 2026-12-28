// Pure layout for the zones map: zones in an aligned grid, stations as equal
// tiles inside them, a tile's files as boxes, and the roads between tiles.
// No DOM here, so it can be tested with node.

import { UNOWNED_ID } from "./model.ts";

/** The smallest a station tile gets. A tile grows to hold its files; the files never shrink. */
export const TILE = { w: 300, h: 200 };
export const GAP = 56; // between tiles in a zone: room for five roads side by side, 12px apart
export const ZPAD = 32; // inside a zone, round its tiles
export const ZHEAD = 40; // a zone's title row
export const ZGAP = 64; // between zones

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface StationIn {
  id: string;
  group: string;
  /** The station has changed files: its zone is placed first. */
  lit: boolean;
  /** Changed-file boxes the tile must hold (a station's locale files count as one). */
  changed?: number;
  /** Other files the tile must hold. */
  quiet?: number;
  /** Every file gets a named row and the tile is only as big as its rows (a focused report). */
  named?: boolean;
}

export interface ZoneBox extends Box {
  name: string;
  /** Index into the colour list. */
  hue: number;
  ids: string[];
}

export interface ZonesLayout {
  zones: ZoneBox[];
  tiles: Map<string, Box & { zone: number }>;
  w: number;
  h: number;
}

/** Zones per row: up to 3 in a row, else half of them, so rows stay even (4 zones: 2 and 2). */
export function zoneColumns(n: number): number {
  return n <= 3 ? Math.max(1, n) : Math.ceil(n / 2);
}

/** Stations per row inside a zone. */
export function stationColumns(n: number): number {
  return n <= 2 ? Math.max(1, n) : n <= 4 ? 2 : 3;
}

/**
 * Boxes keep their own size and are packed into columns, each going to the
 * shortest column so far; nothing is stretched to match a bigger neighbour.
 * A column is as wide as its widest box.
 */
function pack<T>(items: T[], size: (t: T) => { w: number; h: number }, cols: number, gap: number): { at: { x: number; y: number }[]; w: number; h: number } {
  const colH = Array<number>(cols).fill(0);
  const colW = Array<number>(cols).fill(0);
  const col: number[] = [];
  const row: number[] = [];
  items.forEach((it, i) => {
    let c = 0;
    for (let k = 1; k < cols; k++) if (colH[k]! < colH[c]!) c = k;
    const { w, h } = size(it);
    col[i] = c;
    row[i] = colH[c]!;
    colH[c] = colH[c]! + h + gap;
    colW[c] = Math.max(colW[c]!, w);
  });
  const colX: number[] = [];
  for (let k = 0, x = 0; k < cols; k++) {
    colX.push(x);
    x += colW[k]! > 0 ? colW[k]! + gap : 0;
  }
  const used = colW.filter((w) => w > 0).length;
  return {
    at: items.map((_, i) => ({ x: colX[col[i]!]!, y: row[i]! })),
    w: used ? sum(colW) + (used - 1) * gap : 0,
    h: Math.max(0, ...colH.map((h, k) => (colW[k]! > 0 ? h - gap : 0))),
  };
}

export function layoutZones(stations: StationIn[]): ZonesLayout {
  const groups: { unowned: boolean; name: string; sts: StationIn[]; plans: TilePlan[]; at: { x: number; y: number }[]; w: number; h: number }[] = [];
  for (const s of stations) {
    // Group names are user-defined, including "Unowned". Only the pseudo-station gets its own area.
    const unowned = s.id === UNOWNED_ID;
    let g = groups.find((x) => x.unowned === unowned && x.name === s.group);
    if (!g) groups.push((g = { unowned, name: s.group, sts: [], plans: [], at: [], w: 0, h: 0 }));
    g.sts.push(s);
  }
  // Each tile is as big as its files need; a zone is as big as its tiles need.
  for (const g of groups) {
    g.plans = g.sts.map((s) => tilePlan(s.changed ?? 0, s.quiet ?? 0, !!s.named));
    const p = pack(g.plans, (t) => t, stationColumns(g.sts.length), GAP);
    g.at = p.at;
    g.w = p.w + 2 * ZPAD;
    g.h = ZHEAD + p.h + 2 * ZPAD;
  }
  // Zones with changes first; the sort is stable, so the rest keep file order.
  const ordered = groups.map((g, i) => ({ g, i })).sort((a, b) => Number(b.g.sts.some((s) => s.lit)) - Number(a.g.sts.some((s) => s.lit)) || a.i - b.i).map((x) => x.g);
  const top = pack(ordered, (g) => g, zoneColumns(ordered.length), ZGAP);
  const zones: ZoneBox[] = [];
  const tiles: ZonesLayout["tiles"] = new Map();
  ordered.forEach((g, i) => {
    const z: ZoneBox = { name: g.name, hue: i, x: top.at[i]!.x, y: top.at[i]!.y, w: g.w, h: g.h, ids: g.sts.map((s) => s.id) };
    zones.push(z);
    g.sts.forEach((s, j) => {
      tiles.set(s.id, { x: z.x + ZPAD + g.at[j]!.x, y: z.y + ZHEAD + ZPAD + g.at[j]!.y, w: g.plans[j]!.w, h: g.plans[j]!.h, zone: i });
    });
  });
  return { zones, tiles, w: top.w, h: top.h };
}

const sum = (a: number[]) => a.reduce((x, y) => x + y, 0);

export interface FileItem {
  path: string;
  /** Text shown on a changed file's box. */
  label?: string;
}

export interface FileBox extends Box {
  path: string;
  label?: string;
}

export interface TileFiles {
  /** Changed files: a band of labelled boxes at the top. */
  changed: FileBox[];
  /** Everything else: boxes on a lattice. */
  quiet: FileBox[];
}

/** Box sizes are fixed: a file looks the same in every station, and a tile grows to hold its files. */
export const BAND = { w: 88, h: 24, gap: 8 };
export const LATTICE = { pitch: 20, side: 12 };
export const HEAD = 30; // the station name
export const PAD = 10; // round the files
const SHAPE = 1.8; // how much wider than tall a block of files should come out

/** Whether a changed-file box is wide enough to carry its name. */
export const labelFits = (w: number): boolean => w >= 60;

/** How many characters of a name fit a box of this width at the label size. */
export const labelChars = (w: number): number => Math.max(0, Math.floor((w - 8) / 3.7));

/** A named file row, used when a report is focused: the file's own name on every box, one or two columns. */
export const NAMED = { w: 216, h: 24, gap: 6, cols: 8 };

export interface TilePlan {
  w: number;
  h: number;
  bandCols: number;
  quietCols: number;
}

/**
 * The size of a tile that holds `changed` labelled boxes and `quiet` small ones
 * at their fixed sizes, never smaller than TILE. The files are laid out in a
 * block about SHAPE times wider than tall.
 */
export function tilePlan(changed: number, quiet: number, named = false): TilePlan {
  if (named) {
    const n = changed + quiet;
    // one column for a few files, then as many as make the block about as wide as it is tall (rows are wider than they are high)
    const cols = n > NAMED.cols ? Math.max(2, Math.ceil(Math.sqrt(n * 0.243))) : 1;
    const rows = Math.ceil(n / cols);
    const w = 2 * PAD + cols * NAMED.w + (cols - 1) * NAMED.gap;
    return { w, h: HEAD + rows * (NAMED.h + NAMED.gap) - (rows ? NAMED.gap : 0) + PAD, bandCols: cols, quietCols: cols };
  }
  const step = BAND.w + BAND.gap;
  const wantBand = changed ? Math.ceil(Math.sqrt((changed * (BAND.h + BAND.gap) * SHAPE) / step)) : 0;
  const wantQuiet = quiet ? Math.ceil(Math.sqrt(quiet * SHAPE)) : 0;
  const w = Math.max(TILE.w, 2 * PAD + Math.max(wantBand ? wantBand * step - BAND.gap : 0, wantQuiet * LATTICE.pitch));
  const innerW = w - 2 * PAD;
  // Columns that really fit the width the tile ended up with.
  const bandCols = changed ? Math.max(1, Math.min(changed, Math.floor((innerW + BAND.gap) / step))) : 0;
  const quietCols = quiet ? Math.max(1, Math.min(quiet, Math.floor(innerW / LATTICE.pitch))) : 0;
  const bandH = bandCols ? Math.ceil(changed / bandCols) * (BAND.h + BAND.gap) + 2 : 0;
  const quietH = quietCols ? Math.ceil(quiet / quietCols) * LATTICE.pitch : 0;
  const h = Math.max(TILE.h, HEAD + bandH + quietH + PAD);
  return { w, h, bandCols, quietCols };
}

/** Places a tile's files at their fixed sizes: changed ones in a band at the top, the rest on a lattice below. */
export function layoutTile(t: Box, changed: FileItem[], quiet: FileItem[], named = false): TileFiles {
  const p = tilePlan(changed.length, quiet.length, named);
  if (named) {
    const place = (f: FileItem, i: number): FileBox => ({ ...f, x: t.x + PAD + (i % p.bandCols) * (NAMED.w + NAMED.gap), y: t.y + HEAD + Math.floor(i / p.bandCols) * (NAMED.h + NAMED.gap), w: NAMED.w, h: NAMED.h });
    return { changed: changed.map(place), quiet: quiet.map((f, i) => place(f, changed.length + i)) };
  }
  const ix = t.x + PAD;
  const iy0 = t.y + HEAD;
  const ch: FileBox[] = changed.map((f, i) => ({ ...f, x: ix + (i % p.bandCols) * (BAND.w + BAND.gap), y: iy0 + Math.floor(i / p.bandCols) * (BAND.h + BAND.gap), w: BAND.w, h: BAND.h }));
  const bandH = p.bandCols ? Math.ceil(changed.length / p.bandCols) * (BAND.h + BAND.gap) + 2 : 0;
  const off = (LATTICE.pitch - LATTICE.side) / 2;
  const qu: FileBox[] = quiet.map((f, i) => ({ ...f, x: ix + (i % p.quietCols) * LATTICE.pitch + off, y: iy0 + bandH + Math.floor(i / p.quietCols) * LATTICE.pitch + off, w: LATTICE.side, h: LATTICE.side }));
  return { changed: ch, quiet: qu };
}

/**
 * A tile's files as named rows, shrunk to fit inside the tile as it is. The
 * rows are laid out at their natural size from the origin; the caller draws
 * them in a group moved to (tile.x + PAD, tile.y + HEAD) and scaled by `scale`.
 * Zooming in is what makes the names readable.
 */
export function namedInside(t: Box, changed: FileItem[], quiet: FileItem[]): { scale: number; files: TileFiles } {
  const plan = tilePlan(changed.length, quiet.length, true);
  const rw = plan.w - 2 * PAD;
  const rh = plan.h - HEAD - PAD;
  const scale = rw > 0 && rh > 0 ? Math.min(1, (t.w - 2 * PAD) / rw, (t.h - HEAD - PAD) / rh) : 1;
  return { scale, files: layoutTile({ x: -PAD, y: -HEAD, w: plan.w, h: plan.h }, changed, quiet, true) };
}

/** An elbow road from one tile to another, as SVG path data: sideways when they sit in different columns, else up or down. */
export function roadPath(a: Box, b: Box): string {
  const right = b.x >= a.x + a.w - 1;
  const left = b.x + b.w <= a.x + 1;
  let pts: [number, number][];
  if (right || left) {
    const x1 = right ? a.x + a.w : a.x;
    const x2 = right ? b.x : b.x + b.w;
    const y1 = a.y + a.h / 2;
    const y2 = b.y + b.h / 2;
    const xm = (x1 + x2) / 2;
    pts = [[x1, y1], [xm, y1], [xm, y2], [x2, y2]];
  } else {
    const below = b.y > a.y;
    const y1 = below ? a.y + a.h : a.y;
    const y2 = below ? b.y : b.y + b.h;
    const x1 = a.x + a.w / 2;
    const x2 = b.x + b.w / 2;
    const ym = (y1 + y2) / 2;
    pts = [[x1, y1], [x1, ym], [x2, ym], [x2, y2]];
  }
  return "M" + pts.map((p) => p.join(",")).join(" L");
}

/**
 * Roads that run only through the gutters between tiles. The router works on
 * a grid whose lines are the middle of every gutter (a margin outside each
 * tile edge) plus each tile's own centre lines, so a road leaves a tile
 * through the middle of one of its sides. It finds the cheapest route:
 * short, few bends, and avoiding gutters other roads already use.
 * Returns one path per pair, or null where no route exists.
 */
export function routeRoads(tiles: Box[], pairs: [number, number][]): (string | null)[] {
  const M = GAP / 2;
  const xset = new Set<number>();
  const yset = new Set<number>();
  // Each side of a tile has several ports, spread along it, so roads do not all meet in the middle.
  const PORT = 34;
  type Port = { x: number; y: number; stub: [number, number]; side: number; bias: number };
  const portsOf: Port[][] = tiles.map((t) => {
    const out: Port[] = [];
    const along = (len: number): number[] => {
      const k = Math.max(1, Math.floor(len / PORT));
      return Array.from({ length: k }, (_, i) => ((i + 0.5) * len) / k);
    };
    for (const d of along(t.w)) {
      const x = t.x + d;
      const bias = Math.abs(d - t.w / 2);
      out.push({ x, y: t.y - M, stub: [x, t.y], side: 0, bias }, { x, y: t.y + t.h + M, stub: [x, t.y + t.h], side: 1, bias });
    }
    for (const d of along(t.h)) {
      const y = t.y + d;
      const bias = Math.abs(d - t.h / 2);
      out.push({ x: t.x - M, y, stub: [t.x, y], side: 2, bias }, { x: t.x + t.w + M, y, stub: [t.x + t.w, y], side: 3, bias });
    }
    return out;
  });
  for (const t of tiles) {
    xset.add(t.x - M).add(t.x + t.w + M);
    yset.add(t.y - M).add(t.y + t.h + M);
  }
  for (const ps of portsOf) for (const q of ps) { xset.add(q.x); yset.add(q.y); }
  const xs = [...xset].sort((a, b) => a - b);
  const ys = [...yset].sort((a, b) => a - b);
  const nx = xs.length;
  const ny = ys.length;
  const xi = new Map(xs.map((v, i) => [v, i]));
  const yi = new Map(ys.map((v, i) => [v, i]));
  const inside = (x: number, y: number) => tiles.some((t) => x > t.x && x < t.x + t.w && y > t.y && y < t.y + t.h);
  const blockedNode = new Uint8Array(nx * ny);
  for (let i = 0; i < nx; i++) for (let j = 0; j < ny; j++) if (inside(xs[i]!, ys[j]!)) blockedNode[i * ny + j] = 1;
  // segment i,j -> i+1,j (dir 0) and i,j -> i,j+1 (dir 1); 0 unknown, 1 free, 2 blocked
  const seg = new Uint8Array(nx * ny * 2);
  const free = (i: number, j: number, dir: 0 | 1): boolean => {
    const k = (i * ny + j) * 2 + dir;
    if (seg[k]) return seg[k] === 1;
    const x1 = xs[i]!;
    const y1 = ys[j]!;
    const x2 = dir === 0 ? xs[i + 1]! : x1;
    const y2 = dir === 1 ? ys[j + 1]! : y1;
    const bad = tiles.some((t) => (dir === 0 ? y1 > t.y && y1 < t.y + t.h && x1 < t.x + t.w && x2 > t.x : x1 > t.x && x1 < t.x + t.w && y1 < t.y + t.h && y2 > t.y));
    seg[k] = bad ? 2 : 1;
    return !bad;
  };
  const used = new Uint16Array(nx * ny * 2);
  const lanes = new Map<string, number>();
  const LANE = 12; // parallel roads in one gutter run this far apart
  const BEND = 3 * GAP;
  const SHARE = 2 * GAP;

  const taken = new Set<Port>();
  const ports = (ti: number): { node: number; stub: [number, number]; bias: number; q: Port }[] => {
    const all = portsOf[ti]!;
    const open = all.filter((q) => !taken.has(q));
    return (open.length ? open : all).map((q) => ({ node: xi.get(q.x)! * ny + yi.get(q.y)!, stub: q.stub, bias: q.bias, q }));
  };

  return pairs.map(([ai, bi]) => {
    const A = tiles[ai];
    const B = tiles[bi];
    if (!A || !B || ai === bi) return null;
    const pa = ports(ai);
    const pb = ports(bi);
    const goal = new Map(pb.map((p) => [p.node, p]));
    // state = node * 3 + dir (0 horizontal, 1 vertical, 2 none)
    const dist = new Map<number, number>();
    const prev = new Map<number, number>();
    const heap: [number, number][] = [];
    const push = (c: number, s: number): void => {
      heap.push([c, s]);
      let k = heap.length - 1;
      while (k > 0) {
        const p = (k - 1) >> 1;
        if (heap[p]![0] <= heap[k]![0]) break;
        [heap[p], heap[k]] = [heap[k]!, heap[p]!];
        k = p;
      }
    };
    const pop = (): [number, number] => {
      const top = heap[0]!;
      const last = heap.pop()!;
      if (heap.length) {
        heap[0] = last;
        let k = 0;
        for (;;) {
          const l = 2 * k + 1;
          const r = l + 1;
          let m = k;
          if (l < heap.length && heap[l]![0] < heap[m]![0]) m = l;
          if (r < heap.length && heap[r]![0] < heap[m]![0]) m = r;
          if (m === k) break;
          [heap[m], heap[k]] = [heap[k]!, heap[m]!];
          k = m;
        }
      }
      return top;
    };
    for (const p of pa) {
      const c0 = p.bias * 0.4;
      dist.set(p.node * 3 + 2, c0);
      push(c0, p.node * 3 + 2);
    }
    let end = -1;
    while (heap.length) {
      const [c, s] = pop();
      if (s < 0) { end = -s - 1; break; }
      if (c > (dist.get(s) ?? Infinity)) continue;
      const node = Math.floor(s / 3);
      const dir = s % 3;
      if (goal.has(node)) push(c + goal.get(node)!.bias * 0.4, -s - 1);
      const i = Math.floor(node / ny);
      const j = node % ny;
      const moves: [number, number, 0 | 1, number][] = [];
      if (i + 1 < nx) moves.push([i + 1, j, 0, 0]);
      if (i > 0) moves.push([i - 1, j, 0, -1]);
      if (j + 1 < ny) moves.push([i, j + 1, 1, 0]);
      if (j > 0) moves.push([i, j - 1, 1, -1]);
      for (const [ni, nj, d, back] of moves) {
        const si = back ? ni : i;
        const sj = back ? nj : j;
        if (!free(si, sj, d)) continue;
        const nn = ni * ny + nj;
        if (blockedNode[nn]) continue;
        const len = Math.abs(xs[ni]! - xs[i]!) + Math.abs(ys[nj]! - ys[j]!);
        const nc = c + len + (dir !== 2 && dir !== d ? BEND : 0) + (used[(si * ny + sj) * 2 + d]! ? SHARE : 0);
        const ns = nn * 3 + d;
        if (nc < (dist.get(ns) ?? Infinity)) {
          dist.set(ns, nc);
          prev.set(ns, s);
          push(nc, ns);
        }
      }
    }
    if (end < 0) return null;
    const nodes: number[] = [];
    for (let s: number | undefined = end; s !== undefined; s = prev.get(s)) nodes.push(Math.floor(s / 3));
    nodes.reverse();
    for (let k = 0; k + 1 < nodes.length; k++) {
      const a = nodes[k]!;
      const b = nodes[k + 1]!;
      const [lo, hi] = a < b ? [a, b] : [b, a];
      const i = Math.floor(lo / ny);
      const j = lo % ny;
      used[(i * ny + j) * 2 + (hi - lo === 1 ? 1 : 0)]!++;
    }
    const from = pa.find((p) => p.node === nodes[0])!;
    const to = goal.get(nodes[nodes.length - 1]!)!;
    taken.add(from.q);
    taken.add(to.q);
    const start = from.stub;
    const stop = to.stub;
    const pts: [number, number][] = [start, ...nodes.map((n) => [xs[Math.floor(n / ny)]!, ys[n % ny]!] as [number, number]), stop];
    // drop points in the middle of a straight run
    const keep = pts.filter((p, k) => {
      if (k === 0 || k === pts.length - 1) return true;
      const a = pts[k - 1]!;
      const b = pts[k + 1]!;
      return !((a[0] === p[0] && p[0] === b[0]) || (a[1] === p[1] && p[1] === b[1]));
    });
    // Each road takes its own lane on every gutter line it runs along, so
    // roads sharing a gutter run side by side instead of on top of each other.
    const lineOf = (p: [number, number], q: [number, number]): string => (p[0] === q[0] ? `v${xi.get(p[0])}` : `h${yi.get(p[1])}`);
    const lane = new Map<string, number>();
    for (let k = 0; k + 1 < keep.length; k++) {
      const key = lineOf(keep[k]!, keep[k + 1]!);
      if (lane.has(key)) continue;
      const n = lanes.get(key) ?? 0;
      lanes.set(key, n + 1);
      const off = Math.min(M - 3, Math.ceil(n / 2) * LANE) * (n % 2 ? 1 : -1);
      lane.set(key, n === 0 ? 0 : off);
    }
    const segs = keep.slice(0, -1).map((p, k) => ({ vert: p[0] === keep[k + 1]![0], off: lane.get(lineOf(p, keep[k + 1]!))! }));
    const shifted = keep.map((p, k): [number, number] => {
      const before = k > 0 ? segs[k - 1]! : null;
      const after = k < segs.length ? segs[k]! : null;
      const v = [before, after].find((sg) => sg && sg.vert);
      const h = [before, after].find((sg) => sg && !sg.vert);
      return [p[0] + (v ? v.off : 0), p[1] + (h ? h.off : 0)];
    });
    return "M" + shifted.map((p) => p.join(",")).join(" L");
  });
}

/**
 * The last stretch of a road, inside a tile: from the tile edge at `at` to a
 * file box, running along the gaps between files so it crosses as few as it
 * can. With `fromFile` it starts at the file and ends at the edge.
 */
export function leaderPath(tile: Box, at: [number, number], f: Box, fromFile: boolean): string | null {
  const g = BAND.gap / 2;
  const [x, y] = at;
  let pts: [number, number][];
  if (Math.abs(y - tile.y) < 1 || Math.abs(y - (tile.y + tile.h)) < 1) {
    const top = Math.abs(y - tile.y) < 1;
    const yg = top ? f.y - g : f.y + f.h + g;
    const cx = f.x + f.w / 2;
    pts = [[x, y], [x, yg], [cx, yg], [cx, top ? f.y : f.y + f.h]];
  } else if (Math.abs(x - tile.x) < 1 || Math.abs(x - (tile.x + tile.w)) < 1) {
    const left = Math.abs(x - tile.x) < 1;
    const xg = left ? f.x - g : f.x + f.w + g;
    const cy = f.y + f.h / 2;
    pts = [[x, y], [xg, y], [xg, cy], [left ? f.x : f.x + f.w, cy]];
  } else return null;
  if (fromFile) pts.reverse();
  return "M" + pts.map((p) => p.join(",")).join(" L");
}


/**
 * A road as SVG path data with rounded corners: the straight path from
 * `roadPath` or `routeRoads`, each right-angle turn replaced by a curve of
 * radius `r` (less where a stretch is too short to take it).
 */
export function roundPath(d: string, r = 8): string {
  const pts = d.slice(1).split(" L").map((p) => p.split(",").map(Number) as [number, number]);
  if (pts.length < 3) return d;
  let out = `M${pts[0]![0]},${pts[0]![1]}`;
  for (let i = 1; i < pts.length - 1; i++) {
    const [p, c, n] = [pts[i - 1]!, pts[i]!, pts[i + 1]!];
    const back = Math.hypot(c[0] - p[0], c[1] - p[1]);
    const fwd = Math.hypot(n[0] - c[0], n[1] - c[1]);
    const k = Math.min(r, back / 2, fwd / 2);
    if (k < 0.5) { out += ` L${c[0]},${c[1]}`; continue; }
    const a: [number, number] = [c[0] + ((p[0] - c[0]) / back) * k, c[1] + ((p[1] - c[1]) / back) * k];
    const b: [number, number] = [c[0] + ((n[0] - c[0]) / fwd) * k, c[1] + ((n[1] - c[1]) / fwd) * k];
    out += ` L${a[0]},${a[1]} Q${c[0]},${c[1]} ${b[0]},${b[1]}`;
  }
  const last = pts[pts.length - 1]!;
  return out + ` L${last[0]},${last[1]}`;
}

/** The label on a line: at most 14 characters, all caps, so it fits a gutter and reads as a tag. */
export const LABEL_MAX = 14;
export function labelText(s: string, max = LABEL_MAX): string {
  const t = s.trim().replace(/\s+/g, " ").toUpperCase();
  return t.length > max ? t.slice(0, max - 1) + "\u2026" : t;
}

/** Label geometry: mono 9px with .08em tracking, a mask 12px tall, and a gap to the line it names. */
export const LABEL = { size: 9, height: 12, gap: 8, pad: 4, advance: 9 * 0.6 + 9 * 0.08 };
export const labelWidth = (text: string): number => text.length * LABEL.advance + 2 * LABEL.pad;

export interface LabelJob {
  pts: [number, number][];
  text: string;
  lit: boolean;
}

export interface PlacedLabel {
  job: LabelJob;
  /** The opaque mask behind the text. */
  box: Box;
  /** Where the text starts (or its middle, for a label above a sideways stretch). */
  x: number;
  y: number;
  vert: boolean;
}

/**
 * Gives each label a spot beside its line, `LABEL.gap` away from the stroke,
 * where it covers nothing in `blocked` and no label already placed. Labels of
 * lit lines choose first; a label that finds no room is left out.
 */
export function placeLabels(blocked: Box[], jobs: LabelJob[]): PlacedLabel[] {
  const taken = [...blocked];
  const hit = (p: Box, q: Box) => p.x < q.x + q.w && q.x < p.x + p.w && p.y < q.y + q.h && q.y < p.y + p.h;
  const out: PlacedLabel[] = [];
  for (const job of [...jobs].sort((p, q) => Number(q.lit) - Number(p.lit))) {
    const w = labelWidth(job.text), h = LABEL.height;
    const segs: { a: [number, number]; b: [number, number]; vert: boolean; len: number }[] = [];
    for (let s = 0; s + 1 < job.pts.length; s++) {
      const [a, b] = [job.pts[s]!, job.pts[s + 1]!];
      const vert = Math.abs(a[0] - b[0]) < 0.5;
      segs.push({ a, b, vert, len: vert ? Math.abs(a[1] - b[1]) : Math.abs(a[0] - b[0]) });
    }
    segs.sort((p, q) => Number(p.vert) - Number(q.vert) || q.len - p.len);
    let got: PlacedLabel | null = null;
    for (const sg of segs) {
      if (sg.len < 16) continue;
      for (const f of [0.5, 0.3, 0.7]) {
        const x = sg.a[0] + (sg.b[0] - sg.a[0]) * f, y = sg.a[1] + (sg.b[1] - sg.a[1]) * f;
        const tries: { box: Box; x: number; y: number }[] = sg.vert
          ? [{ box: { x: x + LABEL.gap, y: y - h / 2, w, h }, x: x + LABEL.gap + LABEL.pad, y: y + 3 }]
          : [{ box: { x: x - w / 2, y: y - LABEL.gap - h, w, h }, x, y: y - LABEL.gap - 3 }, { box: { x: x - w / 2, y: y + LABEL.gap, w, h }, x, y: y + LABEL.gap + h - 3 }];
        const ok = tries.find((t) => !taken.some((o) => hit(t.box, o)));
        if (ok) { got = { job, box: ok.box, x: ok.x, y: ok.y, vert: sg.vert }; break; }
      }
      if (got) break;
    }
    if (!got) continue;
    taken.push(got.box);
    out.push(got);
  }
  return out;
}


/** How a road's dots run: a few of them, evenly spaced, each taking `dur` seconds from one end to the other. */
export const DOT = { speed: 90, minDur: 2.4, apart: 130, most: 4 };
export function dotPlan(pts: [number, number][]): { len: number; dur: number; count: number; offsets: number[] } {
  let len = 0;
  for (let i = 0; i + 1 < pts.length; i++) len += Math.hypot(pts[i + 1]![0] - pts[i]![0], pts[i + 1]![1] - pts[i]![1]);
  const dur = Math.max(DOT.minDur, len / DOT.speed);
  const count = Math.max(1, Math.min(DOT.most, Math.round(len / DOT.apart)));
  // negative start times put the dots along the road from the first frame instead of all leaving together
  return { len, dur, count, offsets: Array.from({ length: count }, (_, i) => -(i * dur) / count) };
}
