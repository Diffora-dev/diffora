// The comment views, built from the Figma screens: the PR-level comments panel with its
// composer (18), the inline thread and composer used in the diff (17), the verdict modal
// (23, 24) and the toast that follows a submitted review. All text is set with textContent.

import { render } from "./markdown.ts";
import { avatarColor, initials, rangeText, timeAgo, type Pending, type Store, type Thread, type Verdict } from "./comments.ts";

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}
function btn(cls: string, text: string, on: () => void): HTMLButtonElement {
  const b = h("button", cls, text);
  b.type = "button";
  b.addEventListener("click", on);
  return b;
}

/** One comment: avatar, name, where it lives (GitHub or still a draft), when, and the text. */
export function entry(c: { author: string; body: string; createdAt?: string; mine?: boolean; draft?: boolean; range?: string }): HTMLElement {
  const row = h("div", "cm-entry");
  const who = c.mine ? "You" : c.author;
  const av = h("div", "cm-av", c.mine ? "ME" : initials(c.author));
  av.style.background = c.mine ? "var(--route)" : avatarColor(c.author);
  const col = h("div", "cm-col");
  const head = h("div", "cm-head");
  head.append(h("span", "cm-name", who), h("span", `cm-via${c.draft ? " draft" : ""}`, c.draft ? "pending" : c.mine ? "synced to GitHub" : "via GitHub"));
  if (c.range) head.append(h("span", "cm-via range", c.range));
  head.append(h("span", "grow"));
  head.append(h("span", "cm-when", c.draft ? "not sent yet" : timeAgo(c.createdAt ?? "")));
  const body = h("div", "cm-body md");
  body.append(render(c.body));
  col.append(head, body);
  row.append(av, col);
  return row;
}

/** A text box with a primary action. Ctrl/Cmd+Enter sends. */
function composer(o: { placeholder: string; label: string; rows?: number; focus?: boolean; onSend(text: string): void | Promise<void>; onCancel?(): void; alt?: { label: string; primary?: boolean; onSend(text: string): void | Promise<void> } }): { el: HTMLElement; error(msg: string): void; busy(on: boolean): void } {
  const el = h("div", "cm-comp");
  const ta = h("textarea", "cm-ta");
  ta.placeholder = o.placeholder;
  ta.rows = o.rows ?? 2;
  const err = h("div", "cm-err");
  err.hidden = true;
  const row = h("div", "cm-comp-row");
  const send = btn(`cbtn${o.alt?.primary ? "" : " primary"}`, o.label, () => void go(o.onSend));
  const alt = o.alt ? btn("cbtn primary", o.alt.label, () => void go(o.alt!.onSend)) : null;
  async function go(f: (text: string) => void | Promise<void>): Promise<void> {
    const t = ta.value.trim();
    if (!t) { ta.focus(); return; }
    err.hidden = true;
    await f(t);
  }
  ta.addEventListener("keydown", (e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); void go(o.alt?.primary ? o.alt.onSend : o.onSend); } if (e.key === "Escape" && o.onCancel) { e.stopPropagation(); o.onCancel(); } });
  row.append(h("span", "grow"));
  if (o.onCancel) row.append(btn("cbtn", "Cancel", o.onCancel));
  row.append(send);
  if (alt) row.append(alt);
  el.append(ta, err, row);
  if (o.focus) queueMicrotask(() => ta.focus());
  return {
    el,
    error(m) { err.textContent = m; err.hidden = !m; },
    busy(on) { send.disabled = on; if (alt) alt.disabled = on; ta.disabled = on; },
  };
}

// ---- screen 18: PR-level comments

export interface PanelHandle { el: HTMLElement; close(): void }

