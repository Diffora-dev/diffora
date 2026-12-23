import assert from "node:assert/strict";
import test from "node:test";
import { DOMParser } from "linkedom";
import { render, toHtml } from "../src/markdown.ts";

test("markdown: the usual inline formatting", () => {
  assert.equal(toHtml("a **b** *c* ~~d~~ `e<f>`"), "<p>a <strong>b</strong> <em>c</em> <del>d</del> <code>e&lt;f&gt;</code></p>");
  assert.equal(toHtml("one\ntwo"), "<p>one<br>two</p>", "a line break in a comment is a line break");
  assert.equal(toHtml("snake_case_name and 2*3*4"), "<p>snake_case_name and 2<em>3</em>4</p>");
});

test("markdown: text is escaped, so a comment cannot start a tag by accident", () => {
  assert.equal(toHtml("1 < 2 && 3 > 2"), "<p>1 &lt; 2 &amp;&amp; 3 &gt; 2</p>");
  assert.equal(toHtml("`<script>`"), "<p><code>&lt;script&gt;</code></p>");
});

test("markdown: links, images, bare URLs and reference links", () => {
  assert.equal(toHtml("[x](https://a.test/p?q=1&r=2)"), '<p><a href="https://a.test/p?q=1&amp;r=2">x</a></p>');
  assert.equal(toHtml("![Ready](https://a.test/r.svg)"), '<p><img src="https://a.test/r.svg" alt="Ready"></p>');
  assert.equal(toHtml("see https://a.test/x."), '<p>see <a href="https://a.test/x">https://a.test/x</a>.</p>');
  assert.equal(toHtml("[x][r]\n\n[r]: https://a.test"), '<p><a href="https://a.test">x</a></p>', "the definition itself is hidden");
  assert.equal(toHtml("[![b](https://a.test/b.svg)](https://a.test)"), '<p><a href="https://a.test"><img src="https://a.test/b.svg" alt="b"></a></p>', "a badge keeps its image");
  assert.equal(toHtml("`a\u00000\u0000`"), "<p><code>a0</code></p>", "a comment cannot fake a placeholder");
  assert.equal(toHtml("[x]\n\n[x]: \u00000\u0000"), '<p><a href="0">x</a></p>', "nor through a reference link target");
});

test("markdown: link reference definitions are hidden, like the [vc]: line Vercel's bot starts with", () => {
  assert.equal(toHtml("[vc]: #sA0Vh1AXbM=:eyJpc01v\nhello"), "<p>hello</p>");
});

test("markdown: code fences keep their text as it is", () => {
  assert.equal(toHtml("```py\na = *b*\n<x>\n```"), "<pre><code>a = *b*\n&lt;x&gt;</code></pre>");
});

test("markdown: headings, rules, quotes", () => {
  assert.equal(toHtml("## Title ##\n---\n> quoted\n> more"), "<h2>Title</h2>\n<hr>\n<blockquote><p>quoted<br>more</p></blockquote>");
});

test("markdown: lists, nested lists and task lists", () => {
  assert.equal(toHtml("- a\n- b\n  - c\n1. x"), "<ul><li>a</li><li>b<ul><li>c</li></ul></li></ul>\n<ol><li>x</li></ol>");
  assert.match(toHtml("- [x] done\n- [ ] todo"), /<input type="checkbox" disabled checked> done.*<input type="checkbox" disabled> todo/s);
});

test("markdown: a table with inline markdown and HTML in its cells", () => {
  const html = toHtml("| A | B |\n| :--- | ---: |\n| **x** | <a href=\"https://a.test\">y</a> |");
  assert.match(html, /<table><thead><tr><th>A<\/th><th align="right">B<\/th><\/tr><\/thead>/);
  assert.match(html, /<td><strong>x<\/strong><\/td><td align="right"><a href="https:\/\/a.test">y<\/a><\/td>/);
});

test("markdown: raw HTML blocks pass through to the sanitizer, comments do not", () => {
  const html = toHtml('<a href="https://a.test"><picture><img src="https://a.test/i.svg"></picture></a>\n\n<!-- hidden -->\nafter');
  assert.match(html, /^<a href="https:\/\/a.test"><picture>/);
  assert.ok(!html.includes("hidden"));
  assert.match(html, /<p>after<\/p>$/);
});

