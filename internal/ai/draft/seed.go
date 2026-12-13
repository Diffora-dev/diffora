package draft

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Diffora-dev/diffora/internal/codeanalysis/verify"
)

// SeedStats says what Seed changed.
type SeedStats struct {
	Added    int // edges the code shows that the draft lacked
	Inferred int // draft edges the code does not back, now marked prov: inferred
}

// Seed completes a draft with what the code shows. The model draws the
// connections it can read about; the scan finds the ones the code makes.
//
//   - Every connection the code has between two stations that the draft does
//     not list is added, marked prov: code, with its main names as the label.
//   - Every line the code does not back (nothing found, an outside service,
//     imported but never used, or used only the other way) is marked
//     prov: inferred, so the file records who vouched for it.
//
// rep is the verify report for y. Lines are matched by number, so y must be
// the text rep was made from.
func Seed(y string, rep verify.Report) (string, SeedStats) {
	var st SeedStats
	lines := strings.Split(y, "\n")
	for _, e := range rep.Edges {
		if e.Prov != "" || e.Line < 1 || e.Line > len(lines) {
			continue
		}
		switch e.Status {
		case verify.Solid, verify.Package, verify.Asserted:
			continue
		}
		if next, ok := addProv(lines[e.Line-1], "inferred"); ok {
			lines[e.Line-1] = next
			st.Inferred++
		}
	}
	var adds []string
	for _, m := range rep.Missing {
		if len(m.Calls) == 0 {
			continue
		}
		adds = append(adds, edgeLine(m))
		st.Added++
	}
	if len(adds) == 0 {
		return strings.Join(lines, "\n"), st
	}
	at := -1 // after the last edge line
	for i, ln := range lines {
		if strings.HasPrefix(strings.TrimSpace(ln), "- {from:") {
			at = i
		}
	}
	if at < 0 {
		for i, ln := range lines {
			if strings.TrimSpace(ln) == "edges:" {
				at = i
			}
		}
	}
	if at < 0 {
		return y, SeedStats{}
	}
	out := append([]string(nil), lines[:at+1]...)
	out = append(out, adds...)
	out = append(out, lines[at+1:]...)
	return strings.Join(out, "\n"), st
}

// addProv puts prov: p at the end of a one-line edge.
func addProv(line, p string) (string, bool) {
	trim := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(trim, "- {") || strings.Contains(line, "prov:") {
		return line, false
	}
	open := len(line) - len(trim) + 2
	end := matchBrace(line, open)
	if end < 0 {
		return line, false
	}
	return line[:end] + ", prov: " + p + line[end:], true
}

func edgeLine(m verify.Missing) string {
	label := seedLabel(m)
	site := m.Calls[0]
	return fmt.Sprintf("  - {from: %s, to: %s, label: %s, prov: code}   # %s:%d", m.From, m.To, quoteIfNeeded(label), site.File, site.Line)
}

// seedLabel names a connection by the things it uses most. Functions, classes
// and values come before types; the name "default" stands for the file it
// lands on; a connection that only passes types reads "types A, B".
func seedLabel(m verify.Missing) string {
	type item struct {
		name string
		typ  bool
	}
	count := map[item]int{}
	for _, s := range m.Calls {
		name := s.Symbol
		if m.Package || name == "" {
			name = s.Callee
		}
		if name == "default" && s.To != "" {
			name = strings.TrimSuffix(path.Base(s.To), path.Ext(s.To))
		}
		if name != "" {
			count[item{name, s.Kind == "type" && !m.Package}]++
		}
	}
	items := make([]item, 0, len(count))
	for it := range count {
		items = append(items, it)
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.typ != b.typ {
			return !a.typ
		}
		if count[a] != count[b] {
			return count[a] > count[b]
		}
		return a.name < b.name
	})
	var names []string
	for _, it := range items {
		if len(items) > 0 && items[0].typ || !it.typ {
			names = append(names, it.name)
		}
	}
	prefix := "uses "
	switch {
	case m.Package:
		prefix = "imports "
	case len(items) > 0 && items[0].typ:
		prefix = "types "
	}
	label := ""
	for _, n := range names {
		next := n
		if label != "" {
			next = label + ", " + n
		}
		if utf8.RuneCountInString(prefix+next) > 30 {
			break
		}
		label = next
	}
	if label == "" {
		return strings.TrimSpace(prefix + "code")
	}
	return prefix + label
}
