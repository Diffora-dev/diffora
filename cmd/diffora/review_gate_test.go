//go:build !notreesitter

package main

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	pass  = 0
	block = 1
	ask   = 3
)

const caller = "import { charge } from \"../payments/charge\";\n"

// gate is one pull request and the exit code its review must give.
type gate struct {
	base, pr map[string]string // files; "" deletes one
	do       func(t *testing.T, dir string)
	want     int
}

// check reviews the PR on top of files, which hold the station file.
func (g gate) check(t *testing.T, files map[string]string) {
	t.Helper()
	files = maps.Clone(files)
	maps.Copy(files, g.base)
	maps.DeleteFunc(files, func(_, body string) bool { return body == "" })
	dir := reviewRepo(t, files)
	if g.do != nil {
		g.do(t, dir)
	}
	put := maps.Clone(g.pr)
	for p, body := range put {
		if body == "" {
			if err := os.Remove(filepath.Join(dir, p)); err != nil {
				t.Fatal(err)
			}
			delete(put, p)
		}
	}
	commit(t, dir, put)
	if r, code := reviewPR(t, dir); code != g.want {
		t.Errorf("exit %d, want %d: %+v", code, g.want, r.Findings)
	}
}

func ruled() map[string]string {
	base := baseRepo()
	base[stationPath] = blocking
	return base
}

func link(target, at string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, at)); err != nil {
			t.Fatal(err)
		}
	}
}

func move(from, to string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, to)), 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, dir, "mv", from, to)
	}
}

