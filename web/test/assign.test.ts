import assert from "node:assert/strict";
import test from "node:test";
import { folderFree, folderOf, scopePaths, slugOf, suggestName } from "../src/assign.ts";
import { HUES, UNOWNED_HUE, zoneHue } from "../src/zones.ts";

test("the Unowned zone is always red, wherever it lands, and no other zone is red", () => {
  for (const un of [0, 3, 4, 9]) {
    assert.equal(zoneHue(un, un), UNOWNED_HUE);
    for (let z = 0; z < 20; z++) if (z !== un) assert.notEqual(zoneHue(z, un), UNOWNED_HUE, `zone ${z} with Unowned at ${un}`);
  }
  for (let z = 0; z < 20; z++) assert.notEqual(zoneHue(z), UNOWNED_HUE, "no red without an Unowned zone either");
  assert.ok(HUES.includes(UNOWNED_HUE), "red has arrowheads drawn for it");
  // the other zones keep their order, skipping over the Unowned one
  assert.equal(zoneHue(0, 0), UNOWNED_HUE);
  assert.equal(zoneHue(1, 0), zoneHue(0));
  assert.equal(zoneHue(2, 1), zoneHue(1));
  assert.equal(zoneHue(0, 1), zoneHue(0));
});

test("what to give an owner: the files, their folders, or a pattern", () => {
  assert.equal(folderOf("scripts/backfill.py"), "scripts/**");
  assert.equal(folderOf("a/b/c.ts"), "a/b/**");
  assert.equal(folderOf("README.md"), "README.md", "a file at the top stays itself");
  const ps = ["scripts/a.py", "scripts/b.py", "tools/x.sh", "Makefile"];
  assert.deepEqual(scopePaths(ps, "files", ""), ps);
  assert.deepEqual(scopePaths(ps, "folders", ""), ["scripts/**", "tools/**", "Makefile"]);
  assert.deepEqual(scopePaths(ps, "pattern", " scripts/** , tools/*.sh\n\n"), ["scripts/**", "tools/*.sh"]);
});

test("folders are the default only when no station has a file in them", () => {
  assert.equal(folderFree(["scripts/backfill.py"], ["src/a.ts", "scriptsx/y.ts"]), true);
  assert.equal(folderFree(["src/components/New.tsx"], ["src/components/Button.tsx"]), false, "one file cannot belong to two stations");
  assert.equal(folderFree(["src/lib/cloud.ts"], ["src/lib/supabase/client.ts"]), false, "src/lib/** would take the files under it too");
  assert.equal(folderFree(["Makefile"], []), false, "a file at the top has no folder to claim");
});

test("a new station gets a name and an id from its files", () => {
  assert.equal(suggestName(["scripts/backfill.py"]), "Scripts");
  assert.equal(suggestName(["src/data_jobs/run.py"]), "Data jobs");
  assert.equal(suggestName(["Makefile"]), "Makefile");
  assert.equal(slugOf("Billing & Invoices"), "billing-invoices");
  assert.equal(slugOf("  --Odd__Name-- "), "odd-name");
});
