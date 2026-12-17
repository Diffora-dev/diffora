// GitHub-flavoured markdown for comments, safely. Comment text comes from other people, so it is
// never put in the page as HTML. It goes in two steps:
//
//   1. `toHtml` turns markdown into an HTML string (text is escaped; the raw HTML a comment may carry,
//      like Vercel's bot table, passes through untouched).
//   2. `render` parses that string in an inert document (nothing runs, nothing loads) and rebuilds
//      it node by node with createElement, keeping only the tags and attributes in the lists below.
//      Anything else is unwrapped or dropped. Step 2 is what makes it safe; step 1 is only formatting.
//
// Covers what comments use: headings, emphasis, strike, code and fenced code, links and bare URLs,
// images, quotes, lists (nested, task lists), tables, rules, line breaks and inline HTML.
// Hidden like on GitHub: link reference definitions (`[x]: ...`) and HTML comments.

const esc = (s: string): string => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");

const TAG = /<\/?[A-Za-z][A-Za-z0-9-]*(?:\s+[^<>]*?)?\/?>|<!--[\s\S]*?-->/y;
const REF_DEF = /^ {0,3}\[([^\]]+)\]:\s*(\S+)(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*$/;

type Refs = Map<string, string>;

/** Inline markdown to HTML: code spans, HTML tags and links are lifted out first so their text is not formatted. */
function inline(src: string, refs: Refs): string {
  const hold: string[] = [];
  const keep = (html: string): string => `\u0000${hold.push(html) - 1}\u0000`;
  let s = src.replace(/\u0000/g, "");
  // code spans
  s = s.replace(/(`+)([\s\S]*?[^`])\1(?!`)/g, (_m, _t, code: string) => keep(`<code>${esc(code.replace(/^ (.*) $/s, "$1"))}</code>`));
  // inline HTML tags and comments, and <https://autolinks>
  let out = "";
  for (let i = 0; i < s.length; ) {
    if (s[i] === "<") {
      const auto = /^<((?:https?:\/\/|mailto:)[^\s<>]+)>/.exec(s.slice(i));
      if (auto) { out += keep(`<a href="${esc(auto[1]!)}">${esc(auto[1]!)}</a>`); i += auto[0].length; continue; }
      TAG.lastIndex = i;
      const m = TAG.exec(s);
      if (m) { out += keep(m[0].startsWith("<!--") ? "" : m[0]); i += m[0].length; continue; }
    }
    out += s[i++];
  }
  s = esc(out).replace(/\\([\\`*_{}[\]()#+\-.!|~<>])/g, (_m, c: string) => keep(esc(c)));
  // images, then links: [text](url "title"), [text][ref], [ref]
  const url = (u: string): string => u.replace(/^<(.*)>$/, "$1");
  s = s.replace(/!\[([^\]]*)\]\(\s*([^\s)]+)(?:\s+&quot;[^&]*&quot;)?\s*\)/g, (_m, alt: string, u: string) => keep(`<img src="${url(u)}" alt="${alt}">`));
  s = s.replace(/\[([^\]]+)\]\(\s*([^\s)]+)(?:\s+&quot;[^&]*&quot;)?\s*\)/g, (_m, text: string, u: string) => keep(`<a href="${url(u)}">${text}</a>`));
  s = s.replace(/\[([^\]]+)\]\[([^\]]*)\]|\[([^\]]+)\](?!\()/g, (m, t1: string | undefined, r: string | undefined, t2: string | undefined) => {
    const text = t1 ?? t2!;
    const href = refs.get((r || text).toLowerCase());
    return href ? keep(`<a href="${href}">${text}</a>`) : m;
  });
  // bare URLs
  s = s.replace(/(^|[\s(])(https?:\/\/[^\s<]+[^\s<.,;:!?)'"])/g, (_m, pre: string, u: string) => `${pre}${keep(`<a href="${u}">${u}</a>`)}`);
  // emphasis
  s = s.replace(/\*\*(?=\S)([\s\S]*?\S)\*\*/g, "<strong>$1</strong>").replace(/(^|[^\w])__(?=\S)([\s\S]*?\S)__(?!\w)/g, "$1<strong>$2</strong>");
  s = s.replace(/\*(?=\S)([^*]*?\S)\*/g, "<em>$1</em>").replace(/(^|[^\w])_(?=\S)([^_]*?\S)_(?!\w)/g, "$1<em>$2</em>");
  s = s.replace(/~~(?=\S)([\s\S]*?\S)~~/g, "<del>$1</del>");
  // a line break in a comment is a line break
  s = s.replace(/ *\n/g, "<br>");
  const restore = (t: string): string => t.replace(/\u0000(\d+)\u0000/g, (_m, i: string) => restore(hold[Number(i)] ?? ""));
  return restore(s);
}

const BLOCK_HTML = /^ {0,3}<(?:\/?(?:address|article|aside|blockquote|body|br|caption|center|col|colgroup|dd|details|div|dl|dt|fieldset|figcaption|figure|footer|form|h[1-6]|header|hr|html|iframe|img|li|main|nav|ol|p|picture|pre|section|source|summary|table|tbody|td|tfoot|th|thead|tr|ul|a|kbd|sub|sup)\b|!--)/i;
const cells = (row: string): string[] => {
  let r = row.trim();
  if (r.startsWith("|")) r = r.slice(1);
  if (r.endsWith("|") && !r.endsWith("\\|")) r = r.slice(0, -1);
  return r.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
};
const isRule = (l: string): boolean => /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/.test(l);
const bullet = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;

function blocks(lines: string[], refs: Refs): string {
  const out: string[] = [];
  let i = 0;
  const blank = (l: string | undefined): boolean => l === undefined || l.trim() === "";
  while (i < lines.length) {
    const line = lines[i]!;
    if (blank(line)) { i++; continue; }
    // fenced code
    const fence = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/.exec(line);
    if (fence) {
      const f = fence[1]!;
      const body: string[] = [];
      for (i++; i < lines.length && !new RegExp(`^ {0,3}${f[0] === "`" ? "`" : "~"}{${f.length},}\\s*$`).test(lines[i]!); i++) body.push(lines[i]!);
      i++;
      out.push(`<pre><code>${esc(body.join("\n"))}</code></pre>`);
      continue;
    }
    // reference definitions are not shown
    const def = REF_DEF.exec(line);
    if (def) { i++; continue; }
    const head = /^ {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$/.exec(line);
    if (head) { out.push(`<h${head[1]!.length}>${inline(head[2]!, refs)}</h${head[1]!.length}>`); i++; continue; }
    if (isRule(line)) { out.push("<hr>"); i++; continue; }
    // quote
    if (/^ {0,3}>/.test(line)) {
      const q: string[] = [];
      for (; i < lines.length && /^ {0,3}>/.test(lines[i]!); i++) q.push(lines[i]!.replace(/^ {0,3}> ?/, ""));
      out.push(`<blockquote>${blocks(q, refs)}</blockquote>`);
      continue;
    }
    // an HTML comment ends at "-->", and shows nothing
    if (/^ {0,3}<!--/.test(line)) {
      while (i < lines.length && !lines[i]!.includes("-->")) i++;
      i++;
      continue;
    }
    // raw HTML block: runs to the next blank line
    if (BLOCK_HTML.test(line)) {
      const h: string[] = [];
      for (; i < lines.length && !blank(lines[i]); i++) h.push(lines[i]!);
      const html = h.join("\n").replace(/<!--[\s\S]*?-->/g, "").trim();
      if (html) out.push(html);
      continue;
    }
    // table: a header row, then a row of dashes
    if (line.includes("|") && i + 1 < lines.length && /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/.test(lines[i + 1]!) && lines[i + 1]!.includes("-")) {
      const hd = cells(line);
      const al = cells(lines[i + 1]!).map((c) => (c.startsWith(":") && c.endsWith(":") ? "center" : c.endsWith(":") ? "right" : ""));
      i += 2;
      const rows: string[][] = [];
      for (; i < lines.length && !blank(lines[i]) && lines[i]!.includes("|"); i++) rows.push(cells(lines[i]!));
      const td = (tag: string, c: string, k: number): string => `<${tag}${al[k] ? ` align="${al[k]}"` : ""}>${inline(c, refs)}</${tag}>`;
      out.push(`<table><thead><tr>${hd.map((c, k) => td("th", c, k)).join("")}</tr></thead>${rows.length ? `<tbody>${rows.map((r) => `<tr>${hd.map((_h, k) => td("td", r[k] ?? "", k)).join("")}</tr>`).join("")}</tbody>` : ""}</table>`);
      continue;
    }
    // list (nested by indentation)
    const li = bullet.exec(line);
    if (li) {
      const ordered = /\d/.test(li[2]![0]!);
      const base = li[1]!.length;
      const items: string[][] = [];
      for (; i < lines.length; i++) {
        const l = lines[i]!;
        const m = bullet.exec(l);
        if (m && m[1]!.length <= base + 1 && /\d/.test(m[2]![0]!) === ordered) { items.push([m[3]!]); continue; }
        if (blank(l)) { if (!blank(lines[i + 1]) && /^\s{2,}\S/.test(lines[i + 1] ?? "")) { items[items.length - 1]?.push(""); continue; } break; }
        if (/^\s{2,}\S/.test(l) || (!m && items.length && !BLOCK_HTML.test(l) && !/^ {0,3}(#|>|```)/.test(l))) { items[items.length - 1]!.push(l.replace(/^\s{1,4}/, "")); continue; }
        break;
      }
      const render = (it: string[]): string => {
        const task = /^\[([ xX])\]\s+/.exec(it[0]!);
        if (task) it = [it[0]!.slice(task[0].length), ...it.slice(1)];
        const [first, ...rest] = it;
        const nested = rest.length ? blocks(rest, refs) : "";
        return `<li>${task ? `<input type="checkbox" disabled${task[1] !== " " ? " checked" : ""}> ` : ""}${inline(first!, refs)}${nested}</li>`;
      };
      out.push(`<${ordered ? "ol" : "ul"}>${items.map(render).join("")}</${ordered ? "ol" : "ul"}>`);
      continue;
    }
    // paragraph
    const p: string[] = [];
    for (; i < lines.length && !blank(lines[i]) && !(p.length && (/^ {0,3}(#{1,6}\s|>|(`{3,}|~{3,}))/.test(lines[i]!) || isRule(lines[i]!) || bullet.test(lines[i]!) || BLOCK_HTML.test(lines[i]!))); i++) p.push(lines[i]!);
    out.push(`<p>${inline(p.join("\n"), refs)}</p>`);
  }
  return out.join("\n");
}

/** Markdown to an HTML string. Not safe to insert as it is: pass it through `render`. */
export function toHtml(src: string): string {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const refs: Refs = new Map();
  let fenced = false;
  for (const l of lines) {
    if (/^ {0,3}(```|~~~)/.test(l)) fenced = !fenced;
    const m = !fenced ? REF_DEF.exec(l) : null;
    if (m) refs.set(m[1]!.toLowerCase(), esc(m[2]!));
  }
  return blocks(lines, refs);
}

// ---- the safe half

const ALLOW = new Set(["a", "b", "i", "em", "strong", "del", "s", "strike", "u", "code", "pre", "p", "br", "hr", "ul", "ol", "li", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "table", "thead", "tbody", "tfoot", "tr", "th", "td", "img", "sub", "sup", "details", "summary", "kbd", "span", "div", "input"]);
/** Removed with everything inside them. Anything else not in ALLOW is unwrapped: its text stays. */
const DROP = new Set(["script", "style", "iframe", "object", "embed", "form", "textarea", "button", "select", "svg", "math", "link", "meta", "base", "template", "noscript", "title", "head", "source", "audio", "video", "canvas"]);

function safeUrl(raw: string | null, schemes: string[]): string | null {
  if (!raw) return null;
  try {
    const u = new URL(raw.trim());
    return schemes.includes(u.protocol) ? u.href : null;
  } catch {
    return null; // relative or malformed: it would point nowhere useful from here
  }
}
const dim = (v: string | null): string | null => (v && /^\d{1,4}$/.test(v) ? v : null);
const fromGitHub = (src: string): boolean => {
  const host = new URL(src).hostname;
  return host === "github.com" || host.endsWith(".githubusercontent.com");
};
const linkTo = (a: Element, href: string): void => {
  a.setAttribute("href", href);
  a.setAttribute("target", "_blank");
  a.setAttribute("rel", "noopener noreferrer nofollow");
};

function copy(from: Node, into: Node, doc: Document, inLink = false): void {
  for (const n of Array.from(from.childNodes)) {
    if (n.nodeType === 3) { into.appendChild(doc.createTextNode(n.nodeValue ?? "")); continue; }
    if (n.nodeType !== 1) continue; // comments and the rest
    const el = n as Element;
    const tag = el.tagName.toLowerCase();
    if (DROP.has(tag)) continue;
    if (!ALLOW.has(tag)) { copy(el, into, doc, inLink); continue; }
    if (tag === "input") {
      if (el.getAttribute("type") !== "checkbox") continue;
      const c = doc.createElement("input");
      c.type = "checkbox";
      c.disabled = true;
      c.checked = el.hasAttribute("checked");
      into.appendChild(c);
      continue;
    }
    const out = doc.createElement(tag);
    if (tag === "a") {
      const href = safeUrl(el.getAttribute("href"), ["http:", "https:", "mailto:"]);
      if (href) linkTo(out, href);
    } else if (tag === "img") {
      const src = safeUrl(el.getAttribute("src"), ["https:"]);
      const alt = el.getAttribute("alt");
      if (!src) { if (alt) into.appendChild(doc.createTextNode(alt)); continue; }
      if (!fromGitHub(src)) {
        const label = doc.createTextNode(alt || src);
        if (inLink) into.appendChild(label);
        else { const a = doc.createElement("a"); linkTo(a, src); a.appendChild(label); into.appendChild(a); }
        continue;
      }
      out.setAttribute("src", src);
      out.setAttribute("alt", alt ?? "");
      out.setAttribute("referrerpolicy", "no-referrer");
      out.setAttribute("loading", "lazy");
      for (const k of ["width", "height"]) { const v = dim(el.getAttribute(k)); if (v) out.setAttribute(k, v); }
    } else if (tag === "td" || tag === "th") {
      const a = el.getAttribute("align");
      if (a === "left" || a === "center" || a === "right") out.setAttribute("align", a);
    } else if (tag === "details" && el.hasAttribute("open")) {
      out.setAttribute("open", "");
    }
    copy(el, out, doc, inLink || tag === "a");
    into.appendChild(out);
  }
}

/** Markdown (with the raw HTML GitHub allows) as safe, ready-to-insert nodes. */
export function render(src: string, doc: Document = document): DocumentFragment {
  const parsed = new DOMParser().parseFromString(`<!doctype html><html><body>${toHtml(src)}`, "text/html");
  const frag = doc.createDocumentFragment();
  copy(parsed.body, frag, doc);
  return frag;
}
