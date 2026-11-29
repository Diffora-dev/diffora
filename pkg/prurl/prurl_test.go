package prurl

import (
	"errors"
	"testing"
)

func TestParse(t *testing.T) {
	ok := []struct{ in, path string }{
		{"https://github.com/stripe-labs/payments/pull/438", "/stripe-labs/payments/pull/438"},
		{"github.com/stripe-labs/payments/pull/438/", "/stripe-labs/payments/pull/438"},
		{"  https://www.github.com/o/r/pull/7/files?diff=split#top ", "/o/r/pull/7/files"},
		{"https://github.com/o/r/pull/7/commits/9F3A2C1", "/o/r/pull/7/commits/9f3a2c1"},
		{"diffora.dev/o/r/pull/7", "/o/r/pull/7"},
		{"http://localhost:8080/o/r.js/pull/7", "/o/r.js/pull/7"},
		{"https://github.com/o/r/pull/7/checks", "/o/r/pull/7"},
	}
	for _, c := range ok {
		ref, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.in, err)
			continue
		}
		if ref.Path() != c.path {
			t.Errorf("Parse(%q).Path() = %q, want %q", c.in, ref.Path(), c.path)
		}
	}
	bad := []struct{ in, kind string }{
		{"", KindEmpty},
		{"   ", KindEmpty},
		{"https://gitlab.com/o/r/pull/7", KindNotGitHub},
		{"not a url", KindNotGitHub},
		{"https://github.com/o/r/issues/12", KindIssue},
		{"https://github.com/o/r/actions/runs/1", KindNotPR},
		{"https://github.com/o/r", KindPartial},
		{"https://github.com/o/r/pull", KindPartial},
		{"https://github.com/o/r/pull/abc", KindBadNumber},
		{"https://github.com/o/r/pull/0", KindBadNumber},
		{"https://github.com/-bad/r/pull/1", KindNotPR},
		{"https://github.com/o/../pull/1", KindNotPR},
	}
	for _, c := range bad {
		_, err := Parse(c.in)
		var pe *Error
		if !errors.As(err, &pe) {
			t.Errorf("Parse(%q) = %v, want an *Error", c.in, err)
			continue
		}
		if pe.Kind != c.kind {
			t.Errorf("Parse(%q) kind = %q, want %q", c.in, pe.Kind, c.kind)
		}
	}
}
