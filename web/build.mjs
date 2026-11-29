// Bundles src/ into dist/template.html (one self-contained file with a data
// placeholder) and, when testdata/*.json exist, a demo page per sample.
import { build } from "esbuild";
import { existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";

const out = await build({
  entryPoints: ["src/main.ts"],
  bundle: true,
  minify: true,
  format: "iife",
  target: "es2020",
  write: false,
  legalComments: "none",
});
const js = out.outputFiles[0].text.replace(/<\/script/gi, "<\\/script");
const css = readFileSync("src/style.css", "utf8");
// Replacer functions, so "$&" and friends in the bundle are not interpreted.
const page = readFileSync("template.html", "utf8")
  .replace("/*DIFFORA_CSS*/", () => css)
  .replace("<script>/*DIFFORA_JS*/</script>", () => `<script>${js}</script>`);

mkdirSync("dist", { recursive: true });
writeFileSync("dist/template.html", page);
// The Go command embeds a copy, so keep it in step.
if (existsSync("../pkg/page")) writeFileSync("../pkg/page/template.html", page);
console.log(`dist/template.html  ${(page.length / 1024).toFixed(0)} KB`);

for (const f of readdirSync("testdata").filter((n) => n.endsWith(".json"))) {
  const data = readFileSync(`testdata/${f}`, "utf8").replace(/<\//g, "<\\/");
  const name = `dist/demo-${f.replace(/\.json$/, "")}.html`;
  writeFileSync(name, page.replace("__DIFFORA_DATA__", () => data));
  console.log(name);
}