/** Covers `host` with the PR's conversation and a box to add to it. `onClose` runs on Back. */
export function openPRComments(host: HTMLElement, store: Store, onClose: () => void): PanelHandle {
  const el = h("section", "prc");
  el.setAttribute("aria-label", "PR-level comments");
  const head = h("div", "prc-head");
  const count = h("span", "prc-count");
  head.append(btn("cbtn", "← Back", close), h("h2", "prc-title", "PR-level comments"), h("span", "grow"), count);
  const list = h("div", "prc-list");
  const foot = h("div", "prc-foot");
  const comp = composer({
    placeholder: "Leave a comment on the whole PR…",
    label: "Comment",
    rows: 3,
    onSend: async (text) => {
      comp.busy(true);
      try {
        await store.postPR(text);
        ta().value = "";
        list.scrollTop = list.scrollHeight;
      } catch (e) {
        comp.error((e as Error).message);
      } finally {
        comp.busy(false);
      }
    },
  });
  const ta = (): HTMLTextAreaElement => comp.el.querySelector("textarea")!;
  const sendRow = comp.el.querySelector(".cm-comp-row")!;
  const posts = h("span", "prc-note", `Posts to GitHub PR #${store.where.number} as a conversation comment`);
  sendRow.prepend(posts);
  foot.append(comp.el);
  el.append(head, list, foot);
  host.append(el);

  const paint = (): void => {
    const s = store.state;
    count.textContent = s.loaded ? `${s.pr.length} ${s.pr.length === 1 ? "comment" : "comments"}` : "";
    list.replaceChildren();
    if (!s.loaded) list.append(h("div", "ospin"));
    else if (s.error && !s.pr.length) list.append(h("p", "cm-empty", s.error));
    else if (!s.pr.length) list.append(h("p", "cm-empty", "No comments on this PR yet."));
    for (const c of s.pr) {
      const card = h("div", "cm-card");
      card.append(entry(c));
      list.append(card);
    }
  };
  const off = store.subscribe(paint);
  paint();
  if (!store.state.loaded) void store.refresh();
  const onKey = (e: KeyboardEvent): void => { if (e.key === "Escape" && !(e.target as Element).closest?.(".cm-ta")) close(); };
  window.addEventListener("keydown", onKey);
  queueMicrotask(() => ta().focus());
  function close(): void {
    off();
    window.removeEventListener("keydown", onKey);
    el.remove();
    onClose();
  }
  return { el, close };
}

// ---- screen 17: a thread under a line of the diff

/** The comments on one line, the drafts after them, and a reply box. Returns the row to put under the line. */
export function threadRow(t: Thread, store: Store, open?: boolean, onCancel?: () => void): HTMLElement {
  const row = h("div", "cm-thread");
  row.dataset.tslot = `${t.side}${t.line}`;
  const card = h("div", "cm-card inline");
  t.comments.forEach((c, i) => {
    if (i) card.append(h("div", "cm-rule"));
    card.append(entry({ ...c, range: c.startLine ? rangeText(c.startLine, t.line) : undefined }));
  });
  for (const p of t.pending) card.append(h("div", "cm-rule"), pendingEntry(p, store));
  const reply = h("div", "cm-reply");
  const show = (): void => {
    // A thread GitHub already has takes a reply; anywhere else it is a comment on the line.
    const root = t.comments.find((x) => !x.inReplyTo) ?? t.comments[0];
    const c: ReturnType<typeof composer> = composer({
      placeholder: t.comments.length || t.pending.length ? "Reply…" : "Comment on this line…",
      label: "Add to review",
      focus: true,
      onSend: (text) => { store.addPending({ path: t.path, line: t.line, startLine: t.startLine, side: t.side, body: text }); },
      alt: {
        label: root ? "Reply now" : "Comment now",
        primary: true,
        onSend: async (text) => {
          c.busy(true);
          try {
            await store.postLine({ path: t.path, line: t.line, startLine: t.startLine, side: t.side, body: text, inReplyTo: root?.id });
          } catch (e) {
            c.error((e as Error).message);
            c.busy(false);
          }
        },
      },
      onCancel: () => { onCancel?.(); if (!t.comments.length && !t.pending.length) row.remove(); else paintReply(); },
    });
    reply.replaceChildren(...(t.startLine && t.startLine < t.line ? [h("div", "cm-range", `Commenting on ${rangeText(t.startLine, t.line).toLowerCase()}`)] : []), c.el);
  };
  const paintReply = (): void => { reply.replaceChildren(btn("cbtn link", t.comments.length || t.pending.length ? "Reply…" : "Comment…", show)); };
  if (open) show(); else paintReply();
  card.append(reply);
  row.append(card);
  return row;
}

function pendingEntry(p: Pending, store: Store): HTMLElement {
  const e = entry({ author: store.state.viewer || "you", body: p.body, mine: true, draft: true, range: p.startLine ? rangeText(p.startLine, p.line) : undefined });
  e.querySelector(".cm-head")!.append(btn("cbtn link small", "Delete", () => store.removePending(p.id)));
  return e;
}

// ---- unsent drafts

/** Fills `el` with the banner for unsent drafts, or hides it when there are none. Call again whenever the store changes. */
export function paintPendingBanner(el: HTMLElement, store: Store, onSubmit?: () => void): void {
  const n = store.state.pending.length;
  el.className = "pbanner";
  el.hidden = n === 0;
  el.setAttribute("role", "status");
  el.replaceChildren();
  if (!n) return;
  const files = new Set(store.state.pending.map((p) => p.path)).size;
  el.append(
    h("span", "pbanner-dot"),
    h("span", "pbanner-t", `${n} ${n === 1 ? "comment is" : "comments are"} waiting to sync to GitHub \u00b7 ${files === 1 ? "in 1 file" : `across ${files} files`}`),
    h("span", "grow"),
  );
  if (onSubmit) el.append(btn("cbtn primary", "Submit review", onSubmit));
}

