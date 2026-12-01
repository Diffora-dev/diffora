package docs

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/mdhtml"
)

func TestEveryPageRenders(t *testing.T) {
	for _, p := range Pages {
		if _, ok := Markdown(p.Slug); !ok {
			t.Errorf("%s: no Markdown file", p.Slug)
		}
		out, ok := Render(p.Slug)
		if !ok || !strings.Contains(string(out), "<h1") {
			t.Errorf("%s: did not render", p.Slug)
		}
	}
	if _, ok := Render("../README"); ok {
		t.Error("unlisted slug rendered")
	}
}

// Internal links must point at a published page, and at a heading that exists.
func TestInternalLinksResolve(t *testing.T) {
	anchors := map[string]map[string]bool{}
	for _, p := range Pages {
		md, _ := Markdown(p.Slug)
		_, heads := mdhtml.Render(string(md))
		set := map[string]bool{}
		for _, h := range heads {
			set[h.ID] = true
		}
		anchors[p.Slug] = set
	}
	link := regexp.MustCompile(`\]\((/docs/[^)#\s]+|#[^)\s]+)?(#[^)\s]+)?\)`)
	for _, p := range Pages {
		md, _ := Markdown(p.Slug)
		for _, m := range link.FindAllStringSubmatch(string(md), -1) {
			path, frag := m[1], m[2]
			if strings.HasPrefix(path, "#") {
				frag, path = path, ""
			}
			target := p.Slug
			if path != "" {
				target = strings.TrimPrefix(path, "/docs/")
				if _, ok := Find(target); !ok {
					t.Errorf("%s: link to unknown page %q", p.Slug, path)
					continue
				}
			}
			if frag != "" && !anchors[target][strings.TrimPrefix(frag, "#")] {
				t.Errorf("%s: link to missing heading %s#%s", p.Slug, target, frag)
			}
		}
	}
}

func TestNoInternalPlanningLanguage(t *testing.T) {
	banned := regexp.MustCompile(`(?i)\bscope [0-9]\b|not built yet|open questions`)
	for _, p := range Pages {
		md, _ := Markdown(p.Slug)
		if m := banned.Find(md); m != nil {
			t.Errorf("%s: internal planning language %q", p.Slug, m)
		}
	}
}

func TestLLMS(t *testing.T) {
	idx := string(LLMS("https://x.test"))
	full := string(LLMSFull("https://x.test"))
	for _, p := range Pages {
		if !strings.Contains(idx, "https://x.test/docs/"+p.Slug+".md") {
			t.Errorf("llms.txt misses %s", p.Slug)
		}
	}
	if !strings.HasPrefix(idx, "# Diffora\n") || !strings.Contains(full, "# CLI reference") {
		t.Error("llms files malformed")
	}
}
