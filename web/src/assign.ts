// Giving unowned files an owner, from the page: pick what (the files, their
// folders, or a pattern) and where (a station, or a new station in a zone), see
// the exact change to the station file, and save. The server that opened the
// page writes the file where it is (`diffora view -edit`: the clone on this
// machine; nothing is committed or pushed) and builds the page again; the page
// then reloads and says what happened, with Undo. Text is set with textContent only.

import { reloadAfterSave } from "./viewstate.ts";
import type { StationData } from "./types.ts";
import type { AssignTarget } from "./zones.ts";

export interface AssignCtx {
  /** The unowned files to give an owner. */
  paths: string[];
  /** Every station in the station file. */
  stations: StationData[];
  /** Where they were dropped, if they were dragged. */
  target: AssignTarget | null;
  where: { owner: string; repo: string; number: string };
  colorOf(id: string): string | undefined;
}

/** What the page says after it reloads from a save. */
export interface SavedNote { text: string; undo: boolean }
const NOTE_KEY = "diffora-saved-note";

interface DiffLine { op: "+" | "-" | " "; text: string }
interface Reply { ok?: boolean; error?: string; diff?: DiffLine[]; warnings?: string[]; tracked?: boolean; undo?: boolean; file?: string }

function h<K extends keyof HTMLElementTagNameMap>(tag: K, cls = "", text = ""): HTMLElementTagNameMap[K] {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  if (text) e.textContent = text;
  return e;
}
function button(cls: string, text: string, onClick: () => void): HTMLButtonElement {
  const b = h("button", cls, text);
  b.type = "button";
  b.addEventListener("click", onClick);
  return b;
}

/** "scripts/backfill.py" → "scripts/**"; a file at the top of the repo stays itself. */
export function folderOf(p: string): string {
  const i = p.lastIndexOf("/");
  return i > 0 ? p.slice(0, i) + "/**" : p;
}
/** True when no file a station already has sits in the folders of these paths, so claiming the folders cannot double-claim a file. */
export function folderFree(paths: string[], known: string[]): boolean {
  const dirs = [...new Set(paths.filter((p) => p.includes("/")).map((p) => p.slice(0, p.lastIndexOf("/") + 1)))];
  return dirs.length > 0 && !known.some((k) => dirs.some((d) => k.startsWith(d)));
}
/** The paths to write for a choice of scope. */
export function scopePaths(paths: string[], scope: "files" | "folders" | "pattern", pattern: string): string[] {
  const out = scope === "files" ? paths : scope === "folders" ? paths.map(folderOf) : pattern.split(/[\n,]/).map((x) => x.trim());
  return [...new Set(out.filter(Boolean))];
}
/** An id from a name: "Billing & Invoices" becomes "billing-invoices". */
export function slugOf(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40);
}
/** A name for a new station from the files it will own: the folder they are in. */
export function suggestName(paths: string[]): string {
  const p = paths[0] ?? "";
  const dir = p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : p.replace(/\.[^.]+$/, "");
  const last = dir.split("/").filter(Boolean).pop() ?? "files";
  return (last.charAt(0).toUpperCase() + last.slice(1)).replace(/[-_]+/g, " ").slice(0, 28);
}

/** The zone a drop names as a station group: the map draws stations with no group in "Stations". */
const groupOfZone = (zone: string, groups: string[]): string => (groups.includes(zone) ? zone : "");

