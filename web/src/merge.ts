import type { Where } from "./comments.ts";
import { h } from "./dom.ts";

export type Method = "merge" | "squash" | "rebase";
export interface CommitMessage { title: string; body: string }
export interface MergeState { state: "open" | "merged" | "closed"; methods: Method[]; defaultMethod: Method; head: string; base: string; messages: Partial<Record<Method, CommitMessage>>; blocked: string; url: string }

async function call(w: Where, init?: RequestInit): Promise<MergeState> {
  const r = await fetch(`/api/merge/${w.owner}/${w.repo}/${w.number}`, { cache: "no-store", ...init });
  const j = (await r.json().catch(() => ({}))) as { error?: string };
  if (!r.ok) throw new Error(j.error || `GitHub did not accept that (${r.status})`);
  return j as MergeState;
}

export const readMergeState = (w: Where): Promise<MergeState> => call(w);

export function mergeView(s: MergeState, shown: string): { merged: boolean; button: "merge" | "reload" | "blocked" | null } {
  if (s.state === "merged") return { merged: true, button: null };
  if (s.state !== "open") return { merged: false, button: null };
  if (s.blocked) return { merged: false, button: "blocked" };
  return { merged: false, button: shown && s.head === shown ? "merge" : "reload" };
}

const LABELS: Record<Method, { title: string; sub: string }> = {
  merge: { title: "Create a merge commit", sub: "Every commit is kept, joined by a merge commit" },
  squash: { title: "Squash and merge", sub: "All commits become one commit" },
  rebase: { title: "Rebase and merge", sub: "Every commit is replayed on top, no merge commit" },
};

export function dialogKey(key: string, targetOwnsEnter: boolean): "confirm" | "cancel" | null {
  if (key === "Escape") return "cancel";
  return key === "Enter" && !targetOwnsEnter ? "confirm" : null;
}

export function openMergeDialog(w: Where, s: MergeState, head: string): Promise<MergeState | null> {
  return new Promise((resolve) => {
    let choice = s.defaultMethod;
    const scrim = h("div", "scrim");
    const card = h("div", "vd");
    card.setAttribute("role", "dialog");
    card.setAttribute("aria-modal", "true");
    card.setAttribute("aria-label", "Merge pull request");
    const target = h("div", "vd-sync");
    target.append(h("i"), `PR #${w.number} into ${s.base}`);
    const opts = h("div", "vd-opts");
    const paintOpts = (): void => {
      opts.replaceChildren();
      for (const m of s.methods) {
        const b = h("button", `vd-opt method${m === choice ? " on" : ""}`);
        b.type = "button";
        b.setAttribute("role", "radio");
        b.setAttribute("aria-checked", String(m === choice));
        const t = h("div", "vd-opt-t");
        t.append(h("div", "vd-opt-n", LABELS[m].title), h("div", "vd-opt-s", LABELS[m].sub));
        b.append(h("span", "vd-radio"), t);
        b.addEventListener("click", () => { choice = m; paintOpts(); paintMsg(); });
        opts.append(b);
      }
    };
    const msgHead = h("div", "vd-eyebrow", "COMMIT MESSAGE");
    const title = h("input", "cm-ta");
    title.setAttribute("aria-label", "Commit title");
    const body = h("textarea", "vd-ta");
    body.setAttribute("aria-label", "Commit description");
    const paintMsg = (): void => {
      const m = s.messages[choice];
      msgHead.hidden = title.hidden = body.hidden = !m;
      title.value = m?.title ?? "";
      body.value = m?.body ?? "";
    };
    const err = h("div", "cm-err");
    err.hidden = true;
    const cancel = h("button", "cbtn lg", "Cancel");
    const send = h("button", "cbtn lg success grow", `Merge into ${s.base}`);
    cancel.type = send.type = "button";
    cancel.addEventListener("click", () => done(null));
    send.addEventListener("click", () => void go());
    async function go(): Promise<void> {
      err.hidden = true;
      send.disabled = cancel.disabled = true;
      send.textContent = "Merging…";
      try {
        done(await call(w, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ method: choice, head, ...(s.messages[choice] && { title: title.value, message: body.value }) }) }));
      } catch (e) {
        err.textContent = (e as Error).message;
        err.hidden = false;
        send.disabled = cancel.disabled = false;
        send.textContent = `Merge into ${s.base}`;
      }
    }
    const actions = h("div", "vd-actions");
    actions.append(cancel, send);
    card.append(h("h2", "vd-title", "Merge pull request"), target, h("div", "vd-eyebrow", "MERGE METHOD"), opts, msgHead, title, body, err, actions);
    scrim.append(card);
    scrim.addEventListener("mousedown", (e) => { if (e.target === scrim && !send.disabled) done(null); });
    const onKey = (e: KeyboardEvent): void => {
      if (send.disabled) return;
      const act = dialogKey(e.key, e.target instanceof HTMLButtonElement || e.target === body);
      if (act === "cancel") done(null);
      else if (act === "confirm") { e.preventDefault(); void go(); }
    };
    window.addEventListener("keydown", onKey);
    function done(v: MergeState | null): void {
      window.removeEventListener("keydown", onKey);
      scrim.remove();
      resolve(v);
    }
    paintOpts();
    paintMsg();
    document.body.append(scrim);
    send.focus();
  });
}
