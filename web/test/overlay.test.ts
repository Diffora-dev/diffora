import assert from "node:assert/strict";
import test from "node:test";
import { pollGraph } from "../src/overlay.ts";

test("graph polling stops after destroy", async () => {
  const sent: string[] = [];
  const real = globalThis.fetch;
  globalThis.fetch = (async (url: string, init?: RequestInit) => {
    if (init?.signal?.aborted) throw new DOMException("aborted", "AbortError");
    sent.push(url);
    return new Response(null, { status: 202 });
  }) as typeof fetch;
  try {
    const life = new AbortController();
    const asked = pollGraph("/api/graph/o/r/1?path=a.ts", life.signal, 5);
    await new Promise((r) => setTimeout(r, 1));
    life.abort();
    await assert.rejects(asked);
    await new Promise((r) => setTimeout(r, 30));
    assert.deepEqual(sent, ["/api/graph/o/r/1?path=a.ts"]);
  } finally {
    globalThis.fetch = real;
  }
});
