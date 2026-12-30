package yamlparse

import (
	"strings"
	"testing"
)

func TestParsePreservesOrderValuesAndLines(t *testing.T) {
	n, errs := Parse("# comment\nstations:\n  - {id: alpha, name: 'A: B'}\n  - {id: beta, name: true}\n")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	items := n.Get("stations").Items
	if len(items) != 2 || items[0].Line != 3 || items[0].Get("name").Value != "A: B" || items[1].Get("name").Value != "true" {
		t.Fatalf("unexpected values: %#v", items)
	}
}

func TestParseReportsDuplicateKeyAtItsLine(t *testing.T) {
	_, errs := Parse("stations:\n  - id: alpha\n    id: beta\n")
	if len(errs) != 1 || errs[0].Code != "duplicate-key" || errs[0].Line != 3 {
		t.Fatalf("errors: %#v", errs)
	}
}

func TestParseRejectsInvalidAndMultipleDocuments(t *testing.T) {
	for _, src := range []string{"stations: [", "a: 1\n---\nb: 2", "a: &x value\nb: *x"} {
		_, errs := Parse(src)
		if len(errs) == 0 || errs[0].Code != "bad-yaml" {
			t.Errorf("%q: %#v", src, errs)
		}
	}
}

func TestSyntaxErrorKeepsSourceLine(t *testing.T) {
	for _, src := range []string{
		"a: 1\nb: 2\nc: [1, }\n",
		"a: 1\n---\nb: [1, }\n",
	} {
		_, errs := Parse(src)
		if len(errs) != 1 || errs[0].Code != "bad-yaml" || errs[0].Line != 3 {
			t.Errorf("%q: %#v", src, errs)
		}
	}
}

func TestReviewDiagnostics(t *testing.T) {
	cases := []struct {
		src  string
		line int
	}{
		{"stations:\n  - id: a\n  name: A\nedges: []\n", 3},
		{"stations:\n  - id: a\n    name: A\n   files: [a]\nedges: []\n", 4},
		{"stations:\n  - {id: a, name: A, files: [a]}\nedges:\n  - {from: a, to: b, label: x\n", 4},
		{"stations:\n  - {id: a, name: A, files: [a}\nedges: []\n", 2},
	}
	for _, tc := range cases {
		_, errs := Parse(tc.src)
		if len(errs) != 1 || errs[0].Line != tc.line || strings.HasPrefix(errs[0].Msg, "yaml:") || strings.HasPrefix(errs[0].Msg, "line ") {
			t.Errorf("%q: %#v", tc.src, errs)
		}
	}
}

func TestNullAndGlobDiagnostics(t *testing.T) {
	n, errs := Parse("label: null\ngroup: ~\nquoted: 'null'\n")
	if len(errs) != 0 || n.Get("label").Value != "" || n.Get("group").Value != "" || n.Get("quoted").Value != "null" {
		t.Fatalf("%#v, %#v", n, errs)
	}
	_, errs = Parse("files: [**/*.go]\n")
	if len(errs) != 1 || !strings.Contains(errs[0].Msg, "quote globs that start with `*`") {
		t.Fatalf("%#v", errs)
	}
}

func TestDiagnosticIgnoresQuotedAndCommentedMarkers(t *testing.T) {
	src := "title: 'text [ }' # [\nnotes: \"{ not a delimiter }\"\nplain: a [ bracket\nstations:\n  - id: a\n  name: A\nedges: []\n"
	_, errs := Parse(src)
	if len(errs) != 1 || errs[0].Line != 6 {
		t.Fatalf("%#v", errs)
	}
}

func TestDiagnosticAllowsIndentlessSequenceBeforeError(t *testing.T) {
	src := "items:\n- id: a\nother: []\nstations:\n  - id: a\n  name: A\n"
	_, errs := Parse(src)
	if len(errs) != 1 || errs[0].Line != 6 {
		t.Fatalf("%#v", errs)
	}
}

func TestDiagnosticLocatesUnclosedFlowBeforeUnrelatedKeys(t *testing.T) {
	src := "stations:\n  - {id: a, name: A\nedges: []\nhide: []\n"
	_, errs := Parse(src)
	if len(errs) != 1 || errs[0].Line != 2 {
		t.Fatalf("%#v", errs)
	}
}

func TestDiagnosticIgnoresBlockScalarContents(t *testing.T) {
	src := "description: |- # text\n  [ { unclosed\nstations:\n  - id: a\n  name: A\n"
	_, errs := Parse(src)
	if len(errs) != 1 || errs[0].Line != 5 {
		t.Fatalf("%#v", errs)
	}
}
