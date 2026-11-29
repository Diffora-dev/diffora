// A small overview of the zones map, with a rectangle for what the main map
// shows now. Drag the rectangle, or click, to move the main map.

export interface MiniSource {
  /** The map's world size and its tiles, as the layout drew them. */
  world: { w: number; h: number };
  tiles: { id: string; x: number; y: number; w: number; h: number; lit: boolean; zone: number }[];
  /** What the screen shows, in world units: x, y, w, h. */
  view(): { x: number; y: number; w: number; h: number };
  centerOn(wx: number, wy: number): void;
  onMove(cb: () => void): () => void;
}

const NS = "http://www.w3.org/2000/svg";
export const MINI = { w: 188, h: 124 };

export function createMinimap(src: MiniSource): { el: HTMLElement; destroy(): void } {
  const el = document.createElement("div");
  el.className = "minimap";
  el.setAttribute("aria-hidden", "true");
  const svg = document.createElementNS(NS, "svg");
  svg.setAttribute("width", String(MINI.w));
  svg.setAttribute("height", String(MINI.h));
  const pad = 6;
  const s = Math.min((MINI.w - 2 * pad) / src.world.w, (MINI.h - 2 * pad) / src.world.h);
  const ox = (MINI.w - src.world.w * s) / 2;
  const oy = (MINI.h - src.world.h * s) / 2;
  const mk = (tag: string, attrs: Record<string, string | number>) => {
    const e = document.createElementNS(NS, tag);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, String(v));
    svg.append(e);
    return e;
  };
  for (const t of src.tiles) mk("rect", { x: ox + t.x * s, y: oy + t.y * s, width: Math.max(2, t.w * s), height: Math.max(2, t.h * s), rx: 1.5, class: (t.lit ? "mm-t lit" : "mm-t") + (t.id === "__unowned__" ? " unowned" : "") });
  const vp = mk("rect", { class: "mm-v", rx: 2 });
  el.append(svg);

  const paint = (): void => {
    const v = src.view();
    // Keep the rectangle inside the minimap even when the map is panned far off.
    const x0 = Math.max(0, ox + v.x * s), y0 = Math.max(0, oy + v.y * s);
    const x1 = Math.min(MINI.w, ox + (v.x + v.w) * s), y1 = Math.min(MINI.h, oy + (v.y + v.h) * s);
    vp.setAttribute("x", String(x0));
    vp.setAttribute("y", String(y0));
    vp.setAttribute("width", String(Math.max(4, x1 - x0)));
    vp.setAttribute("height", String(Math.max(4, y1 - y0)));
  };
  const at = (e: PointerEvent): void => {
    const r = svg.getBoundingClientRect();
    src.centerOn((e.clientX - r.left - ox) / s, (e.clientY - r.top - oy) / s);
  };
  let down = false;
  svg.addEventListener("pointerdown", (e) => { down = true; svg.setPointerCapture(e.pointerId); at(e); e.stopPropagation(); });
  svg.addEventListener("pointermove", (e) => { if (down) at(e); });
  svg.addEventListener("pointerup", () => { down = false; });
  const off = src.onMove(paint);
  paint();
  return { el, destroy: off };
}
