// Package docs holds Diffora's documentation as Markdown files and renders it
// for the website: an HTML page per document, the raw Markdown, and the
// llms.txt files that tell AI agents what is here.
package docs

import (
	"embed"
	"html"
	"strings"

	"github.com/Diffora-dev/diffora/internal/mdhtml"
)

//go:embed *.md
var files embed.FS

// Page is one document on the site.
type Page struct {
	Slug    string // address: /docs/<Slug>; the file is <Slug>.md
	Title   string
	Summary string // one line, for the index and llms.txt
	Section string
}

// Pages lists the documents in reading order. A Markdown file in this folder
// that is not listed here is not published.
var Pages = []Page{
	{"overview", "Overview", "What Diffora is: a code review experience for the era of coding agents, and what it gives you for a pull request.", "Getting started"},
	{"quickstart", "Quickstart", "Install Diffora, draft a station file and open your first pull request.", "Getting started"},
	{"station-file", "Station file", "The .diffora/stations.yaml format: stations, globs, edges, ownership and every check code.", "Concepts"},
	{"reading-a-review", "Reading a review", "What the review panel, the route and the map on a Diffora page show, and how to read them.", "Concepts"},
	{"viewing-a-pr", "Viewing a pull request", "Open a branch or GitHub PR as a map with map, view or serve, and fix unowned files from the page.", "Guides"},
	{"cli-reference", "CLI reference", "Every command, flag, exit code, config key and environment variable.", "Reference"},
	{"agent-guide", "Agent guide", "How AI agents and automation should run Diffora, read its output and edit its files.", "For agents"},
	{"development", "Development", "Build and test Diffora, and find your way around the code.", "Contributing"},
}

// Find returns the page for a slug.
func Find(slug string) (Page, bool) {
	for _, p := range Pages {
		if p.Slug == slug {
			return p, true
		}
	}
	return Page{}, false
}

// Markdown returns the source of a page.
func Markdown(slug string) ([]byte, bool) {
	if _, ok := Find(slug); !ok {
		return nil, false
	}
	b, err := files.ReadFile(slug + ".md")
	return b, err == nil
}

// LLMS returns llms.txt: a short index of the documentation. base is the
// site's address without a trailing slash, for example "https://diffora.dev".
func LLMS(base string) []byte {
	var b strings.Builder
	b.WriteString("# Diffora\n\n")
	b.WriteString("> Diffora is a code review experience built for the era of coding agents, where a pull request can hold more code than a person can read line by line. It gives a pull request a written review, a reading route, a map of the system and call tracing. These docs cover installing it, writing the station file that describes a repository, reading a review, and the command line.\n\n")
	section := ""
	for _, p := range Pages {
		if p.Section != section {
			section = p.Section
			b.WriteString("## " + section + "\n\n")
		}
		b.WriteString("- [" + p.Title + "](" + base + "/docs/" + p.Slug + ".md): " + p.Summary + "\n")
		// a blank line between sections
		if next := nextSection(p.Slug); next != section {
			b.WriteString("\n")
		}
	}
	b.WriteString("## Optional\n\n- [All documentation in one file](" + base + "/llms-full.txt): every page above, concatenated\n")
	return []byte(b.String())
}

func nextSection(slug string) string {
	for i, p := range Pages {
		if p.Slug == slug {
			if i+1 < len(Pages) {
				return Pages[i+1].Section
			}
			return ""
		}
	}
	return ""
}

// LLMSFull returns every page as one Markdown document.
func LLMSFull(base string) []byte {
	var b strings.Builder
	b.WriteString("# Diffora documentation\n\n")
	for _, p := range Pages {
		md, _ := Markdown(p.Slug)
		b.WriteString("<!-- " + base + "/docs/" + p.Slug + ".md -->\n\n")
		b.Write(md)
		b.WriteString("\n\n---\n\n")
	}
	return []byte(b.String())
}