func TestReviewCatchesHiddenCalls(t *testing.T) {
	long := "export function charge(n: number) {\n  const fee = n * 2;\n  const tax = fee + 1;\n  return tax;\n}\n"
	for name, g := range map[string]gate{
		"line break in a file name": {want: block, pr: map[string]string{
			"src/aa\nHEAD:src/clean.test.ts": "x\n", "src/billing/run.ts": callFromBilling}},

		"ruled file moved to an unowned path": {want: ask, do: move("src/payments/charge.ts", "src/pay/charge.ts")},
		"ruled function moved out": {want: ask, base: map[string]string{"src/payments/charge.ts": long + "export const keep = 1;\n"},
			pr: map[string]string{"src/payments/charge.ts": "export const keep = 1;\n", "src/billing/own.ts": "export const other = [1, 2, 3];\n// ours\n" + long}},

		"await import":              {want: block, pr: map[string]string{"src/billing/run.ts": "export async function bill() {\n  (await import(\"../payments/charge\")).charge();\n}\n"}},
		"computed import":           {want: ask, pr: map[string]string{"src/billing/run.ts": "export const bill = (m: string) => import(m);\n"}},
		"require":                   {want: block, pr: map[string]string{"src/billing/run.ts": "const { charge } = require(\"../payments/charge\");\ncharge();\n"}},
		"module.require":            {want: block, pr: map[string]string{"src/billing/run.ts": "module.require(\"../payments/charge\").charge();\n"}},
		"computed require":          {want: ask, pr: map[string]string{"src/billing/run.ts": "const m = \"../pay\" + \"ments/charge\";\nrequire(m).charge();\n"}},
		"require renamed":           {want: ask, pr: map[string]string{"src/billing/run.ts": "const r = require;\nr(\"../payments/charge\");\n"}},
		"eval":                      {want: ask, pr: map[string]string{"src/billing/run.ts": "eval(\"1\");\n"}},
		"eval, indirectly":          {want: ask, pr: map[string]string{"src/billing/run.ts": "(0, eval)(\"1\");\n"}},
		"eval of the global object": {want: ask, pr: map[string]string{"src/billing/run.ts": "globalThis.eval(\"1\");\n"}},
		"require with an escape":    {want: ask, pr: map[string]string{"src/billing/run.ts": "\\u0072equire(\"../payments/charge\").charge();\n"}},
		"side effect":               {want: block, pr: map[string]string{"src/billing/run.ts": "import \"../payments/charge\";\n"}},
		"re-export":                 {want: block, pr: map[string]string{"src/billing/run.ts": "export { charge } from \"../payments/charge\";\n"}},
		"re-export all":             {want: block, pr: map[string]string{"src/billing/run.ts": "export * from \"../payments/charge\";\n"}},
		"abstract class": {want: block, base: map[string]string{"src/payments/pay.ts": "export abstract class Pay {\n  static charge() {}\n}\n"},
			pr: map[string]string{"src/billing/run.ts": "import { Pay } from \"../payments/pay\";\nPay.charge();\n"}},
		"abstract class behind an allowed barrel": {want: ask,
			base: map[string]string{"src/payments/pay.ts": "export abstract class Pay {\n  static charge() {}\n}\n", "src/checkout/index.ts": "export * from \"../payments/pay\";\n"},
			pr:   map[string]string{"src/billing/run.ts": "import { Pay } from \"../checkout\";\nPay.charge();\n"}},
		"passed along beside an old mention": {want: block, base: map[string]string{"src/billing/run.ts": caller + "type T = typeof charge;\n"},
			pr: map[string]string{"src/billing/run.ts": caller + "type T = typeof charge;\nretry(charge);\n"}},

		"package.json imports": {want: ask, base: map[string]string{"package.json": "{\"name\": \"app\", \"dependencies\": {\"zod\": \"1\"}}\n"}, pr: map[string]string{
			"package.json":       "{\"name\": \"app\", \"dependencies\": {\"zod\": \"1\"}, \"imports\": {\"#x\": \"./src/payments/charge.ts\"}}\n",
			"src/billing/run.ts": "import { charge } from \"#x\";\ncharge();\n"}},
		"package.json imports changed under an old import": {want: ask,
			base: map[string]string{"package.json": "{\"imports\": {\"#x\": \"./src/billing/x.ts\"}}\n", "src/billing/run.ts": "import { charge } from \"#x\";\ncharge();\n"},
			pr:   map[string]string{"package.json": "{\"imports\": {\"#x\": \"./src/payments/charge.ts\"}}\n"}},
		"tsconfig extends a list": {want: ask,
			base: map[string]string{"tsconfig.json": "{\"extends\": [\"./paths.json\"]}\n", "paths.json": "{\"compilerOptions\": {\"paths\": {\"@pay/*\": [\"./src/payments/*\"]}}}\n"},
			pr:   map[string]string{"src/billing/run.ts": "import { charge } from \"@pay/charge\";\ncharge();\n"}},
		"nested tsconfig hides the alias": {want: ask,
			base: map[string]string{"tsconfig.json": "{\"compilerOptions\": {\"paths\": {\"@/*\": [\"./src/*\"]}}}\n"},
			pr: map[string]string{"src/billing/tsconfig.json": "{\"compilerOptions\": {\"baseUrl\": \".\"}}\n",
				"src/billing/run.ts": "import { charge } from \"@/payments/charge\";\ncharge();\n"}},
		"alias changed under an old import": {want: ask,
			base: map[string]string{"paths.json": "{\"compilerOptions\": {\"paths\": {\"@x/*\": [\"./src/billing/*\"]}}}\n", "tsconfig.json": "{\"extends\": [\"./paths.json\"]}\n", "src/billing/run.ts": "import { a } from \"@x/charge\";\n"},
			pr:   map[string]string{"paths.json": "{\"compilerOptions\": {\"paths\": {\"@x/*\": [\"./src/payments/*\"]}}}\n"}},
		"linked folder": {want: ask, do: link("../payments", "src/billing/pay"),
			pr: map[string]string{"src/billing/run.ts": "import { charge } from \"./pay/charge\";\ncharge();\n"}},
		"linked file": {want: ask, do: link("../payments/charge.ts", "src/billing/pay.ts")},

		"computed name in an old file": {want: ask, base: map[string]string{"src/billing/run.ts": "export * from \"./old\";\nrequire(name);\n", "src/billing/old.ts": "export const a = 1;\n"},
			pr: map[string]string{"src/billing/run.ts": "export * from \"./old\";\nrequire(name);\nrequire(other);\n"}},
		"wildcard already there": {want: ask, base: map[string]string{"src/billing/run.ts": "const pay = require(\"../payments/charge\");\n"},
			pr: map[string]string{"src/billing/run.ts": "const pay = require(\"../payments/charge\");\npay.charge();\n"}},

		"call in a test file that run.ts imports": {want: block, pr: map[string]string{
			"src/billing/pay.test.ts": caller + "export function pay() {\n  charge();\n}\n", "src/billing/run.ts": "import { pay } from \"./pay.test\";\npay();\n"}},
		"call in a JavaScript test file that run.ts imports": {want: block, pr: map[string]string{
			"src/billing/pay.test.js": caller + "export function pay() {\n  charge();\n}\n", "src/billing/run.ts": "import { pay } from \"./pay.test.js\";\npay();\n"}},
		"call in an old e2e file that run.ts starts to import": {want: block,
			base: map[string]string{"src/billing/e2e/pay.ts": strings.Replace(caller, "../", "../../", 1) + "export function pay() {\n  charge();\n}\n"},
			pr:   map[string]string{"src/billing/run.ts": "import { pay } from \"./e2e/pay\";\npay();\n"}},
		"unread test file that run.ts imports": {want: ask, pr: map[string]string{
			"src/billing/pay.test.cjs": "x\n", "src/billing/run.ts": "import { pay } from \"./pay.test.cjs\";\npay();\n"}},

		"typeof turned into a call": {want: block, base: map[string]string{"src/billing/run.ts": caller + "type T = typeof charge;\n"},
			pr: map[string]string{"src/billing/run.ts": caller + "charge();\n"}},
		"call moved to another function": {want: ask,
			base: map[string]string{"src/billing/run.ts": caller + "export function dryRun() {\n  charge();\n}\nexport function nightly() {}\n"},
			pr:   map[string]string{"src/billing/run.ts": caller + "export function dryRun() {}\nexport function nightly() {\n  charge();\n}\n"}},
		"other symbol on an old line": {want: block,
			base: map[string]string{"src/billing/run.ts": "import { charge as go } from \"../payments/charge\";\ngo();\n"},
			pr:   map[string]string{"src/billing/run.ts": "import { refund as go } from \"../payments/charge\";\ngo();\n"}},

		"script with no extension": {want: ask, pr: map[string]string{"bin/run": "#!/usr/bin/env node\nrequire(\"../src/payments/charge\").charge();\n"}},
		"submodule":                {want: ask, do: submodule("src/billing/v", "")},
		"submodule git leaves out": {want: ask, do: submodule("src/billing/v", "\tignore = all\n")},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, ruled()) })
	}
}