test("markdown: Vercel's comment", () => {
  const body = [
    "[vc]: #sA0Vh1AXbMkc=:eyJpc01v",
    "The latest updates on your projects. Learn more about [Vercel for GitHub](https://vercel.link/github-learn-more).",
    "",
    "| Project | Deployment | Actions | Updated |",
    "| :--- | :----- | :------ | :------ |",
    '| <a href="https://vercel.com/x"><sup><img src="https://vercel.com/a.png" width="16" height="16" alt="" /></sup></a> [vizify-dev](https://vercel.com/x) | ![Ready](https://vercel.com/ready.svg) [Ready](https://vercel.com/y) | [Preview](https://p.vercel.app) | <relative-time datetime="2026-11-30T18:30:12.578Z">Nov 30, 2026 6:30pm UTC</relative-time> |',
  ].join("\n");
  const html = toHtml(body);
  assert.ok(!html.includes("[vc]") && !html.includes("sA0V"));
  assert.match(html, /<p>The latest updates on your projects\. Learn more about <a href="https:\/\/vercel.link\/github-learn-more">Vercel for GitHub<\/a>\.<\/p>/);
  assert.match(html, /<table><thead><tr><th>Project<\/th><th>Deployment<\/th><th>Actions<\/th><th>Updated<\/th><\/tr><\/thead><tbody><tr><td><a href="https:\/\/vercel.com\/x"><sup><img[^>]*alt="" \/><\/sup><\/a> <a href="https:\/\/vercel.com\/x">vizify-dev<\/a><\/td>/);
  assert.match(html, /<td><img src="https:\/\/vercel.com\/ready.svg" alt="Ready"> <a href="https:\/\/vercel.com\/y">Ready<\/a><\/td>/);
});

Object.assign(globalThis, { DOMParser });

const box = (src: string): Element => {
  const doc = new DOMParser().parseFromString("<!doctype html><body></body>", "text/html") as unknown as Document;
  const div = doc.createElement("div");
  div.appendChild(render(src, doc));
  return div;
};

test("render drops unsafe html", () => {
  const el = box([
    '<img src="https://github.com/a.png" onerror="alert(1)"> <div onclick="alert(2)" onmouseover="alert(3)">hi</div>',
    "",
    '[md](javascript:alert(4)) <a href="javascript:alert(5)">raw</a> <a href=" JavaScript:alert(6)">case</a> <a href="data:text/html;base64,PHNjcmlwdD4=">data</a>',
    "",
    "<svg><script>alert(8)</script></svg>",
  ].join("\n"));
  for (const e of Array.from(el.querySelectorAll("*"))) for (const a of e.getAttributeNames()) assert.ok(!a.startsWith("on"), `${e.tagName} keeps ${a}`);
  assert.equal(el.querySelectorAll("a[href]").length, 0);
  assert.equal(el.querySelectorAll("a").length, 4);
  assert.equal(el.querySelectorAll("svg, script").length, 0);
  assert.ok(!el.innerHTML.includes("alert(8)"));
});

test("render keeps GitHub images", () => {
  const el = box('![shot](https://github.com/user-attachments/assets/a.png) <img src="https://private-user-images.githubusercontent.com/1/b.png" alt="b">');
  assert.deepEqual(Array.from(el.querySelectorAll("img")).map((i) => i.getAttribute("src")), ["https://github.com/user-attachments/assets/a.png", "https://private-user-images.githubusercontent.com/1/b.png"]);
  assert.equal(el.querySelectorAll("a").length, 0);
});

test("render opens links in a new tab without telling the target who sent the reader", () => {
  const a = box("[x](https://a.test/)").querySelector("a")!;
  assert.equal(a.getAttribute("target"), "_blank");
  assert.equal(a.getAttribute("rel"), "noopener noreferrer nofollow");
});

test("render drops images that are not https", () => {
  const el = box('<img src="data:text/html,x"> <img src="http://github.com/a.png">');
  assert.equal(el.querySelectorAll("img, a").length, 0);
});

test("render turns other images into links", () => {
  const el = box([
    '![badge](https://img.shields.io/x.svg) <img src="https://github.com.evil.test/a.png"> ![](https://evilgithubusercontent.com/c.png)',
    "",
    '[![build](https://img.shields.io/b.svg)](https://ci.test/) <a href="https://ci.test/2"><img src="https://evil.test/d.png" alt="ci"></a>',
    "",
    '<img src="https://x.githubusercontent.com.evil.test/e.png" alt="e"> <img src="https://evilgithub.com/f.png" alt="f"> <img src="https://github.com@evil.test/g.png" alt="g">',
    "",
    '<a href="https://ci.test/3"><b><img src="https://evil.test/h.png" alt="h"></b></a>',
  ].join("\n"));
  assert.equal(el.querySelectorAll("img").length, 0);
  assert.equal(el.querySelectorAll("a a").length, 0);
  assert.deepEqual(Array.from(el.querySelectorAll("a")).map((a) => [a.getAttribute("href"), a.textContent]), [
    ["https://img.shields.io/x.svg", "badge"],
    ["https://github.com.evil.test/a.png", "https://github.com.evil.test/a.png"],
    ["https://evilgithubusercontent.com/c.png", "https://evilgithubusercontent.com/c.png"],
    ["https://ci.test/", "build"],
    ["https://ci.test/2", "ci"],
    ["https://x.githubusercontent.com.evil.test/e.png", "e"],
    ["https://evilgithub.com/f.png", "f"],
    ["https://github.com@evil.test/g.png", "g"],
    ["https://ci.test/3", "h"],
  ]);
});
