package stationedit

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Diffora-dev/diffora/internal/stationfile/yamlsubset"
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
		if r.Group == "" {
			lines, err = dropStationField(lines, r.ID, "group")
		} else {
			lines, err = setStationField(lines, r.ID, "group", quote(r.Group))
		}
		if err != nil {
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
	if n, errs := yamlsubset.Parse("v: " + v); len(errs) == 0 && n.Get("v") != nil && n.Get("v").Kind == yamlsubset.Scalar {
		return n.Get("v").Value
	}
	return strings.TrimSpace(v)
}

type span struct {
	field
	line int
}

type entry struct {
	id          string
	spans       []span
	first, last int
	keyCol      int
	close       int
	block       bool
}

func (e entry) get(key string) (span, bool) {
	for _, s := range e.spans {
		if s.key == key {
			return s, true
		}
	}
	return span{}, false
}

var (
	blockStart = regexp.MustCompile(`^(\s*)-\s+([A-Za-z_][A-Za-z0-9_-]*):(?:\s|$)`)
	blockKey   = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_-]*):(?:\s|$)`)
)

func valueSpan(l string, from int) (int, int) {
	end := len(strings.TrimRight(yamlsubset.StripComment(l), " \t"))
	for from < end && l[from] == ' ' {
		from++
	}
	return from, max(from, end)
}

func entries(lines []string) []entry {
	var out []entry
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if fs, _, closeAt, ok := fields(l); ok {
			id, has := get(l, fs, "id")
			if _, isEdge := get(l, fs, "from"); has && !isEdge {
				e := entry{id: id, first: i, last: i, close: closeAt}
				for _, f := range fs {
					e.spans = append(e.spans, span{f, i})
				}
				out = append(out, e)
			}
			continue
		}
		m := blockStart.FindStringSubmatchIndex(l)
		if m == nil {
			continue
		}
		dash, keyCol := m[3]-m[2], m[4]
		e := entry{first: i, last: i, keyCol: keyCol, block: true}
		vs, ve := valueSpan(l, m[5]+1)
		e.spans = append(e.spans, span{field{l[m[4]:m[5]], vs, ve}, i})
		for j := i + 1; j < len(lines); j++ {
			b := lines[j]
			t := strings.TrimSpace(b)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			ind := len(b) - len(strings.TrimLeft(b, " "))
			if ind <= dash {
				break
			}
			e.last = j
			if k := blockKey.FindStringSubmatchIndex(b); k != nil && ind == keyCol {
				vs, ve := valueSpan(b, k[3]+1)
				e.spans = append(e.spans, span{field{b[k[2]:k[3]], vs, ve}, j})
			}
		}
		i = e.last
		id, hasID := e.get("id")
		if _, isEdge := e.get("from"); hasID && !isEdge {
			e.id = unquote(lines[id.line][id.start:id.end])
			out = append(out, e)
		}
	}
	return out
}

func stationAt(lines []string, id string) (entry, bool) {
	for _, e := range entries(lines) {
		if e.id == id {
			return e, true
		}
	}
	return entry{}, false
}

func handEdit(id string) error {
	return fmt.Errorf("station %q lists its files in a way the editor cannot change in place: edit that entry in the station file by hand", id)
}

func setStationField(lines []string, id, key, value string) ([]string, error) {
	e, ok := stationAt(lines, id)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", id)
	}
	if s, has := e.get(key); has {
		l := lines[s.line]
		lines[s.line] = l[:s.start] + value + l[s.end:]
		return lines, nil
	}
	if e.block {
		return slices.Insert(lines, e.last+1, strings.Repeat(" ", e.keyCol)+key+": "+value), nil
	}
	l := lines[e.first]
	lines[e.first] = l[:e.close] + ", " + key + ": " + value + l[e.close:]
	return lines, nil
}

func dropStationField(lines []string, id, key string) ([]string, error) {
	e, ok := stationAt(lines, id)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", id)
	}
	s, has := e.get(key)
	if !has {
		return lines, nil
	}
	if e.block {
		if s.line == e.first {
			return nil, handEdit(id)
		}
		return slices.Delete(lines, s.line, s.line+1), nil
	}
	l := lines[s.line]
	k := strings.LastIndexAny(l[:s.start], ",{")
	if l[k] == ',' {
		lines[s.line] = l[:k] + l[s.end:]
		return lines, nil
	}
	end := s.end
	if next := strings.IndexByte(l[end:], ','); next >= 0 && end+next < e.close {
		end += next + 1
	}
	lines[s.line] = l[:k+1] + l[end:]
	return lines, nil
}

func listItems(lines []string, s span) ([]string, bool) {
	n, errs := yamlsubset.Parse("files: " + lines[s.line][s.start:s.end])
	if len(errs) > 0 || n.Get("files") == nil || n.Get("files").Kind != yamlsubset.Seq {
		return nil, false
	}
	var items []string
	for _, it := range n.Get("files").Items {
		if it.Kind != yamlsubset.Scalar {
			return nil, false
		}
		items = append(items, it.Value)
	}
	return items, true
}

func setList(lines []string, s span, items []string) {
	q := make([]string, len(items))
	for i, it := range items {
		q[i] = quote(it)
	}
	lines[s.line] = lines[s.line][:s.start] + "[" + strings.Join(q, ", ") + "]" + lines[s.line][s.end:]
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
	at, end := -1, len(lines)
	for i, l := range lines {
		if at < 0 && strings.HasPrefix(l, "stations:") {
			at = i
			continue
		}
		if at >= 0 {
			if t := strings.TrimSpace(l); t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(l, " ") && !strings.HasPrefix(l, "-") {
				end = i
				break
			}
		}
	}
	if at < 0 {
		return nil, fmt.Errorf("the station file has no stations: list")
	}
	for _, e := range entries(lines) {
		if e.first > at && e.first < end {
			at = max(at, e.last)
		}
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
	if !InRepo(m.Path) || strings.ContainsAny(m.Path, "*?[]{}\"\\") {
		return nil, fmt.Errorf("%q is not a plain file path", m.Path)
	}
	if _, ok := stationAt(lines, m.To); !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", m.To)
	}
	removed := false
	for _, e := range entries(lines) {
		s, has := e.get("files")
		if !has {
			continue
		}
		items, ok := listItems(lines, s)
		if !ok {
			sep := strings.NewReplacer(",", " ", "[", " ", "]", " ", `"`, " ", "'", " ")
			for _, l := range lines[e.first : e.last+1] {
				if slices.Contains(strings.Fields(sep.Replace(yamlsubset.StripComment(l))), m.Path) {
					return nil, handEdit(e.id)
				}
			}
			continue
		}
		if kept := slices.DeleteFunc(slices.Clone(items), func(it string) bool { return it == m.Path }); len(kept) < len(items) {
			setList(lines, s, kept)
			removed = true
		}
	}
	if !removed {
		return nil, fmt.Errorf("no station lists %s by name: it is claimed through a folder pattern, and the station file cannot leave one file out of a pattern. Split the pattern in the station file first", m.Path)
	}
	to, _ := stationAt(lines, m.To)
	s, has := to.get("files")
	if !has {
		return nil, fmt.Errorf("station %q is outside the repo (it lists no files), so it cannot own %s", m.To, m.Path)
	}
	items, ok := listItems(lines, s)
	if !ok {
		return nil, handEdit(m.To)
	}
	setList(lines, s, append(items, m.Path))
	return lines, nil
}

// OKClaimPath says whether a path or pattern from the page can go in a files
// list: inside the repo, one line, nothing that would break the quoting.
func OKClaimPath(p string) bool {
	return len(p) <= 300 && !strings.ContainsAny(p, "\"\\") && InRepo(p)
}

func InRepo(p string) bool {
	if p == "" || strings.ContainsAny(p, "\x00\n\r") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "-") {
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
	e, ok := stationAt(lines, c.To)
	if !ok {
		return nil, fmt.Errorf("there is no station %q in the station file", c.To)
	}
	s, has := e.get("files")
	if !has {
		return nil, fmt.Errorf("station %q is outside the repo (it lists no files), so it cannot own files", c.To)
	}
	items, ok := listItems(lines, s)
	if !ok {
		return nil, handEdit(c.To)
	}
	n := len(items)
	for _, p := range c.Paths {
		if !slices.Contains(items, p) {
			items = append(items, p)
		}
	}
	if len(items) > n {
		setList(lines, s, items)
	}
	return lines, nil
}
