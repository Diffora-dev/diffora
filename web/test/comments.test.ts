import assert from "node:assert/strict";
import test from "node:test";
import { avatarColor, countFor, createStore, initials, threadsFor, timeAgo, type Comment } from "../src/comments.ts";

const c = (id: number, extra: Partial<Comment> = {}): Comment => ({ id, author: "ann", body: "x", createdAt: "2026-01-01T00:00:00Z", ...extra });

test("timeAgo reads like the mock", () => {
  const now = Date.parse("2026-01-01T12:00:00Z");
  assert.equal(timeAgo("2026-01-01T11:59:40Z", now), "just now");
  assert.equal(timeAgo("2026-01-01T11:55:00Z", now), "5m ago");
  assert.equal(timeAgo("2026-01-01T09:00:00Z", now), "3h ago");
  assert.equal(timeAgo("2025-12-30T12:00:00Z", now), "2d ago");
  assert.equal(timeAgo("2025-06-01T12:00:00Z", now), "2025-06-01");
  assert.equal(timeAgo("nonsense", now), "");
});

test("initials and colours are stable", () => {
  assert.equal(initials("Ananya Joshi"), "AJ");
  assert.equal(initials("octocat"), "OC");
  assert.equal(initials("sarah-chen"), "SC");
  assert.equal(avatarColor("Sarah Chen"), avatarColor("Sarah Chen"));
});

test("replies join the thread of the comment they answer, on the line it was made", () => {
  const inline = [
    c(1, { path: "a.py", line: 25, side: "RIGHT", createdAt: "2026-01-01T10:00:00Z" }),
    c(2, { path: "a.py", line: 26, side: "RIGHT", inReplyTo: 1, createdAt: "2026-01-01T11:00:00Z" }), // GitHub gives a reply its own line
    c(3, { path: "a.py", line: 25, side: "RIGHT", inReplyTo: 2, createdAt: "2026-01-01T12:00:00Z" }),
    c(4, { path: "b.py", line: 1, side: "RIGHT" }),
    c(5, { path: "a.py", line: 9, side: "LEFT" }),
  ];
  const t = threadsFor("a.py", inline, [{ id: "p1", path: "a.py", line: 25, side: "RIGHT", body: "mine" }]);
  assert.deepEqual([...t.keys()].sort(), ["L9", "R25"]);
  assert.deepEqual(t.get("R25")!.comments.map((x) => x.id), [1, 2, 3]);
  assert.equal(t.get("R25")!.pending.length, 1);
  assert.equal(countFor("a.py", inline, []), 4);
});

function fakeFetch(replies: { ok: boolean; json: unknown }[], seen: { url: string; init?: RequestInit }[]): typeof fetch {
  return (async (url: string, init?: RequestInit) => {
    seen.push({ url, init });
    const r = replies.shift()!;
    return { ok: r.ok, status: r.ok ? 200 : 422, json: async () => r.json } as Response;
  }) as unknown as typeof fetch;
}
function memory() {
  const m = new Map<string, string>();
  return { getItem: (k: string) => m.get(k) ?? null, setItem: (k: string, v: string) => void m.set(k, v), removeItem: (k: string) => void m.delete(k), m };
}

test("store: pending comments survive a reload and are cleared by a submitted review", async () => {
  const mem = memory();
  const seen: { url: string; init?: RequestInit }[] = [];
  const where = { owner: "o", repo: "r", number: "7" };
  const s = createStore(where, fakeFetch([{ ok: true, json: { viewer: "me", pr: [c(1)], inline: [] } }, { ok: true, json: { pr: [], inline: [] } }], seen), mem);
  await s.refresh();
  assert.equal(s.state.viewer, "me");
  s.addPending({ path: "a.py", line: 3, side: "RIGHT", body: "hm" });
  assert.equal(createStore(where, fakeFetch([], []), mem).state.pending.length, 1, "a new page load finds the draft");
  await s.submitReview("changes", "retry first");
  const sent = JSON.parse(String(seen[1]!.init!.body));
  assert.equal(seen[1]!.url, "/api/comments/o/r/7/review");
  assert.equal(sent.event, "changes");
  assert.deepEqual(sent.comments, [{ path: "a.py", line: 3, side: "RIGHT", body: "hm" }]);
  assert.equal(s.state.pending.length, 0);
  assert.equal(mem.m.size, 0, "the draft is gone from storage too");
});

