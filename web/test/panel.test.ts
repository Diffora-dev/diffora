import assert from "node:assert/strict";
import test from "node:test";
import { createStore } from "../src/comments.ts";
import { decisionState, decisionStats, keptScroll, sendDecision } from "../src/panel.ts";
import type { Decision, Report } from "../src/types.ts";

const dec = (question: string): Decision => ({ question, context: "", at: "api/retry.ts:12", path: "api/retry.ts", source: "the diff" });

function fakeFetch(status: number, seen: { url: string; init?: RequestInit }[]): typeof fetch {
  return (async (url: string, init?: RequestInit) => {
    seen.push({ url, init });
    const ok = status < 400;
    return { ok, status, json: async () => (ok ? { pr: [], inline: [] } : { error: "boom" }) } as Response;
  }) as unknown as typeof fetch;
}

const store = (status: number, seen: { url: string; init?: RequestInit }[]) =>
  createStore({ owner: "o", repo: "r", number: "7" }, fakeFetch(status, seen), undefined);

test("Send posts one PR-level comment quoting the decision, its place, the pick and the text", async () => {
  const d = dec("Retry forever?");
  const seen: { url: string; init?: RequestInit }[] = [];
  const st = await sendDecision(d, "pushback", "Cap it at 3.", (b) => store(200, seen).postPR(b));
  assert.equal(seen.length, 1);
  assert.equal(seen[0]!.url, "/api/comments/o/r/7/pr");
  assert.equal(seen[0]!.init!.method, "POST");
  const body = JSON.parse(String(seen[0]!.init!.body)).body as string;
  assert.equal(body, "> **Decision:** Retry forever?\n> at `api/retry.ts:12`\n\n**Push back:** Cap it at 3.");
  assert.equal(st.sent, true);
  assert.equal(st.error, "");
});

test("a failed Send keeps the text, stays editable and is not marked sent", async () => {
  const d = dec("Drop the cache?");
  const st = await sendDecision(d, "discuss", "Why now?", (b) => store(500, []).postPR(b));
  assert.equal(st.sent, false);
  assert.equal(st.saved, false);
  assert.equal(st.busy, false);
  assert.equal(st.text, "Why now?");
  assert.notEqual(st.error, "");
});

test("decisionStats counts Agree or sent text, never unsent text", async () => {
  const [a, b, c] = [dec("A?"), dec("B?"), dec("C?")];
  const r = { review: { decisions: [a, b, c] } } as unknown as Report;
  decisionState(a).pick = "agree";
  Object.assign(decisionState(b), { pick: "pushback", text: "not sent" });
  decisionState(c).pick = "discuss";
  assert.deepEqual(decisionStats(r), { total: 3, answered: 1 });
  await sendDecision(c, "discuss", "talk?", async () => {});
  assert.deepEqual(decisionStats(r), { total: 3, answered: 2 });
});

test("a redraw of the same panel view keeps the scroll; a new view starts at the top", () => {
  const root = { dataset: {} as DOMStringMap, querySelector: () => ({ scrollTop: 240 }) as unknown as Element };
  assert.equal(keptScroll(root, "summary"), 0);
  assert.equal(keptScroll(root, "summary"), 240);
  assert.equal(keptScroll(root, "files"), 0);
  assert.equal(keptScroll(root, "place:api/retry.ts"), 0);
});
