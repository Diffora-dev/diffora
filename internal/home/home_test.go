package home

import (
	"strings"
	"testing"
)

func TestRenderEscapes(t *testing.T) {
	const evil = `"><script>alert(1)</script>`
	for _, tc := range []struct {
		name  string
		state State
		attr  string
	}{
		{"message", State{Mode: ModeFailed, Message: evil}, "data-message"},
		{"url", State{Mode: ModeOpening, URL: evil}, "data-url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := string(Render(tc.state))
			if strings.Contains(page, `"><script>`) {
				t.Fatalf("raw %q reached the page", `"><script>`)
			}
			if want := tc.attr + `="&#34;&gt;&lt;script&gt;alert(1)&lt;/script&gt;"`; !strings.Contains(page, want) {
				t.Fatalf("page lacks %s", want)
			}
		})
	}
}