// ---- screens 23, 24: the verdict

export interface VerdictRow { mark: string; tone: "green" | "orange" | "blue"; text: string }

const OPTIONS: { id: Verdict; title: string; sub: string }[] = [
  { id: "approve", title: "Approve", sub: "LGTM, no blocking issues" },
  { id: "changes", title: "Request changes", sub: "Blocking issues found" },
  { id: "comment", title: "Comment only", sub: "Non-blocking feedback" },
];

/** The "Submit review" modal. Resolves to the verdict sent, or null when cancelled. */
export function openVerdict(store: Store, rows: VerdictRow[], start: Verdict = "approve"): Promise<Verdict | null> {
  return new Promise((resolve) => {
    let choice: Verdict = start;
    const scrim = h("div", "scrim");
    const card = h("div", "vd");
    card.setAttribute("role", "dialog");
    card.setAttribute("aria-modal", "true");
    card.setAttribute("aria-label", "Submit review");
    const badge = h("div", "vd-sync");
    badge.append(h("i"), `PR #${store.where.number} · synced`);
    const sum = h("div", "vd-sum");
    const paintRows = (): void => {
      sum.replaceChildren();
      const pending = store.state.pending.length;
      const all = [...rows, { mark: "✓", tone: "blue" as const, text: `${pending} ${pending === 1 ? "comment" : "comments"} pending sync` }];
      for (const r of all) {
        const line = h("div", "vd-row");
        line.append(h("span", `vd-mark ${r.tone}`, r.mark), h("span", "", r.text));
        sum.append(line);
      }
    };
    const opts = h("div", "vd-opts");
    const paintOpts = (): void => {
      opts.replaceChildren();
      for (const o of OPTIONS) {
        const b = h("button", `vd-opt ${o.id}${o.id === choice ? " on" : ""}`);
        b.type = "button";
        b.setAttribute("role", "radio");
        b.setAttribute("aria-checked", String(o.id === choice));
        const t = h("div", "vd-opt-t");
        t.append(h("div", "vd-opt-n", o.title), h("div", "vd-opt-s", o.sub));
        b.append(h("span", "vd-radio"), t);
        b.addEventListener("click", () => { choice = o.id; paintOpts(); });
        opts.append(b);
      }
    };
    const ta = h("textarea", "vd-ta");
    ta.placeholder = "Say what you found…";
    const err = h("div", "cm-err");
    err.hidden = true;
    const cancel = btn("cbtn lg", "Cancel", () => done(null));
    const send = btn("cbtn lg success grow", "Submit review · syncs to GitHub", () => void go());
    async function go(): Promise<void> {
      const body = ta.value.trim();
      if (choice !== "approve" && !body && !store.state.pending.length) {
        err.textContent = choice === "changes" ? "Say what needs to change before requesting changes." : "Write a comment, or add comments to the code, first.";
        err.hidden = false;
        ta.focus();
        return;
      }
      err.hidden = true;
      send.disabled = cancel.disabled = ta.disabled = true;
      send.textContent = "Sending…";
      try {
        await store.submitReview(choice, body);
        done(choice);
      } catch (e) {
        err.textContent = (e as Error).message;
        err.hidden = false;
        send.disabled = cancel.disabled = ta.disabled = false;
        send.textContent = "Submit review · syncs to GitHub";
      }
    }
    const actions = h("div", "vd-actions");
    actions.append(cancel, send);
    card.append(h("h2", "vd-title", "Submit review"), badge, sum, h("div", "vd-eyebrow", "YOUR VERDICT"), opts, h("div", "vd-eyebrow", "REVIEW COMMENT"), ta, err, actions);
    scrim.append(card);
    scrim.addEventListener("mousedown", (e) => { if (e.target === scrim && !send.disabled) done(null); });
    const onKey = (e: KeyboardEvent): void => { if (e.key === "Escape" && !send.disabled) done(null); };
    window.addEventListener("keydown", onKey);
    function done(v: Verdict | null): void {
      window.removeEventListener("keydown", onKey);
      scrim.remove();
      resolve(v);
    }
    paintRows();
    paintOpts();
    document.body.append(scrim);
    ta.focus();
  });
}

// ---- screen 25: toast

export function toast(text: string): void {
  const t = h("div", "toast", text);
  t.setAttribute("role", "status");
  document.body.append(t);
  setTimeout(() => t.classList.add("gone"), 3200);
  setTimeout(() => t.remove(), 3800);
}
