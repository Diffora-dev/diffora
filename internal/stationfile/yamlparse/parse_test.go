package yamlparse

import "testing"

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
