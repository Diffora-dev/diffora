import assert from "node:assert/strict";
import test from "node:test";
import { onKey, openLayer } from "../src/modal.ts";

type Fake = { name: string; isConnected: boolean; shown: boolean; focus(): void; closest(sel: string): unknown; getClientRects(): unknown[] };
const doc = { activeElement: null as Fake | null };
(globalThis as { document?: unknown }).document = doc;

function el(name: string, within: string[] = []): Fake {
  const e: Fake = { name, isConnected: true, shown: true, getClientRects: () => (e.shown ? [{}] : []), focus: () => { doc.activeElement = e; }, closest: (sel) => (within.includes(sel) ? e : null) };
  return e;
}
function root(kids: Fake[] = []): HTMLElement {
  return { isConnected: true, querySelectorAll: () => kids, contains: (x: Fake) => kids.includes(x) } as unknown as HTMLElement;
}
function key(k: string, target: Fake | null = null, shiftKey = false) {
  const e = { key: k, shiftKey, target, prevented: false, preventDefault() { e.prevented = true; } };
  onKey(e as unknown as KeyboardEvent);
  return e;
}
function dialog(o: { kids?: Fake[]; busy?: () => boolean; trap?: boolean } = {}) {
  const d = { open: true, close: () => { d.open = false; release(); } };
  const release = openLayer({ root: root(o.kids), close: () => d.close(), busy: o.busy, trap: o.trap });
  return d;
}

test("escape closes only the top dialog", () => {
  const a = dialog();
  const b = dialog();
  key("Escape");
  assert.deepEqual([a.open, b.open], [true, false]);
  key("Escape");
  assert.deepEqual([a.open, b.open], [false, false]);
});

test("escape in a comment box leaves the dialog open", () => {
  const box = el("box", [".cm-comp", ".cm-ta"]);
  const a = dialog({ kids: [box] });
  key("Escape", box);
  assert.equal(a.open, true);
  a.close();
});

test("escape in a field styled like a comment box still closes the dialog", () => {
  const title = el("commit title", [".cm-ta"]);
  const a = dialog({ kids: [title] });
  key("Escape", title);
  assert.equal(a.open, false);
});

test("a busy dialog blocks escape", () => {
  let busy = true;
  const a = dialog();
  const b = dialog({ busy: () => busy });
  key("Escape");
  assert.deepEqual([a.open, b.open], [true, true]);
  busy = false;
  key("Escape");
  assert.deepEqual([a.open, b.open], [true, false]);
  a.close();
});

test("tab wraps inside the top dialog", () => {
  const [x, y, z] = [el("x"), el("y"), el("z")];
  const a = dialog({ kids: [x, y, z], trap: true });
  z.focus();
  assert.equal(key("Tab").prevented, true);
  assert.equal(doc.activeElement, x);
  key("Tab", x, true);
  assert.equal(doc.activeElement, z);
  y.focus();
  assert.equal(key("Tab").prevented, false);
  el("outside").focus();
  key("Tab");
  assert.equal(doc.activeElement, x);
  a.close();
});

test("tab skips controls hidden by css", () => {
  const [x, y, gone] = [el("x"), el("y"), el("gone")];
  gone.shown = false;
  const a = dialog({ kids: [gone, x, y], trap: true });
  y.focus();
  key("Tab");
  assert.equal(doc.activeElement, x);
  key("Tab", x, true);
  assert.equal(doc.activeElement, y);
  a.close();
});

test("tab is not trapped in side panels", () => {
  const out = el("outside");
  const a = dialog({ kids: [el("x")] });
  out.focus();
  assert.equal(key("Tab").prevented, false);
  assert.equal(doc.activeElement, out);
  a.close();
});

test("closing restores focus", () => {
  const opener = el("opener");
  opener.focus();
  const a = dialog({ kids: [el("x")] });
  const inner = el("inner");
  inner.focus();
  const b = dialog();
  key("Escape");
  assert.equal(doc.activeElement, inner);
  a.close();
  assert.equal(doc.activeElement, opener);
  void b;
});

test("a dialog dropped from the page without closing does not swallow escape", () => {
  const a = dialog();
  const gone = { querySelectorAll: () => [], isConnected: false } as unknown as HTMLElement;
  let called = false;
  openLayer({ root: gone, close: () => { called = true; } });
  key("Escape");
  assert.deepEqual([a.open, called], [false, false]);
});

test("closing does not focus an opener that left the page", () => {
  const opener = el("opener");
  opener.focus();
  const a = dialog();
  const now = el("now");
  now.focus();
  opener.isConnected = false;
  a.close();
  assert.equal(doc.activeElement, now);
});
