// The author's editor: a window over the page with two tabs. "Description" edits
// the review (summary, key changes, risks, decisions, recommendation, route);
// "Diagram" edits the map (station names, zones, lines, which station owns a
// file). Saving writes into the repo's .diffora files through the server that
// opened the page, which then builds the page again from them. Text is set with
// textContent only.

import type { Decision, EdgeData, Recommendation, Report, Risk, Story } from "./types.ts";

export interface EditorCtx {
  report: Report;
  /** Where the page was opened from, as /owner/repo/pull/number. */
  where: { owner: string; repo: string; number: string };
  /** Called when a save went through: the page is stale and should be opened again. */
  onSaved(): void;
  /** The stations the Changed view draws. Absent when the report has no file graph to cut by. */
  changedIds?: Set<string>;
  /** Which form to open on. */
  start?: { tab?: "description" | "diagram"; sub?: "summary" | "route"; scope?: "changed" | "full" };
}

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

const TRASH = '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M4 7h16M10 11v6M14 11v6M6 7l1 12a2 2 0 0 0 2 2h6a2 2 0 0 0 2-2l1-12M9 7V4h6v3"/></svg>';

/** A button that is only an icon: the words are its tooltip and its name for a screen reader. */
function iconButton(label: string, onClick: () => void): HTMLButtonElement {
  const b = button("edx edicon", "", onClick);
  b.innerHTML = TRASH; // constant markup, no report data
  b.title = label;
  b.setAttribute("aria-label", label);
  return b;
}

function field(label: string, control: HTMLElement, hint = ""): HTMLElement {
  const f = h("label", "edf");
  f.append(h("span", "edl", label), control);
  if (hint) f.append(h("span", "edh", hint));
  return f;
}

function input(value: string, set: (v: string) => void, opts: { max?: number; list?: string; mono?: boolean } = {}): HTMLInputElement {
  const i = h("input", "edi" + (opts.mono ? " mono" : ""));
  i.type = "text";
  i.value = value;
  if (opts.max) i.maxLength = opts.max;
  if (opts.list) i.setAttribute("list", opts.list);
  i.addEventListener("input", () => set(i.value));
  return i;
}

function area(value: string, set: (v: string) => void, rows = 3): HTMLTextAreaElement {
  const a = h("textarea", "edi");
  a.rows = rows;
  a.value = value;
  a.addEventListener("input", () => set(a.value));
  return a;
}

function select(value: string, options: [string, string][], set: (v: string) => void): HTMLSelectElement {
  const s = h("select", "edi");
  for (const [v, t] of options) {
    const o = h("option", "", t);
    o.value = v;
    s.append(o);
  }
  s.value = value;
  s.addEventListener("change", () => set(s.value));
  return s;
}

/** A small group of buttons, one of them on. Choosing one redraws the form. */
function segOf(draw: () => void) {
  return function seg<T extends string>(label: string, value: T, options: [T, string][], set: (v: T) => void): HTMLElement {
    const g = h("div", "edseg");
    g.setAttribute("role", "group");
    g.setAttribute("aria-label", label);
    for (const [v, text] of options) {
      const b = button("edsegb" + (v === value ? " on" : ""), text, () => { set(v); draw(); });
      b.setAttribute("aria-pressed", String(v === value));
      g.append(b);
    }
    return g;
  };
}

interface Draft {
  summary: string;
  keyChanges: string[];
  risks: Risk[];
  decisions: Decision[];
  rec: { on: boolean; verdict: Recommendation["verdict"]; reason: string };
  stories: Story[];
}

/** A review shows at most this many risks; more is too much to read. The server keeps the same limit. */
const MAX_RISKS = 3;
const VERDICTS: [string, string][] = [["approve", "Looks fine to approve"], ["discuss", "Discuss before approving"], ["changes", "Needs changes"]];