export function openAssign(c: AssignCtx): void {
  const inRepo = c.stations.filter((s) => !s.outside && !s.collapsed);
  const groups = [...new Set(c.stations.map((s) => s.group ?? "").filter(Boolean))];
  const many = c.paths.length > 1;
  const canFolder = c.paths.some((p) => p.includes("/"));
  const ids = new Set(c.stations.map((s) => s.id));
  const freeId = (base: string): string => {
    let id = base || "files", n = 2;
    while (ids.has(id)) id = `${base}-${n++}`;
    return id;
  };

  type To = { kind: "station"; id: string } | { kind: "new"; group: string; fresh: boolean };
  // Their folders are the better default (new files there get an owner too), but only when no station has files in them already: one file cannot belong to two stations.
  const known = c.stations.flatMap((s) => [...s.changes.map((x) => x.path), ...(s.unchanged ?? [])]);
  const foldersFree = canFolder && folderFree(c.paths, known);
  /** A swatch for a zone: the colour the map gives any of its stations. */
  const zoneColor = (group: string): string | undefined => {
    for (const s of c.stations) if ((s.group ?? "") === group) { const k = c.colorOf(s.id); if (k) return k; }
    return undefined;
  };
  const st = {
    scope: (foldersFree ? "folders" : "files") as "files" | "folders" | "pattern",
    pattern: c.paths.length ? folderOf(c.paths[0]!) : "",
    to: null as To | null,
    q: "",
    name: suggestName(c.paths),
    id: "",
    idTouched: false,
    zone: "",
  };
  st.id = freeId(slugOf(st.name));
  if (c.target?.station && inRepo.some((s) => s.id === c.target!.station)) st.to = { kind: "station", id: c.target.station };
  else if (c.target?.zone) st.to = { kind: "new", group: groupOfZone(c.target.zone, groups), fresh: false };

  let preview: Reply | null = null;
  let pending = false;
  let saving = false;
  let seq = 0;

  const root = h("div", "edm asg-m");
  const card = h("div", "edc asg");
  card.setAttribute("role", "dialog");
  card.setAttribute("aria-modal", "true");
  card.setAttribute("aria-label", "Give unowned files an owner");
  root.append(card);
  document.body.append(root);
  const close = (): void => { root.remove(); window.removeEventListener("keydown", onKey); };
  const onKey = (e: KeyboardEvent): void => { if (e.key === "Escape" && !saving) close(); };
  window.addEventListener("keydown", onKey);
  root.addEventListener("mousedown", (e) => { if (e.target === root && !saving) close(); });

  const files = (): string[] => scopePaths(c.paths, st.scope, st.pattern);
  const targetName = (): string => {
    if (!st.to) return "";
    if (st.to.kind === "station") { const id = st.to.id; return inRepo.find((s) => s.id === id)?.name ?? id; }
    const zone = st.to.fresh ? st.zone.trim() : st.to.group;
    return `new station "${st.name.trim() || st.id}"${zone ? ` in ${zone}` : ""}`;
  };
  function ops(): Record<string, unknown> | null {
    const paths = files();
    if (!st.to || !paths.length) return null;
    if (st.to.kind === "station") return { claim: [{ paths, to: st.to.id }] };
    const group = st.to.fresh ? st.zone.trim() : st.to.group;
    if (!st.name.trim() || !st.id.trim()) return null;
    return { addStation: [{ id: st.id.trim(), name: st.name.trim(), group, files: paths }] };
  }
  const url = (dry: boolean) => `/api/edit/stations/${c.where.owner}/${c.where.repo}/${c.where.number}${dry ? "?dry=1" : ""}`;
  async function send(dry: boolean): Promise<Reply> {
    const o = ops();
    if (!o) return { error: "" };
    try {
      const res = await fetch(url(dry), { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ ops: o }) });
      const r = (await res.json().catch(() => ({}))) as Reply;
      return res.ok ? r : { error: r.error ?? "The server refused the change." };
    } catch {
      return { error: "Could not reach the server that opened this page. Is `diffora view -edit` still running?" };
    }
  }
  let timer = 0;
  function refresh(): void {
    window.clearTimeout(timer);
    const mine = ++seq;
    if (!ops()) { preview = null; pending = false; draw(); return; }
    pending = true;
    draw();
    timer = window.setTimeout(async () => {
      const r = await send(true);
      if (mine !== seq) return; // an answer to an older choice
      preview = r;
      pending = false;
      draw();
    }, 180);
  }

  function seg(): HTMLElement {
    const g = h("div", "edseg");
    g.setAttribute("role", "group");
    g.setAttribute("aria-label", "What to give an owner");
    const opts: ["files" | "folders" | "pattern", string][] = [["files", many ? `These ${c.paths.length} files` : "This file"]];
    if (canFolder) opts.push(["folders", many ? "Their folders" : `Folder ${folderOf(c.paths[0]!)}`]);
    opts.push(["pattern", "Pattern"]);
    for (const [v, t] of opts) {
      const b = button("edsegb" + (st.scope === v ? " on" : ""), t, () => { st.scope = v; refresh(); });
      b.setAttribute("aria-pressed", String(st.scope === v));
      g.append(b);
    }
    return g;
  }
  function field(label: string, ...kids: HTMLElement[]): HTMLElement {
    const f = h("div", "edf");
    f.append(h("span", "edl", label), ...kids);
    return f;
  }
  function textIn(value: string, set: (v: string) => void, opts: { mono?: boolean; placeholder?: string; max?: number } = {}): HTMLInputElement {
    const i = h("input", "edi" + (opts.mono ? " mono" : ""));
    i.type = "text";
    i.value = value;
    if (opts.placeholder) i.placeholder = opts.placeholder;
    if (opts.max) i.maxLength = opts.max;
    i.addEventListener("input", () => set(i.value));
    return i;
  }

  function targetList(): HTMLElement {
    const box = h("div", "asg-where");
    const q = textIn(st.q, (v) => { st.q = v; drawList(); }, { placeholder: "Search stations and zones…" });
    const list = h("div", "asg-list");
    list.setAttribute("role", "listbox");
    box.append(q, list);
    const zoneOrder = [...groups, ...(inRepo.some((s) => !s.group) ? [""] : [])];
    function opt(label: string, sub: string, color: string | undefined, on: boolean, pickIt: () => void, isNew = false): HTMLElement {
      const b = button("asg-opt" + (on ? " on" : "") + (isNew ? " new" : ""), "", pickIt);
      b.setAttribute("role", "option");
      b.setAttribute("aria-selected", String(on));
      const sw = h("i", "asg-sw");
      if (color) sw.style.background = color;
      b.append(sw, h("span", "asg-n", label), h("span", "asg-s", sub));
      return b;
    }
    function drawList(): void {
      list.replaceChildren();
      const needle = st.q.trim().toLowerCase();
      const hit = (...xs: string[]) => !needle || xs.some((x) => x.toLowerCase().includes(needle));
      for (const z of zoneOrder) {
        const zl = z || "No zone";
        for (const s of inRepo.filter((x) => (x.group ?? "") === z)) {
          if (!hit(s.name, s.id, zl)) continue;
          const on = st.to?.kind === "station" && st.to.id === s.id;
          list.append(opt(s.name, `${zl} · ${s.id}`, c.colorOf(s.id) ?? zoneColor(z), on, () => { st.to = { kind: "station", id: s.id }; refresh(); }));
        }
        if (hit(zl, "new station")) {
          const on = st.to?.kind === "new" && !st.to.fresh && st.to.group === z;
          const color = zoneColor(z);
          list.append(opt(`+ New station in ${zl}`, "owns just these", color, on, () => { st.to = { kind: "new", group: z, fresh: false }; refresh(); }, true));
        }
      }
      if (hit("new zone", "new station")) {
        const on = st.to?.kind === "new" && st.to.fresh;
        list.append(opt("+ New station in a new zone", "", undefined, on, () => { st.to = { kind: "new", group: "", fresh: true }; refresh(); }, true));
      }
      if (!list.childElementCount) list.append(h("div", "asg-empty", "Nothing matches."));
    }
    drawList();
    return box;
  }

  function previewBox(): HTMLElement {
    const box = h("div", "asg-prev");
    const head = h("div", "asg-prev-h");
    head.append(h("span", "edl", "Change to .diffora/stations.yaml"));
    box.append(head);
    if (!st.to) { box.append(h("div", "asg-hint", "Pick where these files belong to see the change.")); return box; }
    if (pending && !preview) { box.append(h("div", "asg-hint", "Checking…")); return box; }
    if (!preview) { box.append(h("div", "asg-hint", "Give the new station a name and an id.")); return box; }
    if (preview.error) { box.append(h("div", "asg-err", preview.error)); return box; }
    const pre = h("pre", "asg-diff" + (pending ? " stale" : ""));
    for (const d of preview.diff ?? []) {
      const line = h("span", d.op === "+" ? "a" : d.op === "-" ? "r" : "c", `${d.op === " " ? " " : d.op} ${d.text}\n`);
      pre.append(line);
    }
    box.append(pre);
    for (const w of preview.warnings ?? []) box.append(h("div", "asg-warn", w));
    return box;
  }

  function draw(): void {
    const scrolled = card.querySelector(".edbody")?.scrollTop ?? 0;
    const focused = document.activeElement instanceof HTMLInputElement && card.contains(document.activeElement) ? document.activeElement.dataset.k : undefined;
    card.replaceChildren();
    const head = h("div", "edh-bar");
    const t = h("div", "asg-title");
    t.append(h("h2", "edt", "Give an owner"), h("span", "asg-files", many ? `${c.paths.length} unowned files: ${c.paths.slice(0, 2).join(", ")}${c.paths.length > 2 ? ", …" : ""}` : c.paths[0] ?? ""));
    head.append(t, h("span", "grow"), button("btn ghost", "Cancel", close));
    const body = h("div", "edbody");
    const what = field("What", seg());
    if (st.scope === "pattern") {
      const p = textIn(st.pattern, (v) => { st.pattern = v; refresh(); }, { mono: true, placeholder: "scripts/** or several, comma-separated" });
      p.dataset.k = "pattern";
      what.append(p);
    }
    body.append(what, field("Where", targetList()));
    if (st.to?.kind === "new") {
      const nm = textIn(st.name, (v) => { st.name = v; if (!st.idTouched) { st.id = freeId(slugOf(v)); idIn.value = st.id; } refresh(); }, { max: 28, placeholder: "e.g. Scripts" });
      nm.dataset.k = "name";
      const idIn = textIn(st.id, (v) => { st.id = v; st.idTouched = true; refresh(); }, { mono: true, max: 40 });
      idIn.dataset.k = "id";
      const row = h("div", "asg-row");
      row.append(field("Station name", nm), field("Id", idIn));
      if (st.to.fresh) {
        const zn = textIn(st.zone, (v) => { st.zone = v; refresh(); }, { max: 28, placeholder: "e.g. Tooling" });
        zn.dataset.k = "zone";
        row.append(field("New zone", zn));
      }
      body.append(row);
    }
    body.append(previewBox());
    const foot = h("div", "edfoot");
    const where = preview && !preview.error ? (preview.tracked ? "Saves into your working tree; git tracks the file, so commit it to share." : "Saves on this machine only: git does not track the station file.") : "Saves into .diffora/stations.yaml where it is; nothing is committed or pushed.";
    foot.append(h("span", "ednote", where), h("span", "grow"));
    const ok = !!preview && !preview.error && !pending && !saving;
    const save = button("btn primary", saving ? "Saving…" : "Give owner", () => void commit());
    save.disabled = !ok;
    foot.append(save);
    card.append(head, body, foot);
    const nb = card.querySelector(".edbody");
    if (nb) nb.scrollTop = scrolled;
    if (focused) {
      const back = card.querySelector<HTMLInputElement>(`input[data-k="${focused}"]`);
      if (back) { back.focus(); back.setSelectionRange(back.value.length, back.value.length); }
    }
  }

  async function commit(): Promise<void> {
    saving = true;
    draw();
    const r = await send(false);
    saving = false;
    if (r.error !== undefined && r.ok !== true) { preview = { error: r.error || "Could not save." }; draw(); return; }
    const what = st.scope === "files" ? (many ? `${c.paths.length} files` : c.paths[0]!) : files().join(", ");
    const kept = r.tracked ? "in your working tree (commit it to share)" : "on this machine only";
    rememberNote({ text: `${what} → ${targetName()}. Saved to .diffora/stations.yaml ${kept}.`, undo: !!r.undo });
    close();
    reloadAfterSave();
  }

  draw();
  if (st.to) refresh();
}

