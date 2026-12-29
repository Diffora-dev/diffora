//go:build !notreesitter

package main

import (
	"maps"
	"strings"
	"testing"
)

// Payments gives a new name to something billing already calls.
func TestReviewRenameUnderAnOldCallAsks(t *testing.T) {
	const (
		tsDef  = "export function charge(n: number) {\n  return n;\n}\n"
		tsCall = "import { charge } from \"../payments/charge\";\nexport function bill() {\n  charge(1);\n}\n"
		pyDef  = "def charge(n):\n    return n\n\n\nclass Card:\n    pass\n"
		pyCall = "from payments.charge import Card, charge\n\n\ndef bill():\n    charge(1)\n    Card()\n"
		goDef  = "package payments\n\nfunc Charge() {}\n"
		goCall = "package billing\n\nimport \"ex.com/a/src/payments\"\n\nfunc Bill() { payments.Charge() }\n"
		jaDef  = "package com.a.pay;\n\npublic class Pay {\n  public static void charge() {}\n}\n"
		jaCall = "package com.a.run;\n\nimport com.a.pay.Pay;\n\npublic class Run {\n  void f() { Pay.charge(); }\n}\n"
	)
	to := func(s, from, to string) string { return strings.ReplaceAll(s, from, to) }
	for name, g := range map[string]gate{
		"ts function": {want: ask, base: map[string]string{"src/payments/charge.ts": tsDef, "src/billing/run.ts": tsCall},
			pr: map[string]string{"src/payments/charge.ts": to(tsDef, "charge(", "chargeCard("), "src/billing/run.ts": to(to(tsCall, "charge(", "chargeCard("), "{ charge }", "{ chargeCard }")}},
		"ts class": {want: ask, base: map[string]string{"src/payments/charge.ts": "export class Pay {\n  static go() {}\n}\n", "src/billing/run.ts": "import { Pay } from \"../payments/charge\";\nPay.go();\n"},
			pr: map[string]string{"src/payments/charge.ts": "export class Card {\n  static go() {}\n}\n", "src/billing/run.ts": "import { Card } from \"../payments/charge\";\nCard.go();\n"}},
		"ts, and a second call": {want: block, base: map[string]string{"src/payments/charge.ts": tsDef, "src/billing/run.ts": tsCall},
			pr: map[string]string{"src/payments/charge.ts": to(tsDef, "charge(", "chargeCard("), "src/billing/run.ts": to(to(tsCall, "  charge(1);", "  chargeCard(1);\n  chargeCard(2);"), "{ charge }", "{ chargeCard }")}},
		"ts, to a function that was there": {want: block, base: map[string]string{"src/payments/charge.ts": tsDef + "export function wipe() {}\n", "src/billing/run.ts": tsCall},
			pr: map[string]string{"src/payments/charge.ts": "export function wipe() {}\n", "src/billing/run.ts": to(to(tsCall, "charge(", "wipe("), "{ charge }", "{ wipe }")}},
		"py": {want: ask, base: map[string]string{"src/payments/__init__.py": "", "src/payments/charge.py": pyDef, "src/billing/run.py": pyCall},
			pr: map[string]string{"src/payments/charge.py": to(to(pyDef, "charge", "charge_card"), "Card:", "Visa:"), "src/billing/run.py": to(to(to(pyCall, "charge(1)", "charge_card(1)"), "import Card, charge", "import Visa, charge_card"), "Card()", "Visa()")}},
		"go": {want: ask, base: map[string]string{"go.mod": "module ex.com/a\n", "src/payments/charge.go": goDef, "src/billing/run.go": goCall},
			pr: map[string]string{"src/payments/charge.go": to(goDef, "Charge", "ChargeCard"), "src/billing/run.go": to(goCall, "Charge", "ChargeCard")}},
		"java method": {want: pass, base: map[string]string{"src/payments/Pay.java": jaDef, "src/billing/Run.java": jaCall},
			pr: map[string]string{"src/payments/Pay.java": to(jaDef, "charge", "chargeCard"), "src/billing/Run.java": to(jaCall, "charge", "chargeCard")}},
		"java class": {want: ask, base: map[string]string{"src/payments/Pay.java": jaDef, "src/billing/Run.java": jaCall},
			pr: map[string]string{"src/payments/Pay.java": "", "src/payments/Card.java": to(jaDef, "Pay", "Card"), "src/billing/Run.java": to(jaCall, "Pay", "Card")}},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, ruled()) })
	}
}

