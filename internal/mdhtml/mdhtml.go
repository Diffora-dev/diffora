// Package mdhtml turns the Markdown used in Diffora's docs into HTML. It
// supports only what those pages use: headings, paragraphs, bullet and numbered
// lists, fenced code, tables, block quotes, links, code spans, bold and italics.
// All text is escaped; a link is kept only if it is http(s), mailto, or a path
// or anchor on this site.
package mdhtml

import (
	"html"
	"regexp"
	"strings"
)

// Heading is a heading found while rendering, for building a contents list.
type Heading struct {
	Level int
	ID    string
	Text  string
}

// Render returns the HTML for src and the h2/h3 headings in it.
func Render(src string) (string, []Heading) {
	var out strings.Builder
	var heads []Heading
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	seen := map[string]int{}

	for i := 0; i < len(lines); {
		line := lines[i]
		trim := strings.TrimSpace(line)
		switch {
		case trim == "":
			i++
		case strings.HasPrefix(trim, "```"):
			lang := strings.TrimSpace(strings.TrimPrefix(trim, "```"))
			i++
			var code []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				code = append(code, lines[i])
				i++
			}
			i++ // closing fence
			cls := ""
			if lang != "" {
				cls = ` class="lang-` + html.EscapeString(lang) + `"`
			}
			out.WriteString("<pre><code" + cls + ">" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case headingLevel(trim) > 0:
			lvl := headingLevel(trim)
			text := strings.TrimSpace(trim[lvl:])
			id := slug(text)
			if n := seen[id]; n > 0 {
				seen[id]++
				id = id + "-" + string(rune('0'+n))
			} else {
				seen[id] = 1
			}
			if lvl == 2 || lvl == 3 {
				heads = append(heads, Heading{lvl, id, stripInline(text)})
			}
			out.WriteString("<h" + itoa(lvl) + ` id="` + id + `">` + inline(text) + "</h" + itoa(lvl) + ">\n")
			i++
		case strings.HasPrefix(trim, "|") && i+1 < len(lines) && isSeparator(lines[i+1]):
			head := cells(trim)
			i += 2
			out.WriteString("<div class=\"tbl\"><table><thead><tr>")
			for _, c := range head {
				out.WriteString("<th>" + inline(c) + "</th>")
			}
			out.WriteString("</tr></thead><tbody>\n")
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
				out.WriteString("<tr>")
				for _, c := range cells(strings.TrimSpace(lines[i])) {
					out.WriteString("<td>" + inline(c) + "</td>")
				}
				out.WriteString("</tr>\n")
				i++
			}
			out.WriteString("</tbody></table></div>\n")
		case strings.HasPrefix(trim, ">"):
			var q []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
				i++
			}
			out.WriteString("<blockquote><p>" + inline(strings.Join(q, " ")) + "</p></blockquote>\n")
		case listMarker(line) != "":
			i = renderList(&out, lines, i)
		default:
			var p []string
			for i < len(lines) {
				t := strings.TrimSpace(lines[i])
				if t == "" || strings.HasPrefix(t, "```") || headingLevel(t) > 0 || strings.HasPrefix(t, ">") || listMarker(lines[i]) != "" ||
					(strings.HasPrefix(t, "|") && i+1 < len(lines) && isSeparator(lines[i+1])) {
					break
				}
				p = append(p, t)
				i++
			}
			out.WriteString("<p>" + inline(strings.Join(p, " ")) + "</p>\n")
		}
	}
	return out.String(), heads
}

var (
	bulletRe  = regexp.MustCompile(`^(\s*)[-*] +`)
	numberRe  = regexp.MustCompile(`^(\s*)\d+\. +`)
	headingRe = regexp.MustCompile(`^(#{1,6}) +`)
)

func headingLevel(t string) int {
	m := headingRe.FindStringSubmatch(t)
	if m == nil {
		return 0
	}
	return len(m[1])
}

// listMarker returns "ul" or "ol" if the line starts a list item.
func listMarker(line string) string {
	switch {
	case bulletRe.MatchString(line):
		return "ul"
	case numberRe.MatchString(line):
		return "ol"
	}
	return ""
}

func indentOf(line string) int { return len(line) - len(strings.TrimLeft(line, " ")) }

func itemText(line string) string {
	if m := bulletRe.FindString(line); m != "" {
		return line[len(m):]
	}
	if m := numberRe.FindString(line); m != "" {
		return line[len(m):]
	}
	return line
}

