package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// fakeTS reports one import and call from payments into ledger.
type fakeTS struct{}

func (fakeTS) Handles(p string) bool { return strings.HasSuffix(p, ".ts") }
func (fakeTS) Parse(p string, _ []byte) (lang.File, error) {
	switch p {
	case "src/payments/refund.ts":
		return lang.File{Path: p,
			Imports: []lang.Import{{Module: "../ledger/book", Specs: []lang.Spec{{Imported: "record", Local: "record"}}, Line: 1}},
			Calls:   []lang.Call{{Callee: "record", Name: "record", Root: "record", Line: 3, In: "refund"}},
			Defs:    []lang.Def{{Name: "refund", Kind: "function", StartLine: 2, EndLine: 5}}}, nil
	case "src/ledger/book.ts":
		return lang.File{Path: p, Defs: []lang.Def{{Name: "record", Kind: "function", StartLine: 1, EndLine: 4}}}, nil
	}
	return lang.File{Path: p}, nil
}

func TestInitSeedsEdgesFromTheCode(t *testing.T) {
	old := parsers.New
	parsers.New = func() lang.Parser { return fakeTS{} }
	defer func() { parsers.New = old }()

	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	write(t, dir, "src/payments/refund.ts", "x")
	write(t, dir, "src/ledger/book.ts", "x")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	bin := fakeClaude(t, `stations:
  - {id: payments, name: Payments, files: ["src/payments/**"]}
  - {id: ledger, name: Ledger, files: ["src/ledger/**"]}
  - {id: stripe, name: Stripe}
edges:
  - {from: payments, to: stripe, label: creates charge}
hide: [".diffora/**"]
`)
	var out, errw bytes.Buffer
	if code := run([]string{"init", "-C", dir, "-backend", "claude", "-claude-bin", bin}, &out, &errw); code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out.String(), errw.String())
	}
	got, err := os.ReadFile(filepath.Join(dir, ".diffora", "stations.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"{from: payments, to: stripe, label: creates charge, prov: inferred}",
		"{from: payments, to: ledger, label: uses record, prov: code}   # src/payments/refund.ts:3",
	} {
		if !strings.Contains(string(got), want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(errw.String(), "Added 1 connections") {
		t.Errorf("progress message:\n%s", errw.String())
	}
	if !strings.Contains(out.String(), "2 edges") {
		t.Errorf("summary should count the seeded edge:\n%s", out.String())
	}
}