test("store: a refused review keeps the drafts and says why", async () => {
  const s = createStore({ owner: "o", repo: "r", number: "7" }, fakeFetch([{ ok: false, json: { error: "gh: Unprocessable" } }], []), memory());
  s.addPending({ path: "a.py", line: 3, side: "RIGHT", body: "hm" });
  await assert.rejects(s.submitReview("comment", ""), /Unprocessable/);
  assert.equal(s.state.pending.length, 1);
  assert.equal(s.state.busy, false);
});

test("a comment on several lines keeps its range, and is sent with start_line", async () => {
  const { rangeText } = await import("../src/comments.ts");
  assert.equal(rangeText(22, 25), "Lines 22–25");
  assert.equal(rangeText(undefined, 25), "Line 25");
  assert.equal(rangeText(25, 25), "Line 25");
  const seen: { url: string; init?: RequestInit }[] = [];
  const s = createStore({ owner: "o", repo: "r", number: "7" }, fakeFetch([{ ok: true, json: { pr: [], inline: [] } }], seen), memory());
  s.addPending({ path: "a.py", line: 25, startLine: 22, side: "RIGHT", body: "these" });
  s.addPending({ path: "a.py", line: 9, startLine: 9, side: "RIGHT", body: "one" });
  await s.submitReview("comment", "");
  assert.deepEqual(JSON.parse(String(seen[0]!.init!.body)).comments, [
    { path: "a.py", line: 25, side: "RIGHT", body: "these", start_line: 22 },
    { path: "a.py", line: 9, side: "RIGHT", body: "one" },
  ]);
});

test("store: posting one line comment now goes to /line and leaves the drafts alone", async () => {
  const seen: { url: string; init?: RequestInit }[] = [];
  const s = createStore({ owner: "o", repo: "r", number: "7" }, fakeFetch([{ ok: true, json: { pr: [], inline: [c(1, { path: "a.py", line: 3 })] } }, { ok: true, json: { pr: [], inline: [] } }], seen), memory());
  s.addPending({ path: "b.py", line: 1, side: "RIGHT", body: "draft" });
  await s.postLine({ path: "a.py", line: 3, startLine: 1, side: "RIGHT", body: "now" });
  assert.equal(seen[0]!.url, "/api/comments/o/r/7/line");
  assert.deepEqual(JSON.parse(String(seen[0]!.init!.body)), { path: "a.py", line: 3, startLine: 1, side: "RIGHT", body: "now" });
  assert.equal(s.state.inline.length, 1, "the thread now shows what GitHub has");
  assert.equal(s.state.pending.length, 1, "the draft is still a draft");
  await s.postLine({ path: "a.py", line: 3, side: "RIGHT", body: "thanks", inReplyTo: 1 });
  assert.deepEqual(JSON.parse(String(seen[1]!.init!.body)), { inReplyTo: 1, body: "thanks" }, "a reply carries only its parent and text");
});

function heldFetch(reply: { ok: boolean; json: unknown }) {
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  const fetchFn = (async () => {
    await gate;
    return { ok: reply.ok, status: reply.ok ? 200 : 422, json: async () => reply.json } as Response;
  }) as unknown as typeof fetch;
  return { fetchFn, release };
}

test("store: a draft added during submit is kept", async () => {
  const mem = memory();
  const where = { owner: "o", repo: "r", number: "7" };
  const { fetchFn, release } = heldFetch({ ok: true, json: { pr: [], inline: [] } });
  const s = createStore(where, fetchFn, mem);
  s.addPending({ path: "a.py", line: 3, side: "RIGHT", body: "sent" });
  const submit = s.submitReview("comment", "");
  s.addPending({ path: "a.py", line: 5, side: "RIGHT", body: "late" });
  release();
  await submit;
  assert.deepEqual(s.state.pending.map((p) => p.body), ["late"]);
  assert.deepEqual(createStore(where, fakeFetch([], []), mem).state.pending.map((p) => p.body), ["late"], "the late draft survives a reload");
});

test("store: a failed submit keeps every draft", async () => {
  const { fetchFn, release } = heldFetch({ ok: false, json: { error: "gh: Unprocessable" } });
  const s = createStore({ owner: "o", repo: "r", number: "7" }, fetchFn, memory());
  s.addPending({ path: "a.py", line: 3, side: "RIGHT", body: "old" });
  const submit = s.submitReview("comment", "");
  s.addPending({ path: "a.py", line: 5, side: "RIGHT", body: "new" });
  release();
  await assert.rejects(submit, /Unprocessable/);
  assert.deepEqual(s.state.pending.map((p) => p.body), ["old", "new"]);
});