// Code that only tests, stories and type checkers load.
func TestReviewCodeThatNeverRunsInProduction(t *testing.T) {
	const (
		payTest = "package com.a.billing;\n\nimport com.a.pay.Pay;\n\npublic class BTest {\n  public static void go() { Pay.charge(); }\n}\n"
		helper  = "import { charge } from \"../../payments/charge\";\nexport function pay() {\n  charge();\n}\n"
		types   = "export interface Money { n: number }\n"
		useType = "import { Money } from \"../payments/types\";\nexport let m: Money;\n"
	)
	java := map[string]string{"src/payments/Pay.java": "package com.a.pay;\n\npublic class Pay {\n  public static void charge() {}\n}\n",
		"src/billing/Bill.java": "package com.a.billing;\n\npublic class Bill {}\n", "src/billing/BTest.java": payTest}
	py := map[string]string{"src/payments/__init__.py": "", "src/payments/charge.py": "class Card:\n    pass\n\n\ndef charge():\n    pass\n"}
	for name, g := range map[string]gate{
		"java wildcard over a test": {want: pass, base: java, pr: map[string]string{
			"src/checkout/Buy.java": "package com.a.buy;\n\nimport com.a.billing.*;\n\npublic class Buy {\n  Bill b = new Bill();\n}\n", "src/billing/BTest.java": payTest + "// more\n", "src/billing/CTest.java": strings.Replace(payTest, "BTest", "CTest", 1)}},
		"java wildcard and a use of the test": {want: block, base: java, pr: map[string]string{
			"src/checkout/Buy.java": "package com.a.buy;\n\nimport com.a.billing.*;\n\npublic class Buy {\n  void f() { CTest.go(); }\n}\n", "src/billing/CTest.java": strings.Replace(payTest, "BTest", "CTest", 1)}},

		"py type checking": {want: pass, base: py, pr: map[string]string{
			"src/billing/run.py": "from typing import TYPE_CHECKING\n\nif TYPE_CHECKING:\n    from payments.charge import Card\n\n\ndef bill(c: \"Card\", d: Card):\n    pass\n"}},
		"py typing.TYPE_CHECKING": {want: pass, base: py, pr: map[string]string{
			"src/billing/run.py": "import typing\n\nif typing.TYPE_CHECKING:\n    import payments.charge\n"}},
		"py else of type checking": {want: block, base: py, pr: map[string]string{
			"src/billing/run.py": "from typing import TYPE_CHECKING\n\nif TYPE_CHECKING:\n    x = 1\nelse:\n    from payments.charge import charge\n"}},
		"py type checking and a real import": {want: block, base: py, pr: map[string]string{
			"src/billing/run.py": "from typing import TYPE_CHECKING\n\nif TYPE_CHECKING:\n    from payments.charge import charge\n\n\ndef bill():\n    from payments.charge import charge\n    charge()\n"}},

		"d.ts":           {want: pass, base: map[string]string{"src/payments/types.d.ts": types}, pr: map[string]string{"src/billing/run.ts": useType}},
		"d.ts re-export": {want: pass, base: map[string]string{"src/payments/types.d.ts": types}, pr: map[string]string{"src/billing/run.ts": "export { Money } from \"../payments/types\";\n"}},
		"d.ts beside its code": {want: block, base: map[string]string{"src/payments/pay.d.ts": "export function pay(): void;\n", "src/payments/pay.js": "export function pay() {}\n"},
			pr: map[string]string{"src/billing/run.ts": "import { pay } from \"../payments/pay.js\";\nexport const later = [pay];\n"}},
		"call into a d.ts": {want: block, base: map[string]string{"src/payments/pay.d.ts": "export function pay(): void;\n"},
			pr: map[string]string{"src/billing/run.ts": "import { pay } from \"../payments/pay\";\npay();\n"}},

		"vitest config":             {want: pass, pr: map[string]string{"src/billing/tests/pay.ts": helper, "vitest.config.ts": "import { pay } from \"./src/billing/tests/pay\";\nexport default { pay };\n"}},
		"story":                     {want: pass, pr: map[string]string{"src/billing/tests/pay.ts": helper, "src/billing/Bill.stories.ts": "import { pay } from \"./tests/pay\";\nexport const Bill = () => pay();\n"}},
		"story that calls payments": {want: block, pr: map[string]string{"src/billing/Bill.stories.ts": callFromBilling}},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, ruled()) })
	}
}

