package mdhtml

import (
	"strings"
	"testing"
)

func TestRenderBasics(t *testing.T) {
	src := "# Title\n\nSome `code | pipe` and **bold** with [a link](/docs/x#y).\n\n- one\n- two\n  - nested\n\n1. first\n2. second\n\n```sh\ndiffora <x>\n```\n\n| A | B |\n| --- | --- |\n| `a|b` | 2 |\n\n## Part two\n"
	got, heads := Render(src)
	for _, want := range []string{
		`<h1 id="title">Title</h1>`,
		`<code>code | pipe</code>`,
		`<strong>bold</strong>`,
		`<a href="/docs/x#y">a link</a>`,
		"<li>one</li>",
		"<li>two<ul>",
		"<li>nested</li>",
		"<ol>", "<li>second</li>",
		"<pre><code class=\"lang-sh\">diffora &lt;x&gt;</code></pre>",
		"<th>A</th>", "<td><code>a|b</code></td>",
		`<h2 id="part-two">Part two</h2>`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if len(heads) != 1 || heads[0].ID != "part-two" {
		t.Errorf("headings = %+v", heads)
	}
}

func TestRenderEscapesAndFiltersLinks(t *testing.T) {
	got, _ := Render("<script>alert(1)</script> [x](javascript:alert(1)) [y](//evil.test) [z](https://ok.test)")
	if strings.Contains(got, "<script>") {
		t.Errorf("raw HTML survived: %s", got)
	}
	if strings.Contains(got, "javascript:") || strings.Contains(got, "evil.test") {
		t.Errorf("unsafe link kept: %s", got)
	}
	if !strings.Contains(got, `href="https://ok.test"`) {
		t.Errorf("safe link dropped: %s", got)
	}
}

func TestDuplicateHeadingIDs(t *testing.T) {
	got, _ := Render("## Same\n\n## Same\n")
	if !strings.Contains(got, `id="same"`) || !strings.Contains(got, `id="same-1"`) {
		t.Errorf("ids not unique: %s", got)
	}
}
