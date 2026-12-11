package draft

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// flowKeys are the keys a station or edge line can carry. A value runs until
// the next ", <key>:" at the top level, so a comma inside a label does not end it.
var flowKeys = []string{"id", "name", "group", "files", "packages", "from", "to", "label", "prov"}

// Normalize quotes plain values in the one-line `- {key: value, ...}` entries
// whose text a YAML reader would misread: a label with a comma or a colon, for
// example. The model writes these by hand, and one stray comma makes the whole
// file unreadable, so the fix is done here and does not depend on the model.
// Lines it does not recognise are left as they are.
func Normalize(y string) string {
	lines := strings.Split(y, "\n")
	for i, ln := range lines {
		lines[i] = normalizeLine(ln)
	}
	return strings.Join(lines, "\n")
}

func normalizeLine(ln string) string {
	trim := strings.TrimLeft(ln, " \t")
	if !strings.HasPrefix(trim, "- {") {
		return ln
	}
	indent := ln[:len(ln)-len(trim)]
	open := len(indent) + 2 // index of "{"
	end := matchBrace(ln, open)
	if end < 0 {
		return ln
	}
	inner, tail := ln[open+1:end], ln[end+1:]
	fields, ok := splitFields(inner)
	if !ok {
		return ln
	}
	parts := make([]string, len(fields))
	changed := false
	for i, f := range fields {
		val := f.val
		if max, ok := fieldLimit[f.key]; ok {
			if plain := unquote(val); utf8.RuneCountInString(plain) > max {
				val = shorten(plain, max)
			}
		}
		v := val
		if !isQuoted(val) {
			v = quoteIfNeeded(val)
		} else if val != f.val {
			v = quoteIfNeeded(unquote(val))
		}
		changed = changed || v != f.val
		parts[i] = f.key + ": " + v
	}
	if !changed { // keep the model's own spacing when nothing needed fixing
		return ln
	}
	return ln[:open] + "{" + strings.Join(parts, ", ") + "}" + tail
}

// matchBrace returns the index of the "}" that closes the "{" at ln[open],
// skipping quoted text and nested brackets, or -1.
func matchBrace(ln string, open int) int {
	depth := 0
	var q byte
	for i := open; i < len(ln); i++ {
		c := ln[i]
		switch {
		case q != 0:
			if c == '\\' && q == '"' {
				i++
			} else if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '{' || c == '[':
			depth++
		case c == '}' || c == ']':
			depth--
			if depth == 0 {
				if c == '}' {
					return i
				}
				return -1
			}
		}
	}
	return -1
}

type field struct{ key, val string }

// splitFields cuts the inside of a flow mapping at each known key that starts
// the text or follows a top-level comma, ignoring quotes and brackets.
func splitFields(s string) ([]field, bool) {
	type cut struct {
		at, valFrom int
		key         string
	}
	var cuts []cut
	depth := 0
	var q byte
	boundary := true // at the start, or only spaces since a top-level comma
	for i := 0; i < len(s); i++ {
		c := s[i]
		if q != 0 {
			if c == '\\' && q == '"' {
				i++
			} else if c == q {
				q = 0
			}
			continue
		}
		if boundary && c != ' ' {
			if k, n := keyAt(s, i); k != "" {
				cuts = append(cuts, cut{at: i, valFrom: i + n, key: k})
				i += n - 1
				boundary = false
				continue
			}
			boundary = false
		}
		switch c {
		case '"', '\'':
			q = c
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case ',':
			if depth == 0 {
				boundary = true
			}
		}
	}
	if len(cuts) == 0 || strings.TrimSpace(s[:cuts[0].at]) != "" {
		return nil, false
	}
	out := make([]field, len(cuts))
	for j, c := range cuts {
		stop := len(s)
		if j+1 < len(cuts) {
			stop = cuts[j+1].at
		}
		v := strings.TrimSpace(s[c.valFrom:stop])
		v = strings.TrimSpace(strings.TrimSuffix(v, ","))
		out[j] = field{c.key, v}
	}
	return out, true
}

// keyAt returns the known key written at s[i:] followed by a colon, and the
// length of "key:" with any spaces after it.
func keyAt(s string, i int) (string, int) {
	for _, k := range flowKeys {
		if strings.HasPrefix(s[i:], k+":") {
			n := len(k) + 1
			for i+n < len(s) && s[i+n] == ' ' {
				n++
			}
			return k, n
		}
	}
	return "", 0
}

// quoteIfNeeded wraps a plain value in double quotes when it holds a comma,
// colon, "#", a brace or a leading indicator. Lists, quoted values and empty
// values stay as written.
func quoteIfNeeded(v string) string {
	if v == "" {
		return v
	}
	switch v[0] {
	case '[', '"', '\'':
		return v
	}
	if !strings.ContainsAny(v, ",:#{}[]") && !strings.ContainsAny(v[:1], "&*!|>%@`-?") {
		return v
	}
	v = strings.ReplaceAll(v, `\`, `\\`)
	v = strings.ReplaceAll(v, `"`, `\"`)
	return `"` + v + `"`
}

// fieldLimit is the longest name, group and label the station checker accepts.
var fieldLimit = map[string]int{"name": 28, "group": 28, "label": 30}

func isQuoted(v string) bool {
	return len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'')
}

// unquote returns the text of a plain or quoted value.
func unquote(v string) string {
	if !isQuoted(v) {
		return v
	}
	inner := v[1 : len(v)-1]
	if v[0] == '"' {
		inner = strings.ReplaceAll(strings.ReplaceAll(inner, `\"`, `"`), `\\`, `\`)
	}
	return inner
}

var parenRE = regexp.MustCompile(`\s*\([^)]*\)`)

// shorten cuts s to at most max characters without leaving half a word: it
// first drops a parenthetical, then cuts at the last space.
func shorten(s string, max int) string {
	if t := strings.TrimSpace(parenRE.ReplaceAllString(s, "")); t != "" && utf8.RuneCountInString(t) <= max {
		return t
	}
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexAny(cut, " "); i >= max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-(")
}