func TestReviewReadsLoadersAndManifests(t *testing.T) {
	const (
		goPay  = "package payments\n\nfunc Charge() {}\n"
		goUtil = "package billing\n\nimport \"ex.com/a/src/money\"\n\nfunc Bill() { money.Round() }\n"
	)
	py := map[string]string{"src/payments/__init__.py": "", "src/payments/charge.py": "def charge():\n    pass\n"}
	java := func(body string) map[string]string {
		return map[string]string{"src/billing/Run.java": "package com.a.run;\n\npublic class Run {\n  void f() throws Exception { " + body + " }\n}\n"}
	}
	javaPay := map[string]string{"src/payments/Pay.java": "package com.a.pay;\n\npublic class Pay {}\n"}
	for name, g := range map[string]gate{
		"go.mod with a comment on its module": {want: pass, base: map[string]string{"go.mod": "module ex.com/a // note\n\ngo 1.22\n", "src/payments/charge.go": goPay, "src/money/m.go": "package money\n\nfunc Round() {}\n"},
			pr: map[string]string{"src/billing/run.go": goUtil}},
		"renovate extends":  {want: pass, pr: map[string]string{"renovate.json": "{\"extends\": [\"config:recommended\"]}\n"}},
		"eslint extends":    {want: pass, pr: map[string]string{".eslintrc.json": "{\"extends\": \"airbnb\"}\n"}},
		"tsconfig extends":  {want: ask, pr: map[string]string{"tsconfig.build.json": "{\"extends\": \"@acme/base\"}\n"}},
		"jsconfig extends":  {want: ask, pr: map[string]string{"jsconfig.json": "{\"extends\": \"@acme/base\"}\n"}},
		"shared ts options": {want: ask, pr: map[string]string{"config/base.json": "{\"extends\": \"@acme/base\", \"compilerOptions\": {}}\n"}},
		"java charset":      {want: pass, base: javaPay, pr: java("Charset.forName(\"UTF-8\"); java.nio.charset.Charset.forName(\"UTF-8\");")},
		"java class loader": {want: ask, base: javaPay, pr: java("Class.forName(\"com.a.pay.Pay\");")},
		"py importlib was already there": {want: ask, base: withFile(py, "src/billing/run.py", "import importlib\n"),
			pr: map[string]string{"src/billing/run.py": "import importlib\nimportlib.import_module(\"payments.charge\").charge(1)\n"}},
		"py import_string": {want: ask, base: withFile(py, "src/billing/run.py", "from django.utils.module_loading import import_string\n"),
			pr: map[string]string{"src/billing/run.py": "from django.utils.module_loading import import_string\nimport_string(\"payments.charge.charge\")(1)\n"}},
		"py old importlib call": {want: pass, base: withFile(py, "src/billing/run.py", "import importlib\nimportlib.import_module(\"json\")\n"),
			pr: map[string]string{"src/billing/run.py": "import importlib\nx = 1\nimportlib.import_module(\"json\")\n"}},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); g.check(t, ruled()) })
	}
}

func withFile(files map[string]string, p, body string) map[string]string {
	files = maps.Clone(files)
	files[p] = body
	return files
}
