// Package stationedit changes a station file the way an author edits the map:
// rename a station, move it to another zone, add, remove or relabel a line,
// move a file's claim from one station to another. It edits the text in place,
// so the comments and the aligned columns an author wrote stay as they are, and
// the caller checks the result with the station checker before saving it.
package stationedit

import (
	"fmt"
	"regexp"
	"strings"
)

// Ops is one edit session's worth of changes.
type Ops struct {
	AddStation []Station `json:"addStation,omitempty"` // a new station; with no Files it stands for a service outside the repo
	Rename     []Rename  `json:"rename,omitempty"`     // a station's name
	Regroup    []Regroup `json:"regroup,omitempty"`    // a station's zone
	AddEdge    []Edge    `json:"addEdge,omitempty"`    // a new line
	RemoveEdge []Edge    `json:"removeEdge,omitempty"` // a line to delete (From and To name it)
	Relabel    []Edge    `json:"relabel,omitempty"`    // a new label for a line
	Move       []Move    `json:"move,omitempty"`       // a file's claim, from one station to another
	Claim      []Claim   `json:"claim,omitempty"`      // files no station owns yet, given to a station
}

// Claim gives files that no station owns to a station inside the repo: each
// path (a file, or a pattern such as scripts/**) is added to its files list.
type Claim struct {
	Paths []string
	To    string
}

// Station is a new station: its id, the name the map shows, its zone and the
// globs of the files it owns (none: it is outside the repo).
type Station struct {
	ID, Name, Group string
	Files           []string
}

type Rename struct{ ID, Name string }
type Regroup struct{ ID, Group string }
type Edge struct{ From, To, Label string }
type Move struct{ Path, To string }

// Empty reports whether there is nothing to do.
func (o Ops) Empty() bool {
	return len(o.AddStation)+len(o.Rename)+len(o.Regroup)+len(o.AddEdge)+len(o.RemoveEdge)+len(o.Relabel)+len(o.Move)+len(o.Claim) == 0
}

// Apply returns text with the edits made, or an error saying which could not be.
func Apply(text string, o Ops) (string, error) {
	lines := strings.Split(text, "\n")
	var err error
	for _, st := range o.AddStation {
		if lines, err = addStation(lines, st); err != nil {
			return "", err
		}
	}
	for _, r := range o.Rename {
		if lines, err = setStationField(lines, r.ID, "name", quote(r.Name)); err != nil {
			return "", err
		}
	}
	for _, r := range o.Regroup {
		if lines, err = setStationField(lines, r.ID, "group", quote(r.Group)); err != nil {
			return "", err
		}
	}
	for _, e := range o.Relabel {
		if lines, err = setEdgeLabel(lines, e); err != nil {
			return "", err
		}
	}
	for _, e := range o.RemoveEdge {
		if lines, err = removeEdge(lines, e.From, e.To); err != nil {
			return "", err
		}
	}
	for _, e := range o.AddEdge {
		if lines, err = addEdge(lines, e); err != nil {
			return "", err
		}
	}
	for _, m := range o.Move {
		if lines, err = moveFile(lines, m); err != nil {
			return "", err
		}
	}
	for _, c := range o.Claim {
		if lines, err = claimFiles(lines, c); err != nil {
			return "", err
		}
	}
	return strings.Join(lines, "\n"), nil
}

func quote(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(strings.TrimSpace(s)) + `"`
}

// field is one `key: value` of a one-line mapping: where its value sits in the line.
type field struct {
	key        string
	start, end int // the value, as byte offsets into the line
}

var flowLine = regexp.MustCompile(`^(\s*-\s*\{)`)

// fields splits the `{...}` of a station or edge line at the commas that are not
// inside quotes or brackets. ok is false when the line is not a one-line mapping.
func fields(line string) (fs []field, open, close int, ok bool) {
	m := flowLine.FindStringIndex(line)
	if m == nil {
		return nil, 0, 0, false
	}
	open = m[1]
	depth, inQuote := 0, false
	start := open
	i := open
	var pieces [][2]int
	for ; i < len(line); i++ {
		c := line[i]
		switch {
		case inQuote:
			if c == '\\' {
				i++
			} else if c == '"' {
				inQuote = false
			}
		case c == '"':
			inQuote = true
		case c == '[' || c == '{':
			depth++
		case c == ']':
			depth--
		case c == '}':
			if depth == 0 {
				pieces = append(pieces, [2]int{start, i})
				close = i
				goto done
			}
			depth--
		case c == ',' && depth == 0:
			pieces = append(pieces, [2]int{start, i})
			start = i + 1
		}
	}
	return nil, 0, 0, false
done:
	for _, p := range pieces {
		seg := line[p[0]:p[1]]
		colon := strings.Index(seg, ":")
		if colon < 0 {
			return nil, 0, 0, false
		}
		vs := p[0] + colon + 1
		for vs < p[1] && line[vs] == ' ' {
			vs++
		}
		ve := p[1]
		for ve > vs && line[ve-1] == ' ' {
			ve--
		}
		fs = append(fs, field{key: strings.TrimSpace(seg[:colon]), start: vs, end: ve})
	}
	return fs, open, close, true
}