export function openEditor(c: EditorCtx): void {
  const r = c.report;
  const changed = [...r.stations.flatMap((s) => s.changes), ...r.unowned].map((x) => x.path).sort();
  const draft: Draft = {
    summary: r.review?.summary ?? "",
    keyChanges: [...(r.review?.keyChanges ?? [])],
    risks: (r.review?.risks ?? []).map((x) => ({ ...x })),
    decisions: (r.review?.decisions ?? []).map((x) => ({ ...x })),
    rec: { on: !!r.review?.recommendation, verdict: r.review?.recommendation?.verdict ?? "discuss", reason: r.review?.recommendation?.reason ?? "" },
    stories: (r.stories ?? []).map((s) => ({ ...s, files: [...s.files] })),
  };

  // The map as it is in the station file (lines the code has but the file lacks are not the author's to edit here).
  const stations: St[] = r.stations.map((s) => ({ id: s.id, name: s.name, group: s.group ?? "", outside: s.outside }));
  const addForm = { name: "", id: "", idTouched: false, group: "", outside: true, globs: "" };
  const edges = r.edges.filter((e) => !e.gap && !e.count).map((e) => ({ from: e.from, to: e.to, label: e.label ?? "" }));
  const was = { names: new Map(stations.map((s) => [s.id, s.name])), groups: new Map(stations.map((s) => [s.id, s.group])), edges: new Map(edges.map((e) => [e.from + "\u0000" + e.to, e.label])) };
  const moves: Move[] = [];
  let wasReview = reviewBody(draft);

  const root = h("div", "edm");
  const card = h("div", "edc");
  card.setAttribute("role", "dialog");
  card.setAttribute("aria-modal", "true");
  card.setAttribute("aria-label", "Edit the review");
  root.append(card);
  document.body.append(root);

  const seg = segOf(() => { error = ""; const bd = card.querySelector(".edbody"); if (bd) bd.scrollTop = 0; draw(); });
  let tab: "description" | "diagram" = c.start?.tab ?? "description";
  let dsub: "summary" | "route" = c.start?.sub ?? "summary";
  let gscope: "changed" | "full" = c.changedIds ? c.start?.scope ?? "changed" : "full";
  let gsub: "stations" | "lines" = "stations";
  /** A station is in the form being edited: always in Full, and in Changed when the Changed view draws it (or it is new). */
  const inScope = (id: string): boolean => gscope === "full" || !c.changedIds || c.changedIds.has(id) || !!stations.find((s) => s.id === id)?.isNew;
  let busy = false;
  let error = "";
  const close = (): void => { root.remove(); window.removeEventListener("keydown", onKey); };
  const onKey = (e: KeyboardEvent): void => { if (e.key === "Escape" && !busy) close(); };
  window.addEventListener("keydown", onKey);
  root.addEventListener("mousedown", (e) => { if (e.target === root && !busy) close(); });

  function draw(): void {
    const scrolled = card.querySelector(".edbody")?.scrollTop ?? 0; // redrawing must not throw the author back to the top
    card.replaceChildren();
    const head = h("div", "edh-bar");
    head.append(h("h2", "edt", "Edit"));
    const tabs = h("div", "edtabs");
    for (const [id, label] of [["description", "Description"], ["diagram", "Diagram"]] as const) {
      const b = button("edtab" + (tab === id ? " on" : ""), label, () => { tab = id; error = ""; const bd = card.querySelector(".edbody"); if (bd) bd.scrollTop = 0; draw(); });
      tabs.append(b);
    }
    head.append(tabs, h("span", "grow"), button("btn ghost", "Cancel", close));
    const sub = h("div", "edsub-bar");
    if (tab === "description") {
      sub.append(seg("Form", dsub, [["summary", "AI Summary"], ["route", "Route"]], (v) => { dsub = v; }));
    } else {
      if (c.changedIds) sub.append(seg("Scope", gscope, [["changed", "Changed"], ["full", "Full architecture"]], (v) => { gscope = v; }));
      sub.append(seg("Form", gsub, [["stations", "Stations"], ["lines", "Lines"]], (v) => { gsub = v; }));
    }
    const body = h("div", "edbody");
    if (tab === "description") (dsub === "summary" ? summaryForm : routeForm)(body);
    else (gsub === "stations" ? stationsForm : linesForm)(body);
    const foot = h("div", "edfoot");
    const note = h("span", "ednote", error || "Saves both tabs: the description into the repo's .diffora/reviews file for this commit, the diagram into .diffora/stations.yaml, keeping its comments.");
    if (error) note.classList.add("bad");
    const save = button("btn primary", busy ? "Saving…" : "Save", () => void commit());
    save.disabled = busy;
    foot.append(note, h("span", "grow"), save);
    card.append(head, sub, body, foot);
    const nb = card.querySelector(".edbody");
    if (nb) nb.scrollTop = scrolled;
    if (busy) card.append(h("div", "edbusy", ""));
    if (busy) card.querySelector(".edbusy")!.append(h("div", "ospin"));
  }

  // ---- Description
  function summaryForm(body: HTMLElement): void {
    body.append(field("What this PR does", area(draft.summary, (v) => { draft.summary = v; }, 5)));

    const keys = h("div", "edlist");
    const drawKeys = (): void => {
      keys.replaceChildren();
      draft.keyChanges.forEach((k, i) => {
        const row = h("div", "edrow");
        row.append(input(k, (v) => { draft.keyChanges[i] = v; }), button("edx", "Remove", () => { draft.keyChanges.splice(i, 1); drawKeys(); }));
        keys.append(row);
      });
      keys.append(button("btn ghost", "+ Add a key change", () => { draft.keyChanges.push(""); drawKeys(); }));
    };
    drawKeys();
    body.append(field("Key changes", keys));

    const pinOptions = changed.map((p): [string, string] => [p, p]);
    const risks = h("div", "edlist");
    const drawRisks = (): void => {
      risks.replaceChildren();
      draft.risks.forEach((k, i) => {
        const card = h("div", "edcard");
        const pin = select(pinOf(k.at, changed), pinOptions, (v) => { k.at = v; k.path = v; });
        card.append(field("Title", input(k.title, (v) => { k.title = v; })), field("What to look at", area(k.text, (v) => { k.text = v; }, 3)), field("Where", pin, k.at && k.at !== k.path ? "Pinned at " + k.at + " until you pick a file" : ""), button("btn edrm", "Remove this risk", () => { draft.risks.splice(i, 1); drawRisks(); }));
        risks.append(card);
      });
      if (draft.risks.length < MAX_RISKS) risks.append(button("btn ghost", "+ Add a risk", () => { const p = changed[0] ?? ""; draft.risks.push({ title: "", text: "", at: p, path: p, source: "the author" }); drawRisks(); }));
      else risks.append(h("span", "edh", "A review shows at most " + MAX_RISKS + " risks: remove one to add another."));
    };
    drawRisks();
    body.append(field("Risks", risks));

    const decs = h("div", "edlist");
    const drawDecs = (): void => {
      decs.replaceChildren();
      draft.decisions.forEach((k, i) => {
        const card = h("div", "edcard");
        const pin = select(pinOf(k.at, changed), pinOptions, (v) => { k.at = v; k.path = v; });
        card.append(field("Question", input(k.question, (v) => { k.question = v; })), field("Context", area(k.context, (v) => { k.context = v; }, 3)), field("Where", pin), button("btn edrm", "Remove this decision", () => { draft.decisions.splice(i, 1); drawDecs(); }));
        decs.append(card);
      });
      decs.append(button("btn ghost", "+ Add a decision", () => { const p = changed[0] ?? ""; draft.decisions.push({ question: "", context: "", at: p, path: p, source: "the author" }); drawDecs(); }));
    };
    drawDecs();
    body.append(field("Decisions", decs));

    const rec = h("div", "edcard");
    const on = h("input") as HTMLInputElement;
    on.type = "checkbox";
    on.checked = draft.rec.on;
    const sub = h("div", "edsub");
    const drawRec = (): void => {
      sub.replaceChildren();
      sub.hidden = !draft.rec.on;
      sub.append(field("Verdict", select(draft.rec.verdict, VERDICTS, (v) => { draft.rec.verdict = v as Recommendation["verdict"]; })), field("Why", area(draft.rec.reason, (v) => { draft.rec.reason = v; }, 3)));
    };
    on.addEventListener("change", () => { draft.rec.on = on.checked; drawRec(); });
    const lab = h("label", "edck");
    lab.append(on, h("span", "", "Give a recommendation"));
    rec.append(lab, sub);
    drawRec();
    body.append(field("Recommendation", rec));

  }

  function routeForm(body: HTMLElement): void {
    const route = h("div", "edlist");
    const drawRoute = (): void => {
      route.replaceChildren();
      draft.stories.forEach((s, i) => {
        const card = h("div", "edcard");
        const bar = h("div", "edrow");
        bar.append(h("span", "edn", `Stop ${i + 1}`), h("span", "grow"),
          Object.assign(button("edx", "Up", () => { if (i > 0) { [draft.stories[i - 1], draft.stories[i]] = [draft.stories[i]!, draft.stories[i - 1]!]; drawRoute(); } }), { disabled: i === 0 }),
          Object.assign(button("edx", "Down", () => { if (i < draft.stories.length - 1) { [draft.stories[i + 1], draft.stories[i]] = [draft.stories[i]!, draft.stories[i + 1]!]; drawRoute(); } }), { disabled: i === draft.stories.length - 1 }),
          button("edx", "Remove", () => { draft.stories.splice(i, 1); drawRoute(); }));
        const chips = h("div", "edchips");
        const drawChips = (): void => {
          chips.replaceChildren();
          for (const f of s.files) {
            const chip = h("span", "edchip");
            chip.append(h("span", "", f.slice(f.lastIndexOf("/") + 1)), button("edx", "×", () => { s.files = s.files.filter((x) => x !== f); drawChips(); }));
            chip.title = f;
            chips.append(chip);
          }
          const rest = changed.filter((p) => !s.files.includes(p));
          if (rest.length) {
            const add = select("", [["", "+ Add a file…"], ...rest.map((p): [string, string] => [p, p])], (v) => { if (v) { s.files = [...s.files, v]; drawChips(); } });
            add.className = "edi edadd";
            chips.append(add);
          }
        };
        drawChips();
        card.append(bar, field("Title", input(s.title, (v) => { s.title = v; })), field("Why this step", area(s.why, (v) => { s.why = v; }, 3)), field("Files", chips));
        route.append(card);
      });
      route.append(button("btn ghost", "+ Add a stop", () => { draft.stories.push({ title: "", why: "", files: changed.slice(0, 1) }); drawRoute(); }));
    };
    drawRoute();
    body.append(field("Review route", route, "The steps a reviewer is walked through, in order."));
  }

  // ---- Diagram
  /** The stations the form on screen works with: those the chosen scope draws. */
  const scopedIds = (): [string, string][] => stations.filter((s) => inScope(s.id)).map((s) => [s.id, s.name || s.id]);

  function stationsForm(body: HTMLElement): void {
    const st = h("div", "edgrid");
    st.append(h("span", "edl", "Station"), h("span", "edl", "Name"), h("span", "edl", "Zone"), h("span"));
    for (const s of stations.filter((s) => inScope(s.id))) {
      const row: HTMLElement[] = [h("span", "edid" + (s.isNew ? " new" : ""), s.id), input(s.name, (v) => { s.name = v; }, { max: 28 }), zonePicker(s.group, (v) => { s.group = v; })];
      row.push(s.isNew ? iconButton("Remove the new station " + s.id, () => removeNew(s.id)) : h("span"));
      st.append(...row);
    }
    body.append(field("Stations and zones", st, "Stations with the same zone are drawn together. Names and zones are up to 28 characters."));

    // A new station: a part of the system that the station file does not have yet.
    const form = h("div", "edcard");
    const nameIn = input(addForm.name, (v) => {
      addForm.name = v;
      if (!addForm.idTouched) { addForm.id = slugOf(v); idIn.value = addForm.id; }
    }, { max: 28 });
    nameIn.placeholder = "e.g. Billing";
    const idIn = input(addForm.id, (v) => { addForm.id = v; addForm.idTouched = true; }, { max: 40, mono: true });
    idIn.placeholder = "billing";
    const kind = select(addForm.outside ? "outside" : "inside", [["outside", "Outside the repo: a service it uses, such as Stripe"], ["inside", "Inside the repo: it owns files"]], (v) => { addForm.outside = v === "outside"; draw(); });
    const globs = area(addForm.globs, (v) => { addForm.globs = v; }, 3);
    globs.placeholder = "src/billing/**\nsrc/billing.py";
    form.append(field("Name", nameIn), field("Id", idIn, "Lower-case letters, digits and dashes. It is what lines refer to."), field("Zone", zonePicker(addForm.group, (v) => { addForm.group = v; })), field("Kind", kind));
    if (!addForm.outside) form.append(field("Files it owns", globs, "One pattern per line. They must match files, and no file may belong to another station: the station file has no way to share one."));
    form.append(button("btn", "Add station", () => {
      const id = addForm.id.trim(), name = addForm.name.trim();
      const files = addForm.globs.split("\n").map((x) => x.trim()).filter(Boolean);
      if (!name) error = "Give the station a name.";
      else if (!/^[a-z0-9][a-z0-9-]*$/.test(id) || id.length > 40) error = "The id can only have lower-case letters, digits and dashes.";
      else if (stations.some((s) => s.id === id)) error = "There is already a station called " + id + ".";
      else if (!addForm.outside && !files.length) error = "A station inside the repo needs at least one file pattern.";
      else {
        stations.push({ id, name, group: addForm.group.trim(), outside: addForm.outside, isNew: true, globs: addForm.outside ? [] : files });
        Object.assign(addForm, { name: "", id: "", idTouched: false, globs: "" });
        error = "";
      }
      draw();
    }));
    body.append(field("Add a station", form, "A zone exists once a station is in it: pick New zone in the Zone list to start one."));

    const ids = scopedIds();
    const mv = h("div", "edlist");
    const drawMoves = (): void => {
      mv.replaceChildren();
      moves.forEach((m, i) => {
        const row = h("div", "edrow");
        row.append(h("span", "edid", m.path), h("span", "edarrow", "→"), h("span", "edid", m.to), button("edx", "Remove", () => { moves.splice(i, 1); drawMoves(); }));
        mv.append(row);
      });
      const row = h("div", "edrow");
      let path = "", to = ids.find((x) => !stations.find((s) => s.id === x[0])?.outside)?.[0] ?? "";
      const p = input("", (v) => { path = v.trim(); }, { mono: true, list: "ed-files" });
      p.placeholder = "path of a file, as listed in the station file";
      row.append(p, h("span", "edarrow", "→"), select(to, ids.filter((x) => !stations.find((s) => s.id === x[0])?.outside), (v) => { to = v; }),
        button("btn", "Move file", () => { if (path) { moves.push({ path, to }); error = ""; drawMoves(); } }));
      mv.append(row);
      const fl = h("datalist");
      fl.id = "ed-files";
      for (const f of changed) { const o = h("option"); o.value = f; fl.append(o); }
      mv.append(fl);
    };
    drawMoves();
    body.append(field("Move a file", mv, "Works for a file the station file lists by name. A file claimed through a folder pattern (src/**) can't be left out of it, so split the pattern in the file first."));
  }

  function linesForm(body: HTMLElement): void {
    const ids = scopedIds();
    const lines = h("div", "edlist");
    const drawLines = (): void => {
      lines.replaceChildren();
      edges.forEach((e, i) => {
        if (!inScope(e.from) || !inScope(e.to)) return;
        const row = h("div", "edrow edline");
        const fixed = was.edges.has(e.from + "\u0000" + e.to);
        row.append(h("span", "edid", e.from), h("span", "edarrow", "→"), h("span", "edid", e.to), input(e.label, (v) => { e.label = v; }, { max: 30 }), iconButton("Remove the line from " + e.from + " to " + e.to, () => { edges.splice(i, 1); drawLines(); }));
        if (!fixed) row.classList.add("new");
        lines.append(row);
      });
      const add = h("div", "edrow edline");
      let from = ids[0]?.[0] ?? "", to = ids[1]?.[0] ?? "", label = "";
      add.append(select(from, ids, (v) => { from = v; }), h("span", "edarrow", "→"), select(to, ids, (v) => { to = v; }), input("", (v) => { label = v; }, { max: 30 }),
        button("btn", "Add line", () => {
          if (from === to) { error = "A line needs two different stations."; draw(); return; }
          if (edges.some((e) => e.from === from && e.to === to)) { error = "There is already a line between those two stations."; draw(); return; }
          edges.push({ from, to, label });
          error = "";
          drawLines();
        }));
      add.querySelector("input")!.placeholder = "what it does (optional)";
      lines.append(add);
    };
    drawLines();
    body.append(field("Lines", lines, "An arrow points the way work moves. One line per pair of stations."));
  }

  function removeNew(id: string): void {
    const at = stations.findIndex((s) => s.id === id);
    if (at >= 0) stations.splice(at, 1);
    for (let i = edges.length - 1; i >= 0; i--) if (edges[i]!.from === id || edges[i]!.to === id) edges.splice(i, 1);
    for (let i = moves.length - 1; i >= 0; i--) if (moves[i]!.to === id) moves.splice(i, 1);
    draw();
  }

  /** The zones now on the map, in the order they first appear. */
  const zonesNow = (): string[] => [...new Set(stations.map((s) => s.group).filter(Boolean))];

  /** A drop-down of the zones there are, with "New zone…" to type a name for one that does not exist yet. */
  function zonePicker(value: string, set: (v: string) => void): HTMLElement {
    const NEW = "\u0000new";
    const wrap = h("div", "edzone");
    const zones = zonesNow();
    const opts: [string, string][] = [["", "No zone"], ...zones.map((z): [string, string] => [z, z]), [NEW, "+ New zone…"]];
    const sel = select(value && !zones.includes(value) ? NEW : value, opts, (v) => {
      if (v !== NEW) { set(v); draw(); return; }
      typing.hidden = false;
      typing.focus();
    });
    const typing = input(value && !zones.includes(value) ? value : "", (v) => { set(v.trim()); }, { max: 28 });
    typing.placeholder = "Name of the new zone";
    typing.hidden = !(value && !zones.includes(value));
    typing.addEventListener("change", () => draw()); // so the other lists offer the new zone too
    wrap.append(sel, typing);
    return wrap;
  }

  // ---- Saving
  async function post(what: "review" | "stations", body: string): Promise<string | null> {
    const res = await fetch(`/api/edit/${what}/${c.where.owner}/${c.where.repo}/${c.where.number}`, { method: "POST", headers: { "Content-Type": "application/json" }, body });
    if (res.ok) return null;
    try { return ((await res.json()) as { error?: string }).error ?? "The server refused the edit."; } catch { return "The server refused the edit."; }
  }

  function reviewBody(d: Draft): string {
    const review = {
      summary: d.summary.trim(),
      keyChanges: d.keyChanges.map((k) => k.trim()).filter(Boolean),
      risks: d.risks.filter((k) => k.title.trim() || k.text.trim()).map((k) => ({ ...k, title: k.title.trim(), text: k.text.trim(), source: k.source || "the author" })),
      decisions: d.decisions.filter((k) => k.question.trim()).map((k) => ({ ...k, question: k.question.trim(), source: k.source || "the author" })),
      recommendation: d.rec.on ? { verdict: d.rec.verdict, reason: d.rec.reason.trim(), source: "the author" } : undefined,
    };
    return JSON.stringify({ stories: d.stories.filter((s) => s.title.trim() && s.files.length), review });
  }

  async function commit(): Promise<void> {
    busy = true;
    error = "";
    draw();
    try {
      let failed: string | null = null;
      const body = reviewBody(draft);
      const ops = mapOps({ stations, was, edges, moves });
      const reviewChanged = body !== wasReview;
      const mapChanged = Object.keys(ops).length > 0;
      if (reviewChanged) failed = await post("review", body);
      if (reviewChanged && !failed) wasReview = body;
      if (!failed && mapChanged) failed = await post("stations", JSON.stringify({ ops }));
      if (!reviewChanged && !mapChanged) failed = "You have not changed anything.";
      busy = false;
      if (failed) { error = failed; draw(); return; }
      root.remove();
      window.removeEventListener("keydown", onKey);
      c.onSaved();
    } catch {
      busy = false;
      error = "Could not reach the server to save.";
      draw();
    }
  }

  draw();
}

