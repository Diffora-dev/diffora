// The AI chat panel: a reviewer asks about the PR and an LLM answers from the
// PR's own facts. Only drawn when the server says it can answer
// (capabilities.extra.ask); the server holds the LLM, the page holds the
// conversation. Replies are set as text, never as markup.
import { openLayer } from "./modal.ts";
import type { Report } from "./types.ts";

export interface Turn { role: "user" | "bot"; content: string }

export interface ChatOptions {
  report: Report;
  where: { owner: string; repo: string; number: string };
  /** Starts with a PR the server has opened; tests pass their own sender. */
  send?: (messages: Turn[]) => Promise<string>;
}

export const SUGGESTIONS = ["Explain test gaps", "Breaking changes?", "Suggest reviewers"];

/** What the agent says before anyone asks: the review summary and the biggest risk, from what the page already has. */
export function greeting(r: Report): string {
  const n = r.pr?.number;
  const head = n ? `I have analyzed PR #${n}.` : "I have analyzed this PR.";
  const sum = r.review?.summary?.trim();
  const risk = r.review?.risks?.[0];
  const parts = [head, sum || `${r.total} ${r.total === 1 ? "file" : "files"} changed.`];
  if (risk) parts.push(`Main risk: ${risk.title}.`);
  return parts.join(" ");
}

/** Ask the server. Throws an Error whose message is fit to show. */
export async function askServer(w: ChatOptions["where"], messages: Turn[]): Promise<string> {
  let res: Response;
  try {
    res = await fetch(`/api/ask/${w.owner}/${w.repo}/${w.number}`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ messages }),
    });
  } catch {
    throw new Error("Could not reach the server.");
  }
  const text = await res.text();
  let body: { reply?: string; error?: string } = {};
  try { body = JSON.parse(text); } catch { /* plain-text error */ }
  if (!res.ok) throw new Error(body.error || text.trim() || `The server answered ${res.status}.`);
  if (!body.reply) throw new Error("The agent sent no answer.");
  return body.reply;
}

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}

export interface Chat {
  /** The round button that opens the panel. */
  fab: HTMLButtonElement;
  panel: HTMLElement;
  open(): void;
  close(): void;
}

export function createChat(o: ChatOptions): Chat {
  const send = o.send ?? ((m: Turn[]) => askServer(o.where, m));
  const turns: Turn[] = [{ role: "bot", content: greeting(o.report) }];
  let busy = false;

  const fab = h("button", "ai-fab", "✦");
  fab.type = "button";
  fab.setAttribute("aria-label", "Ask Diffora AI about this PR");
  fab.setAttribute("aria-expanded", "false");

  const panel = h("aside", "ai-panel");
  panel.hidden = true;
  panel.setAttribute("aria-label", "Diffora AI chat");
  const head = h("div", "ai-head");
  const close = h("button", "ai-x", "×");
  close.type = "button";
  close.setAttribute("aria-label", "Close the chat");
  const num = o.report.pr?.number ?? o.where.number;
  head.append(h("span", "ai-badge", "✦"), h("span", "ai-title", `Diffora AI · PR #${num}`), close);
  const log = h("div", "ai-log");
  log.setAttribute("role", "log");
  log.setAttribute("aria-live", "polite");
  const chips = h("div", "ai-chips");
  const form = h("form", "ai-form");
  const input = h("input", "ai-in");
  input.type = "text";
  input.placeholder = "Ask about this PR…";
  input.maxLength = 1000;
  input.setAttribute("aria-label", "Ask about this PR");
  const go = h("button", "ai-send", "↑");
  go.type = "submit";
  go.setAttribute("aria-label", "Send");
  form.append(input, go);
  panel.append(head, log, chips, form);

  function bubble(t: Turn | { role: "err"; content: string }): HTMLElement {
    const row = h("div", `ai-msg ${t.role === "user" ? "user" : "bot"}`);
    const b = h("div", `ai-bub${t.role === "err" ? " err" : ""}`);
    if (t.role !== "user") b.append(h("div", "ai-tag", t.role === "err" ? "⚠ COULD NOT ANSWER" : "✦ DIFFORA AI"));
    b.append(h("p", "", t.content));
    row.append(b);
    log.append(row);
    log.scrollTop = log.scrollHeight;
    return row;
  }
  for (const t of turns) bubble(t);

  async function ask(question: string): Promise<void> {
    question = question.trim();
    if (!question || busy) return;
    busy = true;
    go.disabled = true;
    input.value = "";
    turns.push({ role: "user", content: question });
    bubble(turns[turns.length - 1]!);
    const wait = bubble({ role: "bot", content: "Thinking…" });
    wait.classList.add("wait");
    try {
      const reply = await send(turns.slice());
      turns.push({ role: "bot", content: reply });
      wait.remove();
      bubble(turns[turns.length - 1]!);
    } catch (e) {
      turns.pop(); // the question was not answered: let the reviewer send it again
      wait.remove();
      bubble({ role: "err", content: (e as Error).message });
      input.value = question;
    } finally {
      busy = false;
      go.disabled = false;
      input.focus();
    }
  }

  for (const s of SUGGESTIONS) {
    const c = h("button", "ai-chip", s);
    c.type = "button";
    c.addEventListener("click", () => void ask(s));
    chips.append(c);
  }
  form.addEventListener("submit", (e) => { e.preventDefault(); void ask(input.value); });

  let release: (() => void) | null = null;
  function open(): void {
    if (!panel.hidden) return;
    release = openLayer({ root: panel, close: shut, busy: () => busy });
    panel.hidden = false; fab.hidden = true; fab.setAttribute("aria-expanded", "true"); input.focus();
  }
  function shut(): void {
    if (panel.hidden) return;
    panel.hidden = true; fab.hidden = false; fab.setAttribute("aria-expanded", "false");
    release?.();
    release = null;
    fab.focus();
  }
  fab.addEventListener("click", open);
  close.addEventListener("click", shut);
  return { fab, panel, open, close: shut };
}