func get(line string, fs []field, key string) (string, bool) {
	for _, f := range fs {
		if f.key == key {
			return unquote(line[f.start:f.end]), true
		}
	}
	return "", false
}

func unquote(v string) string {
	v = strings.TrimSpace(v)
	if len(v) >= 2 && v[0] == '"' && v[len(v)-1] == '"' {
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(v[1 : len(v)-1])
	}
	return v
}

func stationAt(lines []string, id string) (int, bool) {
	for i, l := range lines {
		if fs, _, _, ok := fields(l); ok {
			if v, has := get(l, fs, "id"); has && v == id {
				if _, isEdge := get(l, fs, "from"); !isEdge {
					return i, true
				}
			}
		}
	}
	return 0, false
}

func setStationField(lines []string, id, key, value string) ([]string, error) {
	i, ok := stationAt(lines, id)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", id)
	}
	l := lines[i]
	fs, _, closeAt, _ := fields(l)
	for _, f := range fs {
		if f.key == key {
			lines[i] = l[:f.start] + value + l[f.end:]
			return lines, nil
		}
	}
	// no such key yet (a station with no group): add it before the closing brace
	lines[i] = l[:closeAt] + ", " + key + ": " + value + l[closeAt:]
	return lines, nil
}

var slug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// addStation puts a new station after the last one, so zones keep running in
// the order they first appear.
func addStation(lines []string, st Station) ([]string, error) {
	if !slug.MatchString(st.ID) || len(st.ID) > 40 {
		return nil, fmt.Errorf("%q is not a station id: use lower-case letters, digits and dashes, up to 40", st.ID)
	}
	if _, ok := stationAt(lines, st.ID); ok {
		return nil, fmt.Errorf("there is already a station %q", st.ID)
	}
	if strings.TrimSpace(st.Name) == "" {
		return nil, fmt.Errorf("station %q needs a name", st.ID)
	}
	text := "  - {id: " + st.ID + ", name: " + quote(st.Name)
	if g := strings.TrimSpace(st.Group); g != "" {
		text += ", group: " + quote(g)
	}
	if len(st.Files) > 0 {
		var gs []string
		for _, f := range st.Files {
			if f = strings.TrimSpace(f); f != "" {
				gs = append(gs, quote(f))
			}
		}
		if len(gs) > 0 {
			text += ", files: [" + strings.Join(gs, ", ") + "]"
		}
	}
	text += "}"
	at, inStations := -1, false
	for i, l := range lines {
		if strings.HasPrefix(l, "stations:") {
			inStations, at = true, i
			continue
		}
		if inStations {
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "-") {
				break // the next top-level key
			}
			if fs, _, _, ok := fields(l); ok {
				if _, isStation := get(l, fs, "id"); isStation {
					at = i
				}
			}
		}
	}
	if at < 0 {
		return nil, fmt.Errorf("the station file has no stations: list")
	}
	out := append([]string{}, lines[:at+1]...)
	out = append(out, text)
	return append(out, lines[at+1:]...), nil
}

func edgeAt(lines []string, from, to string) (int, bool) {
	for i, l := range lines {
		if fs, _, _, ok := fields(l); ok {
			f, hasF := get(l, fs, "from")
			t, hasT := get(l, fs, "to")
			if hasF && hasT && f == from && t == to {
				return i, true
			}
		}
	}
	return 0, false
}

func setEdgeLabel(lines []string, e Edge) ([]string, error) {
	i, ok := edgeAt(lines, e.From, e.To)
	if !ok {
		return nil, fmt.Errorf("there is no line from %q to %q", e.From, e.To)
	}
	l := lines[i]
	fs, _, closeAt, _ := fields(l)
	label := strings.TrimSpace(e.Label)
	for _, f := range fs {
		if f.key == "label" {
			if label == "" {
				// drop the whole `label: ...` field with its comma
				cut := f.start
				for cut > 0 && l[cut] != ',' {
					cut--
				}
				lines[i] = l[:cut] + l[f.end:]
				return lines, nil
			}
			lines[i] = l[:f.start] + quote(label) + l[f.end:]
			return lines, nil
		}
	}
	if label != "" {
		lines[i] = l[:closeAt] + ", label: " + quote(label) + l[closeAt:]
	}
	return lines, nil
}

func removeEdge(lines []string, from, to string) ([]string, error) {
	i, ok := edgeAt(lines, from, to)
	if !ok {
		return nil, fmt.Errorf("there is no line from %q to %q", from, to)
	}
	return append(lines[:i:i], lines[i+1:]...), nil
}