type St = { id: string; name: string; group: string; outside: boolean; isNew?: boolean; globs?: string[] };
type Move = { path: string; to: string };
type Line = { from: string; to: string; label: string };
type Was = { names: Map<string, string>; groups: Map<string, string>; edges: Map<string, string> };

export function mapOps(m: { stations: St[]; was: Was; edges: Line[]; moves: Move[] }): Record<string, unknown[]> {
  const ops: Record<string, unknown[]> = { addStation: [], rename: [], regroup: [], addEdge: [], removeEdge: [], relabel: [], move: [] };
  for (const s of m.stations) {
    if (s.isNew) { ops.addStation!.push({ id: s.id, name: s.name.trim(), group: s.group.trim(), files: s.globs ?? [] }); continue; }
    if (s.name.trim() && s.name !== m.was.names.get(s.id)) ops.rename!.push({ id: s.id, name: s.name });
    if (s.group.trim() !== (m.was.groups.get(s.id) ?? "")) ops.regroup!.push({ id: s.id, group: s.group.trim() });
  }
  const now = new Map(m.edges.map((e) => [e.from + "\u0000" + e.to, e]));
  for (const [k, label] of m.was.edges) {
    const [from, to] = k.split("\u0000") as [string, string];
    const e = now.get(k);
    if (!e) ops.removeEdge!.push({ from, to });
    else if (e.label !== label) ops.relabel!.push({ from, to, label: e.label });
  }
  for (const [k, e] of now) if (!m.was.edges.has(k)) ops.addEdge!.push({ from: e.from, to: e.to, label: e.label });
  for (const mv of m.moves) ops.move!.push(mv);
  for (const k of Object.keys(ops)) if (!ops[k]!.length) delete ops[k];
  return ops;
}

/** An id from a name: "Billing & Invoices" becomes "billing-invoices". */
function slugOf(name: string): string {
  return name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 40);
}

/** The file a pin points at ("fn:path#name", "path:12" or "path"), when it is one of the changed files. */
function pinOf(at: string, files: string[]): string {
  const m = /^(?:fn:)?([^#:]+)/.exec(at);
  const p = m?.[1] ?? "";
  return files.includes(p) ? p : files[0] ?? "";
}

export type { Story, EdgeData };