// Render returns the HTML page for a slug.
func Render(slug string) ([]byte, bool) {
	p, ok := Find(slug)
	if !ok {
		return nil, false
	}
	md, ok := Markdown(slug)
	if !ok {
		return nil, false
	}
	body, heads := mdhtml.Render(string(md))

	var nav strings.Builder
	section := ""
	for _, q := range Pages {
		if q.Section != section {
			if section != "" {
				nav.WriteString("</div>")
			}
			section = q.Section
			nav.WriteString(`<div class="grp"><div class="gl">` + html.EscapeString(section) + `</div>`)
		}
		cls := ""
		if q.Slug == slug {
			cls = ` class="on" aria-current="page"`
		}
		nav.WriteString(`<a` + cls + ` href="/docs/` + q.Slug + `">` + html.EscapeString(q.Title) + `</a>`)
	}
	nav.WriteString("</div>")

	var toc strings.Builder
	for _, h := range heads {
		if h.Level == 2 {
			toc.WriteString(`<a href="#` + h.ID + `">` + html.EscapeString(h.Text) + `</a>`)
		}
	}

	prevNext := ""
	for i, q := range Pages {
		if q.Slug != slug {
			continue
		}
		if i > 0 {
			prevNext += `<a class="pn" href="/docs/` + Pages[i-1].Slug + `"><span>Previous</span>` + html.EscapeString(Pages[i-1].Title) + `</a>`
		} else {
			prevNext += `<span></span>`
		}
		if i+1 < len(Pages) {
			prevNext += `<a class="pn nx" href="/docs/` + Pages[i+1].Slug + `"><span>Next</span>` + html.EscapeString(Pages[i+1].Title) + `</a>`
		}
	}

	r := strings.NewReplacer(
		"__TITLE__", html.EscapeString(p.Title),
		"__SUMMARY__", html.EscapeString(p.Summary),
		"__SLUG__", p.Slug,
		"__NAV__", nav.String(),
		"__TOC__", toc.String(),
		"__BODY__", body,
		"__PREVNEXT__", prevNext,
	)
	return []byte(r.Replace(pageHTML)), true
}