func addEdge(lines []string, e Edge) ([]string, error) {
	if _, ok := edgeAt(lines, e.From, e.To); ok {
		return nil, fmt.Errorf("there is already a line from %q to %q", e.From, e.To)
	}
	for _, id := range []string{e.From, e.To} {
		if _, ok := stationAt(lines, id); !ok {
			return nil, fmt.Errorf("there is no station %q in the station file", id)
		}
	}
	text := "  - {from: " + e.From + ", to: " + e.To
	if l := strings.TrimSpace(e.Label); l != "" {
		text += ", label: " + quote(l)
	}
	text += "}"
	// after the last edge; if there are none, right under `edges:`
	at := -1
	inEdges := false
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(l, "edges:") {
			inEdges, at = true, i
			continue
		}
		if inEdges {
			if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "-") {
				break // the next top-level key
			}
			if fs, _, _, ok := fields(l); ok {
				if _, isEdge := get(l, fs, "from"); isEdge {
					at = i
				}
			}
		}
	}
	if at < 0 {
		return nil, fmt.Errorf("the station file has no edges: list")
	}
	if strings.TrimSpace(lines[at]) == "edges: []" {
		lines[at] = "edges:"
	}
	out := append([]string{}, lines[:at+1]...)
	out = append(out, text)
	return append(out, lines[at+1:]...), nil
}

// moveFile moves the claim on one file: the station it came from must list the
// path itself (a station file has no way to leave one file out of a folder
// glob), and the station it goes to must be inside the repo.
func moveFile(lines []string, m Move) ([]string, error) {
	if m.Path == "" || strings.ContainsAny(m.Path, "*?[]{}\"\\\n") || strings.HasPrefix(m.Path, "/") {
		return nil, fmt.Errorf("%q is not a plain file path", m.Path)
	}
	di, ok := stationAt(lines, m.To)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", m.To)
	}
	// take it off whichever station lists it by name
	removed := false
	for i, l := range lines {
		fs, _, _, ok := fields(l)
		if !ok {
			continue
		}
		if _, hasID := get(l, fs, "id"); !hasID {
			continue
		}
		for _, f := range fs {
			if f.key != "files" {
				continue
			}
			list := l[f.start:f.end]
			if nl, hit := dropItem(list, m.Path); hit {
				lines[i] = l[:f.start] + nl + l[f.end:]
				removed = true
			}
		}
	}
	if !removed {
		return nil, fmt.Errorf("no station lists %s by name: it is claimed through a folder pattern, and the station file cannot leave one file out of a pattern. Split the pattern in the station file first", m.Path)
	}
	l := lines[di]
	fs, _, _, _ := fields(l)
	for _, f := range fs {
		if f.key == "files" {
			list := l[f.start:f.end]
			if strings.TrimSpace(list) == "[]" {
				list = "[" + quote(m.Path) + "]"
			} else {
				list = strings.TrimRight(list, "] ") + ", " + quote(m.Path) + "]"
			}
			lines[di] = l[:f.start] + list + l[f.end:]
			return lines, nil
		}
	}
	return nil, fmt.Errorf("station %q is outside the repo (it lists no files), so it cannot own %s", m.To, m.Path)
}

// OKClaimPath says whether a path or pattern from the page can go in a files
// list: inside the repo, one line, nothing that would break the quoting.
func OKClaimPath(p string) bool {
	if p == "" || len(p) > 300 || strings.ContainsAny(p, "\"\\\n\r\x00") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "-") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." || seg == "" {
			return false
		}
	}
	return true
}

// claimFiles adds paths to a station's files list. The station must be inside
// the repo (it has a files list); a path it already lists is left as it is.
func claimFiles(lines []string, c Claim) ([]string, error) {
	if len(c.Paths) == 0 {
		return nil, fmt.Errorf("say which files %q should own", c.To)
	}
	for _, p := range c.Paths {
		if !OKClaimPath(p) {
			return nil, fmt.Errorf("%q is not a path inside the repo", p)
		}
	}
	i, ok := stationAt(lines, c.To)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", c.To)
	}
	l := lines[i]
	fs, _, _, _ := fields(l)
	for _, f := range fs {
		if f.key != "files" {
			continue
		}
		list := strings.TrimSpace(l[f.start:f.end])
		for _, p := range c.Paths {
			if strings.Contains(list, quote(p)) {
				continue
			}
			if list == "[]" {
				list = "[" + quote(p) + "]"
			} else {
				list = strings.TrimRight(list, "] ") + ", " + quote(p) + "]"
			}
		}
		lines[i] = l[:f.start] + list + l[f.end:]
		return lines, nil
	}
	return nil, fmt.Errorf("station %q is outside the repo (it lists no files), so it cannot own files", c.To)
}

// dropItem takes one quoted item out of a `["a", "b"]` list.
func dropItem(list, item string) (string, bool) {
	re := regexp.MustCompile(`\s*"` + regexp.QuoteMeta(item) + `"\s*,?`)
	loc := re.FindStringIndex(list)
	if loc == nil {
		return list, false
	}
	out := list[:loc[0]] + list[loc[1]:]
	out = strings.Replace(out, "[,", "[", 1)
	out = regexp.MustCompile(`,\s*\]`).ReplaceAllString(out, "]")
	out = strings.Replace(out, "[ ", "[", 1)
	return out, true
}
