package yamlsubset

import "testing"

func TestFlowStyle(t *testing.T) {
	src := `stations:
  - {id: checkout, name: Checkout, files: ["src/checkout/**"]}  # comment
  - {id: stripe,   name: Stripe}
edges:
  - {from: checkout, to: stripe, label: charges card}
hide: [".github/**", 'docs/**']
`
	root, errs := Parse(src)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	st := root.Get("stations")
	if st.Kind != Seq || len(st.Items) != 2 {
		t.Fatalf("stations: %+v", st)
	}
	if got := st.Items[0].Get("files").Items[0].Value; got != "src/checkout/**" {
		t.Errorf("files[0] = %q", got)
	}
	if got := root.Get("edges").Items[0].Get("label").Value; got != "charges card" {
		t.Errorf("label = %q", got)
	}
	h := root.Get("hide")
	if len(h.Items) != 2 || h.Items[1].Value != "docs/**" {
		t.Errorf("hide = %+v", h)
	}
}

func TestBlockStyle(t *testing.T) {
	src := `stations:
  - id: checkout
    name: Checkout
    files:
      - src/checkout/**
      - "src/shared/*"
  - id: stripe
    name: Stripe
edges:
  - from: checkout
    to: stripe
hide:
- docs/**
`
	root, errs := Parse(src)
	if len(errs) > 0 {
		t.Fatalf("errors: %v", errs)
	}
	st := root.Get("stations")
	if len(st.Items) != 2 {
		t.Fatalf("want 2 stations, got %d", len(st.Items))
	}
	files := st.Items[0].Get("files")
	if len(files.Items) != 2 || files.Items[1].Value != "src/shared/*" {
		t.Errorf("files = %+v", files)
	}
	if st.Items[1].Get("files") != nil {
		t.Error("outside station should have no files")
	}
	if got := root.Get("hide").Items[0].Value; got != "docs/**" {
		t.Errorf("hide[0] = %q", got)
	}
}

func TestHashInsideQuotes(t *testing.T) {
	root, errs := Parse(`a: "x # not a comment" # real comment` + "\n")
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if got := root.Get("a").Value; got != "x # not a comment" {
		t.Errorf("got %q", got)
	}
}

func TestDuplicateKeyKeepsParsing(t *testing.T) {
	src := `stations:
  - id: a
    id: b
    name: A
  - {id: c, name: C}
edges:
  - {from: a, to: c, from: a}
`
	root, errs := Parse(src)
	if len(errs) != 2 || errs[0].Code != "duplicate-key" || errs[0].Line != 3 || errs[1].Code != "duplicate-key" || errs[1].Line != 7 {
		t.Fatalf("errors: %v", errs)
	}
	if st, e := root.Get("stations"), root.Get("edges"); st == nil || len(st.Items) != 2 || e == nil || len(e.Items) != 1 {
		t.Fatalf("tree: stations %+v, edges %+v", st, e)
	}
}

func TestScalars(t *testing.T) {
	cases := []struct{ src, want string }{
		{`a: it's ok # c`, "it's ok"},
		{`a: rock 'n roll # c`, "rock 'n roll"},
		{`a: one, 'two # c`, "one, 'two"},
		{`a: "x # y" # z`, "x # y"},
		{`a: 'x # y' # z`, "x # y"},
		{`a: 'it''s # x'`, "it's # x"},
		{`a: "\u00e9"`, "é"},
		{`a: http://x`, "http://x"},
		{`a: - x`, "- x"},
	}
	for _, c := range cases {
		root, errs := Parse(c.src + "\n")
		if len(errs) > 0 {
			t.Errorf("%s: %v", c.src, errs)
			continue
		}
		if got := root.Get("a").Value; got != c.want {
			t.Errorf("%s: got %q, want %q", c.src, got, c.want)
		}
	}
	root, errs := Parse("a: [it's, \"# b\"] # c\nb: {k: \"# d\", \"# e\": f}\n")
	if len(errs) > 0 || root.Get("a").Items[1].Value != "# b" || root.Get("b").Get("# e").Value != "f" {
		t.Errorf("flow quotes: %v", errs)
	}
	root, errs = Parse("a: {k: 'Bob''s # list'}\n")
	if len(errs) > 0 || root.Get("a").Get("k").Value != "Bob's # list" {
		t.Errorf("flow doubled quote: %v", errs)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		name, src, code string
	}{
		{"duplicate key", "a: 1\na: 2\n", "duplicate-key"},
		{"duplicate flow key", "a: {x: 1, x: 2}\n", "duplicate-key"},
		{"tab", "a:\n\t- b\n", "bad-yaml"},
		{"empty", "# only a comment\n", "bad-yaml"},
		{"anchor", "a: &x 1\n", "bad-yaml"},
		{"unterminated", "a: \"oops\n", "bad-yaml"},
		{"unclosed flow", "a: {x: 1\n", "bad-yaml"},
		{"stray text", "a: [1] junk\n", "bad-yaml"},
		{"bad indent", "a: 1\n  b: 2\n", "bad-yaml"},
		{"doc marker", "---\na: 1\n", "bad-yaml"},
		{"colon in plain value", "a: b: c\n", "bad-yaml"},
		{"nested dash", "a:\n  - - x\n", "bad-yaml"},
		{"nested dash with key", "a:\n  - - x: 1\n", "bad-yaml"},
		{"short unicode escape", "a: \"\\u00\"\n", "bad-yaml"},
		{"surrogate escape", "a: \"\\ud800\"\n", "bad-yaml"},
	}
	for _, c := range cases {
		_, errs := Parse(c.src)
		found := false
		for _, e := range errs {
			if e.Code == c.code {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want %s, got %v", c.name, c.code, errs)
		}
	}
}
