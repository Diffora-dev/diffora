import assert from "node:assert/strict";
import test from "node:test";
import { toHtml } from "../src/markdown.ts";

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