function rememberNote(n: SavedNote): void {
  try { sessionStorage.setItem(NOTE_KEY, JSON.stringify(n)); } catch { /* the note is a nicety */ }
}

/** After a reload from a save: say what was saved, with Undo when the server can put the file back. */
export function showSavedNote(where: { owner: string; repo: string; number: string } | null): void {
  let n: SavedNote | null = null;
  try {
    const raw = sessionStorage.getItem(NOTE_KEY);
    sessionStorage.removeItem(NOTE_KEY);
    n = raw ? (JSON.parse(raw) as SavedNote) : null;
  } catch { n = null; }
  if (!n?.text) return;
  const t = h("div", "asg-toast");
  t.setAttribute("role", "status");
  t.append(h("span", "asg-ok", "✓"), h("span", "asg-tt", n.text));
  if (n.undo && where) {
    t.append(button("asg-undo", "Undo", async () => {
      try {
        const res = await fetch(`/api/edit/undo/${where.owner}/${where.repo}/${where.number}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
        if (!res.ok) throw new Error();
        rememberNote({ text: "Undone: the station file is back as it was.", undo: false });
        reloadAfterSave();
      } catch {
        t.querySelector(".asg-tt")!.textContent = "Could not undo: is `diffora view -edit` still running?";
      }
    }));
  }
  t.append(button("asg-x", "×", () => t.remove()));
  t.querySelector<HTMLButtonElement>(".asg-x")!.setAttribute("aria-label", "Dismiss");
  document.body.append(t);
  window.setTimeout(() => t.classList.add("in"), 20);
  window.setTimeout(() => { t.classList.remove("in"); window.setTimeout(() => t.remove(), 300); }, 9000);
}