const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>__TITLE__ · Diffora docs</title>
<meta name="description" content="__SUMMARY__">
<link rel="alternate" type="text/markdown" href="/docs/__SLUG__.md">
<link rel="icon" href="data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 28 28'%3E%3Crect width='28' height='28' rx='8' fill='%235B5BD6'/%3E%3Cpath d='M7 20 L12 20 L17 9 L21 9' fill='none' stroke='%23fff' stroke-width='2.5' stroke-linecap='round' stroke-linejoin='round'/%3E%3Ccircle cx='7' cy='20' r='2.5' fill='%23fff'/%3E%3Ccircle cx='21' cy='9' r='2.5' fill='%23fff'/%3E%3C/svg%3E">
<style>
:root{--white:#fff;--g50:#F9F9FB;--g100:#F2F2F5;--g200:#E0E0E6;--g300:#C8C8D0;--g500:#6A6A7C;--g600:#55555F;--g700:#3A3A42;--g800:#1A1A1F;--purple:#5B5BD6;--purple-light:#EEEEFB;--blue:#3C62E7;
--font:'IBM Plex Sans',system-ui,-apple-system,'Segoe UI',sans-serif;--mono:'IBM Plex Mono',ui-monospace,SFMono-Regular,Menlo,monospace}
*{box-sizing:border-box}
html,body{margin:0}
body{font-family:var(--font);color:var(--g800);background:var(--white);min-height:100vh;display:flex;flex-direction:column}
a{color:var(--blue);text-decoration:none}a:hover{text-decoration:underline}
nav.top{height:60px;border-bottom:1px solid var(--g200);display:flex;align-items:center;justify-content:space-between;padding:0 32px;gap:24px;position:sticky;top:0;background:var(--white);z-index:5}
.brand{display:flex;align-items:center;gap:10px;font-weight:600;font-size:15px;color:var(--g800)}.brand:hover{text-decoration:none}
.logo{width:28px;height:28px;border-radius:8px;background:var(--purple);display:block}
.crumb{font-size:13px;font-weight:500;color:var(--g600);margin-left:18px;padding-left:18px;border-left:1px solid var(--g200)}
.raw{font-size:12px;font-weight:500;color:var(--g500);border:1px solid var(--g200);border-radius:8px;padding:6px 10px}
.raw:hover{text-decoration:none;color:var(--g800);background:var(--g50)}
.wrap{flex:1;display:grid;grid-template-columns:240px minmax(0,1fr) 200px;gap:40px;max-width:1280px;width:100%;margin:0 auto;padding:0 32px}
aside{position:sticky;top:60px;align-self:start;max-height:calc(100vh - 60px);overflow:auto;padding:28px 0}
.grp{margin-bottom:22px}
.gl{font-size:11px;font-weight:600;letter-spacing:.08em;text-transform:uppercase;color:var(--g500);margin-bottom:6px}
.side a{display:block;font-size:13px;color:var(--g600);padding:6px 10px;margin-left:-10px;border-radius:8px}
.side a:hover{background:var(--g50);color:var(--g800);text-decoration:none}
.side a.on{background:var(--purple-light);color:var(--purple);font-weight:600}
.toc a{display:block;font-size:12px;line-height:18px;color:var(--g500);padding:4px 0}
.toc a:hover{color:var(--g800);text-decoration:none}
main{padding:40px 0 64px;min-width:0;max-width:760px}
main h1{font-size:34px;line-height:42px;letter-spacing:-.01em;font-weight:600;margin:0 0 20px}
main h2{font-size:22px;line-height:30px;font-weight:600;margin:40px 0 12px;padding-top:8px;scroll-margin-top:80px}
main h3{font-size:16px;line-height:24px;font-weight:600;margin:28px 0 8px;scroll-margin-top:80px}
main p,main li{font-size:15px;line-height:25px;color:var(--g700)}
main p{margin:0 0 14px}
main ul,main ol{margin:0 0 16px;padding-left:22px}main li{margin:3px 0}
main code{font:13px var(--mono);background:var(--g100);border-radius:5px;padding:1px 5px}
main pre{background:var(--g800);color:#E8E8F0;border-radius:10px;padding:14px 16px;overflow:auto;margin:0 0 18px}
main pre code{background:none;padding:0;font-size:13px;line-height:21px;color:inherit}
.tbl{overflow:auto;margin:0 0 18px;border:1px solid var(--g200);border-radius:10px}
table{border-collapse:collapse;width:100%;font-size:13px}
th{text-align:left;background:var(--g50);font-weight:600;color:var(--g800)}
th,td{padding:9px 12px;border-bottom:1px solid var(--g100);vertical-align:top;line-height:20px}
tr:last-child td{border-bottom:0}td{color:var(--g700)}
blockquote{margin:0 0 16px;padding:2px 16px;border-left:3px solid var(--purple);background:var(--g50)}
.pns{display:flex;justify-content:space-between;gap:16px;margin-top:48px}
.pn{flex:1;max-width:48%;border:1px solid var(--g200);border-radius:10px;padding:12px 16px;font-size:14px;font-weight:600;color:var(--g800)}
.pn span{display:block;font-size:11px;font-weight:500;color:var(--g500);margin-bottom:2px}
.pn.nx{text-align:right;margin-left:auto}.pn:hover{background:var(--g50);text-decoration:none}
footer{border-top:1px solid var(--g200);height:56px;padding:0 32px;display:flex;align-items:center;justify-content:space-between;font-size:12px;color:var(--g500)}
footer a{color:var(--g600)}
@media(max-width:1020px){.wrap{grid-template-columns:200px minmax(0,1fr);gap:28px}.toc{display:none}}
@media(max-width:720px){nav.top{padding:0 16px}.crumb{display:none}.wrap{display:block;padding:0 16px}aside{position:static;max-height:none;padding:16px 0 0;border-bottom:1px solid var(--g200)}.grp{margin-bottom:12px}main h1{font-size:28px;line-height:36px}footer{padding:0 16px}}
</style>
</head>
<body>
<nav class="top">
  <div style="display:flex;align-items:center">
    <a class="brand" href="/"><span class="logo" aria-hidden="true"><svg viewBox="0 0 28 28" width="28" height="28"><path d="M7 20 L12 20 L17 9 L21 9" fill="none" stroke="#fff" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"/><circle cx="7" cy="20" r="2.5" fill="#fff"/><circle cx="21" cy="9" r="2.5" fill="#fff"/></svg></span>Diffora</a>
    <a class="crumb" href="/docs" style="color:var(--g600)">Docs</a>
  </div>
  <a class="raw" href="/docs/__SLUG__.md">View as Markdown</a>
</nav>
<div class="wrap">
  <aside class="side">__NAV__</aside>
  <main>
__BODY__
    <div class="pns">__PREVNEXT__</div>
  </main>
  <aside class="toc"><div class="gl">On this page</div>__TOC__</aside>
</div>
<footer><span>Diffora documentation</span><span><a href="/llms.txt">llms.txt</a> · <a href="/llms-full.txt">llms-full.txt</a></span></footer>
</body>
</html>
`