// submodule records a commit of another repo at path, as `git submodule add` does.
func submodule(path, extra string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		write(t, dir, ".gitmodules", "[submodule \"v\"]\n\tpath = "+path+"\n\turl = https://example.com/v\n"+extra)
		if err := os.MkdirAll(filepath.Join(dir, path), 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, filepath.Join(dir, path), "init", "-q")
		commit(t, filepath.Join(dir, path), map[string]string{"x.ts": "export const x = 1;\n"})
		gitIn(t, dir, "add", "-f", path)
	}
}

// Rules on stations in other languages.
func TestReviewCatchesHiddenCallsInOtherLanguages(t *testing.T) {
	py := map[string]string{stationPath: blocking, "src/payments/__init__.py": "", "src/payments/charge.py": "def charge():\n    pass\n",
		"src/checkout/buy.py": "x = 1\n", "src/billing/run.py": "x = 1\n"}
	for name, g := range map[string]gate{
		"wildcard":     {want: block, pr: map[string]string{"src/billing/run.py": "from payments.charge import *\ncharge()\n"}},
		"importlib":    {want: ask, pr: map[string]string{"src/billing/run.py": "import importlib\nimportlib.import_module(\"payments.charge\").charge()\n"}},
		"__import__":   {want: ask, pr: map[string]string{"src/billing/run.py": "__import__(\"payments.charge\").charge.charge()\n"}},
		"search path":  {want: ask, pr: map[string]string{"src/billing/run.py": "import sys\nsys.path.insert(0, \"src/payments\")\nimport charge\ncharge.charge()\n"}},
		"test file":    {want: block, pr: map[string]string{"src/billing/test_pay.py": "from payments.charge import charge\n\ndef pay():\n    charge()\n", "src/billing/run.py": "from billing.test_pay import pay\npay()\n"}},
		"plain module": {want: pass, pr: map[string]string{"src/billing/run.py": "import os\nimport requests\nfrom billing import util\nutil.f()\n", "src/billing/util.py": "def f():\n    pass\n"}},
	} {
		t.Run("python "+name, func(t *testing.T) { t.Parallel(); g.check(t, py) })
	}

	goMod := map[string]string{stationPath: blocking, "go.mod": "module ex.com/a\n\nrequire (\n\tgithub.com/x/y v1.0.0\n)\n",
		"src/payments/charge.go": "package payments\n\nfunc Charge() {}\n", "src/checkout/buy.go": "package checkout\n", "src/billing/run.go": "package billing\n"}
	const goCall = "package billing\n\nimport \"ex.com/a/src/payments\"\n\nfunc Bill() { payments.Charge() }\n"
	for name, g := range map[string]gate{
		"dot import":         {want: block, pr: map[string]string{"src/billing/run.go": "package billing\n\nimport . \"ex.com/a/src/payments\"\n\nfunc Bill() { Charge() }\n"}},
		"commented module":   {want: block, pr: map[string]string{"go.mod": "module ex.com/a // note\n", "src/billing/run.go": goCall}},
		"module in brackets": {want: ask, pr: map[string]string{"go.mod": "module (\n\tex.com/a\n)\n", "src/billing/run.go": goCall}},
		"module with no dot": {want: block, base: map[string]string{"go.mod": "module app // note\n"}, pr: map[string]string{"src/billing/run.go": strings.Replace(goCall, "ex.com/a", "app", 1)}},
		"local replace": {want: ask, pr: map[string]string{"go.mod": "module ex.com/a\n\nrequire b.com/pay v1.0.0\n\nreplace b.com/pay => ./src/payments\n",
			"src/billing/run.go": strings.Replace(goCall, "ex.com/a/src/payments", "b.com/pay", 1)}},
		"linkname": {want: ask, pr: map[string]string{"src/billing/run.go": "package billing\n\nimport _ \"unsafe\"\n\n//go:linkname charge ex.com/a/src/payments.Charge\nfunc charge()\n"}},
		"test helper package": {want: block, pr: map[string]string{"src/billing/e2e/pay.go": strings.Replace(goCall, "package billing", "package e2e", 1),
			"src/billing/run.go": "package billing\n\nimport \"ex.com/a/src/billing/e2e\"\n\nfunc Bill() { e2e.Bill() }\n"}},
		"ordinary imports": {want: pass, pr: map[string]string{"src/billing/run.go": "package billing\n\nimport (\n\t\"net/http\"\n\n\t\"github.com/x/y/z\"\n)\n\nvar _ = http.StatusOK + z.A\n"}},
	} {
		t.Run("go "+name, func(t *testing.T) { t.Parallel(); g.check(t, goMod) })
	}

	java := map[string]string{stationPath: blocking, "src/payments/Pay.java": "package com.a.pay;\n\npublic class Pay {\n  public static void charge() {}\n}\n",
		"src/checkout/Buy.java": "package com.a.buy;\n\npublic class Buy {}\n", "src/billing/Run.java": "package com.a.run;\n\npublic class Run {}\n"}
	run := func(imports, body string) map[string]string {
		return map[string]string{"src/billing/Run.java": "package com.a.run;\n\n" + imports + "public class Run {\n  void f() throws Exception { " + body + " }\n}\n"}
	}
	for name, g := range map[string]gate{
		"full name":       {want: block, pr: run("", "com.a.pay.Pay.charge();")},
		"full type name":  {want: block, pr: run("", "com.a.pay.Pay p = null; p.charge();")},
		"static wildcard": {want: block, pr: run("import static com.a.pay.Pay.*;\n", "charge();")},
		"by name":         {want: ask, pr: run("", "Class.forName(\"com.a.pay.Pay\");")},
		"ordinary":        {want: pass, pr: run("import java.util.List;\nimport org.lib.Tool;\n", "java.util.Map<String, String> m = null; Tool.go();")},
	} {
		t.Run("java "+name, func(t *testing.T) { t.Parallel(); g.check(t, java) })
	}
}

