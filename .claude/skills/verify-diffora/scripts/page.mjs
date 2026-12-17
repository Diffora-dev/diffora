#!/usr/bin/env node
// Drive a diffora page in headless Chrome and save evidence.
// Usage: node page.mjs <url-or-file> <evidence-prefix> [step ...]
//   step = click:<accessible name or text>  | press:<key> | wait:<ms> | text:<string that must appear>
// Writes <prefix>-0.png (load) and <prefix>-<n>.png after each step, <prefix>.webm (video of the run), plus <prefix>.json
// (title, console errors, page errors, failed requests, buttons seen, failed text checks).
// Exit 1 if any console/page error or failed text check, else 0.
import { createRequire } from "node:module";
import { writeFileSync } from "node:fs";
import { pathToFileURL } from "node:url";
import { dirname } from "node:path";
const require = createRequire(process.env.DV_NODE_MODULES ? process.env.DV_NODE_MODULES + "/" : import.meta.url);
const { chromium } = require("playwright");

setTimeout(() => { console.error("page.mjs: gave up after 90s"); process.exit(3); }, 90_000).unref();
const [target, prefix, ...steps] = process.argv.slice(2);
if (!target || !prefix) { console.error("usage: node page.mjs <url-or-file> <evidence-prefix> [step ...]"); process.exit(2); }
const url = /^https?:|^file:/.test(target) ? target : pathToFileURL(target).href;

const browser = await chromium.launch({ channel: process.env.DV_CHROME_CHANNEL ?? "chrome" });
const viewport = { width: 1440, height: 900 };
// Video needs Playwright's ffmpeg; without it, still take the screenshots.
const newPage = async video => (await browser.newContext({ viewport, ...video })).newPage();
const page = await newPage({ recordVideo: { dir: dirname(prefix), size: viewport } }).catch(e => {
  console.error(`page.mjs: no video: ${String(e).split("\n")[0]}`);
  return newPage();
});
const out = { url, consoleErrors: [], pageErrors: [], failedRequests: [], missingText: [], steps: [] };
page.on("console", m => { if (m.type() === "error") out.consoleErrors.push(m.text()); });
page.on("pageerror", e => out.pageErrors.push(String(e)));
page.on("requestfailed", r => out.failedRequests.push(`${r.url()} ${r.failure()?.errorText}`));

await page.goto(url, { waitUntil: "load", timeout: 30_000 });
await page.waitForTimeout(800);
out.title = await page.title();
await page.screenshot({ path: `${prefix}-0.png` });

let n = 0;
for (const s of steps) {
  n++;
  const [kind, ...rest] = s.split(":"); const arg = rest.join(":");
  try {
    if (kind === "click") {
      const byRole = page.getByRole("button", { name: arg }).or(page.getByRole("tab", { name: arg }));
      const loc = (await byRole.count()) ? byRole.first() : page.getByText(arg, { exact: false }).first();
      await loc.click({ timeout: 5000 });
    } else if (kind === "press") await page.keyboard.press(arg);
    else if (kind === "wait") await page.waitForTimeout(Number(arg));
    else if (kind === "text") {
      const ok = (await page.getByText(arg, { exact: false }).filter({ visible: true }).count()) > 0;
      if (!ok) out.missingText.push(arg);
    } else throw new Error(`unknown step kind ${kind}`);
    await page.waitForTimeout(400);
    out.steps.push({ step: s, ok: true });
  } catch (e) { out.steps.push({ step: s, ok: false, error: String(e).split("\n")[0] }); }
  await page.screenshot({ path: `${prefix}-${n}.png` });
}
out.buttons = await page.getByRole("button").evaluateAll(bs => bs.map(b => (b.getAttribute("aria-label") || b.textContent || "").trim()).filter(Boolean));
const video = page.video();
await page.context().close();
await video?.saveAs(`${prefix}.webm`);
await video?.delete();
await browser.close();
writeFileSync(`${prefix}.json`, JSON.stringify(out, null, 2));
const bad = out.consoleErrors.length + out.pageErrors.length + out.missingText.length + out.steps.filter(s => !s.ok).length;
console.log(`${prefix}.json: ${out.consoleErrors.length} console errors, ${out.pageErrors.length} page errors, ${out.missingText.length} missing texts, ${out.steps.filter(s => !s.ok).length} failed steps`);
process.exit(bad ? 1 : 0);
