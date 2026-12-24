import assert from "node:assert/strict";
import test from "node:test";
import { NONE } from "../src/caps.ts";
import { createOverlay } from "../src/overlay.ts";
import type { Report } from "../src/types.ts";

// shortcut: a stand-in DOM where every element accepts any call, enough for createOverlay to render; use a real DOM library if a test needs to read what is drawn.
function fakeNode(): unknown {
  const target = function () {} as unknown as Record<PropertyKey, unknown>;
  const self: unknown = new Proxy(target, {
    get: (t, k) => k === Symbol.iterator ? function* () {} : k === Symbol.toPrimitive ? () => "" : k === "then" ? undefined : k in t ? t[k] : self,
    set: (t, k, v) => { t[k] = v; return true; },
    apply: () => self,
  });
  return self;
}

test("graph polling stops after destroy", async () => {
  const sent: string[] = [];
  const g = globalThis as Record<string, unknown>;
  const real = { fetch: g.fetch, document: g.document, window: g.window, location: g.location };
  g.document = fakeNode();
  g.window = { addEventListener() {}, removeEventListener() {} };
  g.location = { pathname: "/o/r/pull/1" };
  g.fetch = async (url: string, init?: RequestInit) => {
    if (init?.signal?.aborted) throw new DOMException("aborted", "AbortError");
    sent.push(url);
    return new Response(null, { status: 202 });
  };
  try {
    const ov = createOverlay(fakeNode() as HTMLElement, { stations: [], unowned: [], files: {} } as unknown as Report, () => "", { ...NONE, graph: true });
    ov.open("a.ts");
    await new Promise((r) => setTimeout(r, 1));
    ov.destroy();
    await new Promise((r) => setTimeout(r, 1700));
    assert.deepEqual(sent.filter((u) => u.startsWith("/api/graph/")), ["/api/graph/o/r/1?path=a.ts"]);
  } finally {
    Object.assign(g, real);
  }
});