func TestReviewCatchesHiddenOutsideCalls(t *testing.T) {
	base := baseRepo()
	base[stationPath] = strings.Replace(ruledFile, "edges: []",
		"  - {id: stripe, name: Stripe, packages: [stripe, child_process], rules: [{id: stripe-callers, callers: [payments], mode: block}]}\nedges: []", 1)
	base["package.json"] = "{\"name\": \"app\", \"dependencies\": {\"stripe\": \"1\", \"zod\": \"1\"}}\n"
	const use = "import Stripe from \"stripe\";\nexport const s = new Stripe();\n"
	for name, g := range map[string]gate{
		"re-exported":                {want: block, pr: map[string]string{"src/billing/sdk.ts": "export * from \"stripe\";\n", "src/billing/run.ts": "import { Stripe } from \"./sdk\";\nnew Stripe();\n"}},
		"re-exported by payments":    {want: ask, base: map[string]string{"src/payments/sdk.ts": "export * from \"stripe\";\n"}, pr: map[string]string{"src/billing/run.ts": "import { Stripe } from \"../payments/sdk\";\nnew Stripe();\n"}},
		"passed along by payments":   {want: block, base: map[string]string{"src/payments/sdk.ts": "import { Stripe } from \"stripe\";\nexport { Stripe };\n"}, pr: map[string]string{"src/billing/run.ts": "import { Stripe } from \"../payments/sdk\";\nnew Stripe();\n"}},
		"required":                   {want: block, pr: map[string]string{"src/billing/run.ts": "const S = require(\"stripe\");\n"}},
		"package of the same name":   {want: ask, pr: map[string]string{"tools/shim/package.json": "{\"name\": \"stripe\", \"main\": \"index.ts\"}\n", "tools/shim/index.ts": "export default class {}\n", "src/billing/run.ts": use}},
		"path of the same name":      {want: ask, pr: map[string]string{"src/billing/tsconfig.json": "{\"compilerOptions\": {\"paths\": {\"stripe\": [\"./shim.ts\"]}}}\n", "src/billing/shim.ts": "export default class {}\n", "src/billing/run.ts": use}},
		"other name for the package": {want: block, pr: map[string]string{"package.json": "{\"name\": \"app\", \"dependencies\": {\"foo\": \"npm:stripe@1\"}}\n", "src/billing/run.ts": strings.Replace(use, "\"stripe\"", "\"foo\"", 1)}},
		"linked package":             {want: ask, pr: map[string]string{"package.json": "{\"name\": \"app\", \"dependencies\": {\"foo\": \"link:./src/payments\"}}\n", "src/billing/run.ts": strings.Replace(use, "\"stripe\"", "\"foo\"", 1)}},
		"from a URL":                 {want: ask, pr: map[string]string{"src/billing/run.ts": strings.Replace(use, "\"stripe\"", "\"https://esm.sh/stripe\"", 1)}},
		"built-in":                   {want: block, pr: map[string]string{"src/billing/run.ts": "import { exec } from \"child_process\";\nexec(\"ls\");\n"}},
		"built-in with prefix":       {want: block, pr: map[string]string{"src/billing/run.ts": "import { exec } from \"node:child_process\";\nexec(\"ls\");\n"}},
		"unlisted package":           {want: ask, pr: map[string]string{"src/billing/run.ts": "import x from \"left-pad\";\nx();\n"}},
		"listed package":             {want: pass, pr: map[string]string{"src/billing/run.ts": "import { z } from \"zod\";\nimport fs from \"node:fs\";\nimport { on } from \"events\";\nz(fs, on);\n"}},
		"shell script":               {want: pass, pr: map[string]string{"src/billing/run.sh": "echo hi\n"}},
		"its types":                  {want: pass, pr: map[string]string{"src/billing/run.ts": "import type Stripe from \"stripe\";\nexport let s: Stripe;\n"}},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, base) })
	}
}