// renderList writes one list (with nested lists) and returns the next line.
func renderList(out *strings.Builder, lines []string, i int) int {
	base := indentOf(lines[i])
	kind := listMarker(lines[i])
	out.WriteString("<" + kind + ">\n")
	for i < len(lines) {
		line := lines[i]
		if strings.TrimSpace(line) == "" {
			// a blank line ends the list unless the next line continues it
			if i+1 < len(lines) && listMarker(lines[i+1]) != "" && indentOf(lines[i+1]) >= base {
				i++
				continue
			}
			break
		}
		if indentOf(line) < base || (indentOf(line) == base && listMarker(line) == "") {
			break
		}
		if indentOf(line) > base {
			break // nested content is consumed below, so this is stray
		}
		if listMarker(line) != kind {
			break
		}
		text := itemText(line)
		i++
		// continuation lines and nested lists belong to this item
		var nested strings.Builder
		for i < len(lines) {
			n := lines[i]
			if strings.TrimSpace(n) == "" {
				break
			}
			if indentOf(n) > base && listMarker(n) != "" {
				i = renderList(&nested, lines, i)
				continue
			}
			if indentOf(n) > base {
				text += " " + strings.TrimSpace(n)
				i++
				continue
			}
			break
		}
		out.WriteString("<li>" + inline(text) + nested.String() + "</li>\n")
	}
	out.WriteString("</" + kind + ">\n")
	return i
}

func isSeparator(line string) bool {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") {
		return false
	}
	for _, c := range cells(t) {
		c = strings.Trim(c, " :")
		if c == "" || strings.Trim(c, "-") != "" {
			return false
		}
	}
	return true
}

// cells splits a table row on pipes that are not inside a code span.
func cells(row string) []string {
	row = strings.TrimSpace(row)
	row = strings.TrimPrefix(row, "|")
	row = strings.TrimSuffix(row, "|")
	var out []string
	var cur strings.Builder
	inCode := false
	for i := 0; i < len(row); i++ {
		c := row[i]
		switch {
		case c == '`':
			inCode = !inCode
			cur.WriteByte(c)
		case c == '\\' && i+1 < len(row) && row[i+1] == '|':
			cur.WriteByte('|')
			i++
		case c == '|' && !inCode:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(cur.String()))
}

var (
	codeRe = regexp.MustCompile("`([^`]+)`")
	linkRe = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)\)`)
	boldRe = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	emRe   = regexp.MustCompile(`(^|[^*\w])\*([^*\s][^*]*)\*`)
)

// inline renders code spans, links, bold and italics. It escapes first, so no
// raw HTML in the source survives.
func inline(s string) string {
	var spans []string
	s = codeRe.ReplaceAllStringFunc(s, func(m string) string {
		spans = append(spans, "<code>"+html.EscapeString(m[1:len(m)-1])+"</code>")
		return "\x00" + itoa(len(spans)-1) + "\x00"
	})
	s = html.EscapeString(s)
	s = linkRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := linkRe.FindStringSubmatch(m)
		href := html.UnescapeString(sub[2])
		if !safeHref(href) {
			return sub[1]
		}
		ext := ""
		if strings.HasPrefix(href, "http") {
			ext = ` rel="noopener noreferrer"`
		}
		return `<a href="` + html.EscapeString(href) + `"` + ext + `>` + sub[1] + `</a>`
	})
	s = boldRe.ReplaceAllString(s, "<strong>$1</strong>")
	s = emRe.ReplaceAllString(s, "$1<em>$2</em>")
	for i, sp := range spans {
		s = strings.Replace(s, "\x00"+itoa(i)+"\x00", sp, 1)
	}
	return s
}

func safeHref(h string) bool {
	switch {
	case strings.HasPrefix(h, "https://"), strings.HasPrefix(h, "http://"), strings.HasPrefix(h, "mailto:"):
		return true
	case strings.HasPrefix(h, "/") && !strings.HasPrefix(h, "//"), strings.HasPrefix(h, "#"):
		return true
	}
	return false
}

func stripInline(s string) string {
	s = codeRe.ReplaceAllString(s, "$1")
	s = linkRe.ReplaceAllString(s, "$1")
	return strings.NewReplacer("**", "", "*", "").Replace(s)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slug turns heading text into an anchor id, the way GitHub does for the
// simple cases used here.
func slug(text string) string {
	s := strings.ToLower(stripInline(text))
	s = nonSlug.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