func TestReviewLetsHarmlessPRsThrough(t *testing.T) {
	old := caller + "export function bill() {\n  charge();\n}\n"
	for name, g := range map[string]gate{
		"payments moves the function behind its index": {want: pass,
			base: map[string]string{"src/payments/index.ts": "export { charge } from \"./charge\";\n", "src/billing/run.ts": strings.Replace(old, "payments/charge", "payments", 1)},
			pr:   map[string]string{"src/payments/charge.ts": "", "src/payments/core.ts": "const rate = 2;\nconst fee = 3;\nexport function charge(n = 1) {\n  return n * rate + fee;\n}\n", "src/payments/index.ts": "export { charge } from \"./core\";\n"}},
		"old caller split in two": {want: ask, base: map[string]string{"src/billing/run.ts": old + "export function other() {\n  charge();\n  return [1, 2];\n}\n"},
			pr: map[string]string{"src/billing/run.ts": old, "src/billing/other.ts": caller + "export function other() {\n  charge();\n  return [1, 2];\n}\n"}},
		"type import":        {want: pass, base: money, pr: map[string]string{"src/billing/run.ts": "import type { Money } from \"../payments/types\";\nexport let m: Money;\n"}},
		"inline type import": {want: pass, base: money, pr: map[string]string{"src/billing/run.ts": "import { type Money } from \"../payments/types\";\nexport let m: Money;\n"}},
		"interface import":   {want: pass, base: money, pr: map[string]string{"src/billing/run.ts": "import { Money } from \"../payments/types\";\nexport let m: Money;\n"}},
		"type re-export":     {want: pass, base: money, pr: map[string]string{"src/billing/run.ts": "export type { Money } from \"../payments/types\";\n"}},
		"import() in a type": {want: pass, base: money, pr: map[string]string{"src/billing/run.ts": "export let m: import(\"../payments/types\").Money;\n"}},
		"enum import":        {want: block, base: money, pr: map[string]string{"src/billing/run.ts": "import { Kind } from \"../payments/types\";\nexport const k = Kind.A;\n"}},
		"old call edited in place": {want: pass, base: map[string]string{"src/billing/run.ts": old},
			pr: map[string]string{"src/billing/run.ts": strings.Replace(old, "  charge();", "    charge(); // later", 1)}},
		"old call removed, import left": {want: pass, base: map[string]string{"src/billing/run.ts": old},
			pr: map[string]string{"src/billing/run.ts": caller + "export function bill() {}\n"}},
		"new package, version bump and links": {want: pass, base: map[string]string{"package.json": "{\"name\": \"app\", \"version\": \"1\", \"dependencies\": {\"zod\": \"1\"}}\n", "tsconfig.json": "{}\n", "AGENTS.md": "x\n"},
			do: link("AGENTS.md", "CLAUDE.md"),
			pr: map[string]string{"package.json": "{\"name\": \"app\", \"version\": \"2\", \"dependencies\": {\"zod\": \"2\", \"yup\": \"1\"}}\n",
				"tsconfig.json": "{\"compilerOptions\": {\"strict\": true}}\n", "tools/x/package.json": "{\"name\": \"@acme/x\", \"main\": \"index.ts\"}\n", "tools/x/index.ts": "export const x = 1;\n",
				"src/billing/run.ts": "import { x } from \"@acme/x\";\nimport * as yup from \"yup\";\nyup.go(x);\n"}},
		"allowed station does the odd things":  {want: pass, pr: map[string]string{"src/checkout/buy.ts": "const { charge } = require(\"../payments/charge\");\nimport(\"../payments/\" + name);\n"}},
		"allowed caller moved to a new folder": {want: ask, base: map[string]string{"src/checkout/pay.ts": old}, do: move("src/checkout/pay.ts", "src/cart/pay.ts")},
		"allowed caller moved to billing":      {want: block, base: map[string]string{"src/checkout/pay.ts": old}, do: move("src/checkout/pay.ts", "src/billing/pay.ts")},
		"renamed inside payments":              {want: pass, do: move("src/payments/charge.ts", "src/payments/core/charge.ts")},
		"alias the tracer cannot follow, elsewhere": {want: pass,
			base: map[string]string{"tsconfig.json": "{\"extends\": [\"./paths.json\"]}\n", "paths.json": "{\"compilerOptions\": {\"paths\": {\"@/*\": [\"./src/*\"]}}}\n", "src/billing/util.ts": "export const u = 1;\n"},
			pr:   map[string]string{"src/billing/run.ts": "import { u } from \"@/billing/util\";\nexport const v = u;\n"}},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, ruled()) })
	}
}

var money = map[string]string{"src/payments/types.ts": "export interface Money { n: number }\nexport enum Kind { A }\n"}
