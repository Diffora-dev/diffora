// Package yamlsubset parses the small, strict YAML subset used by the station
// file: block and flow mappings and sequences, plain and quoted scalars, and
// comments. Anchors, tags, multi-line scalars and multiple documents are
// rejected. Every scalar is kept as a string.
package yamlsubset

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is the type of a Node.
type Kind int

const (
	Scalar Kind = iota
	Map
	Seq
)

// Node is one parsed YAML value.
type Node struct {
	Kind  Kind
	Line  int
	Value string  // Scalar
	Pairs []Pair  // Map, in file order
	Items []*Node // Seq
}

// Pair is one key and value of a Map.
type Pair struct {
	Key  string
	Line int
	Val  *Node
}

// Get returns the value for key, or nil.
func (n *Node) Get(key string) *Node {
	for _, p := range n.Pairs {
		if p.Key == key {
			return p.Val
		}
	}
	return nil
}

// Error is a parse problem. Code is "bad-yaml" or "duplicate-key".
type Error struct {
	Code string
	Line int
	Msg  string
}

func (e Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

type line struct {
	no     int
	indent int
	text   string
}

type parser struct {
	lines []line
	i     int
	errs  []Error
	fatal bool
}

func (p *parser) fail(no int, format string, args ...any) {
	p.fatal = true
	p.errs = append(p.errs, Error{Code: "bad-yaml", Line: no, Msg: fmt.Sprintf(format, args...)})
}

// Parse parses src. The root may be nil when the input is empty or unusable.
func Parse(src string) (*Node, []Error) {
	p := &parser{}
	p.lines = p.preprocess(src)
	if p.fatal {
		return nil, p.errs
	}
	if len(p.lines) == 0 {
		p.fail(1, "the file is empty")
		return nil, p.errs
	}
	root := p.parseBlock(p.lines[0].indent)
	if !p.fatal && p.i < len(p.lines) {
		p.fail(p.lines[p.i].no, "unexpected indentation or content")
	}
	return root, p.errs
}

func (p *parser) preprocess(src string) []line {
	var out []line
	for n, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		no := n + 1
		text := strings.TrimRight(stripComment(raw), " \t")
		if strings.TrimSpace(text) == "" {
			continue
		}
		indent := 0
		for indent < len(text) && text[indent] == ' ' {
			indent++
		}
		if indent < len(text) && text[indent] == '\t' {
			p.fail(no, "tabs are not allowed for indentation")
			continue
		}
		body := text[indent:]
		if body == "---" || body == "..." {
			p.fail(no, "document markers are not supported")
			continue
		}
		out = append(out, line{no: no, indent: indent, text: body})
	}
	return out
}

// stripComment removes a trailing # comment, ignoring # inside quotes.
func stripComment(s string) string {
	inSingle, inDouble := false, false
	atStart, inFlow := true, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inDouble:
			if c == '\\' {
				i++
			} else if c == '"' {
				inDouble = false
			}
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
		case c == '#' && (i == 0 || s[i-1] == ' ' || s[i-1] == '\t'):
			return s[:i]
		case c == ' ' || c == '\t':
		case atStart && c == '"':
			inDouble, atStart = true, false
		case atStart && c == '\'':
			inSingle, atStart = true, false
		case atStart && (c == '{' || c == '['):
			inFlow = true
		case atStart && c == '-' && (i+1 == len(s) || s[i+1] == ' '):
		case c == ':' && (inFlow || i+1 == len(s) || s[i+1] == ' '), c == ',' && inFlow:
			atStart = true
		default:
			atStart = false
		}
	}
	return s
}

func isSeqItem(t string) bool { return t == "-" || strings.HasPrefix(t, "- ") }

// splitKey splits "key: rest". It only accepts plain keys.
func splitKey(t string) (key, rest string, ok bool) {
	if t == "" || strings.ContainsRune("{[\"'", rune(t[0])) {
		return "", "", false
	}
	for i := 0; i < len(t); i++ {
		if t[i] == ':' && (i+1 == len(t) || t[i+1] == ' ') {
			key = strings.TrimSpace(t[:i])
			if key == "" {
				return "", "", false
			}
			return key, strings.TrimSpace(t[i+1:]), true
		}
	}
	return "", "", false
}

func (p *parser) parseBlock(indent int) *Node {
	l := p.lines[p.i]
	if isSeqItem(l.text) {
		return p.parseSeq(indent)
	}
	if _, _, ok := splitKey(l.text); ok {
		return p.parseMap(indent)
	}
	p.i++
	return p.parseInline(l.text, l.no)
}

func (p *parser) parseSeq(indent int) *Node {
	n := &Node{Kind: Seq, Line: p.lines[p.i].no}
	for p.i < len(p.lines) && !p.fatal {
		l := p.lines[p.i]
		if l.indent != indent || !isSeqItem(l.text) {
			break
		}
		rest := strings.TrimLeft(strings.TrimPrefix(l.text, "-"), " ")
		col := indent + (len(l.text) - len(rest))
		switch {
		case rest == "":
			p.i++
			if p.i < len(p.lines) && p.lines[p.i].indent > indent {
				n.Items = append(n.Items, p.parseBlock(p.lines[p.i].indent))
			} else {
				n.Items = append(n.Items, &Node{Kind: Scalar, Line: l.no})
			}
		case isSeqItem(rest):
			p.fail(l.no, "nested lists are not supported")
		case isMapStart(rest):
			// "- key: value" starts a block mapping whose keys sit at column col.
			p.lines[p.i] = line{no: l.no, indent: col, text: rest}
			n.Items = append(n.Items, p.parseMap(col))
		default:
			p.i++
			n.Items = append(n.Items, p.parseInline(rest, l.no))
		}
	}
	return n
}

func isMapStart(t string) bool {
	_, _, ok := splitKey(t)
	return ok
}

func (p *parser) parseMap(indent int) *Node {
	n := &Node{Kind: Map, Line: p.lines[p.i].no}
	seen := map[string]int{}
	for p.i < len(p.lines) && !p.fatal {
		l := p.lines[p.i]
		if l.indent != indent {
			break
		}
		key, rest, ok := splitKey(l.text)
		if !ok {
			p.fail(l.no, "expected \"key: value\"")
			break
		}
		if first, dup := seen[key]; dup {
			p.errs = append(p.errs, Error{Code: "duplicate-key", Line: l.no,
				Msg: fmt.Sprintf("key %q already defined on line %d", key, first)})
		} else {
			seen[key] = l.no
		}
		p.i++
		var val *Node
		switch {
		case rest != "":
			val = p.parseInline(rest, l.no)
		case p.i < len(p.lines) && p.lines[p.i].indent > indent:
			val = p.parseBlock(p.lines[p.i].indent)
		case p.i < len(p.lines) && p.lines[p.i].indent == indent && isSeqItem(p.lines[p.i].text):
			val = p.parseSeq(indent)
		default:
			val = &Node{Kind: Scalar, Line: l.no}
		}
		n.Pairs = append(n.Pairs, Pair{Key: key, Line: l.no, Val: val})
	}
	return n
}

// parseInline parses a value written on one line: a flow collection or a scalar.
func (p *parser) parseInline(text string, no int) *Node {
	switch text[0] {
	case '{', '[':
		f := &flow{s: text, line: no, p: p}
		v := f.value()
		f.ws()
		if f.pos < len(f.s) {
			p.fail(no, "unexpected text after the value: %q", f.s[f.pos:])
		}
		return v
	case '&', '*', '!', '|', '>':
		p.fail(no, "anchors, tags and block scalars are not supported")
		return &Node{Kind: Scalar, Line: no}
	case '"', '\'':
		f := &flow{s: text, line: no, p: p}
		v := f.quoted()
		f.ws()
		if f.pos < len(f.s) {
			p.fail(no, "unexpected text after the quoted value")
		}
		return v
	}
	if strings.Contains(text, ": ") || strings.HasSuffix(text, ":") {
		p.fail(no, "a plain value cannot contain \": \"; put it in quotes")
	}
	v := text
	if v == "~" || v == "null" {
		v = ""
	}
	return &Node{Kind: Scalar, Line: no, Value: v}
}

type flow struct {
	s    string
	pos  int
	line int
	p    *parser
}

func (f *flow) ws() {
	for f.pos < len(f.s) && (f.s[f.pos] == ' ' || f.s[f.pos] == '\t') {
		f.pos++
	}
}

func (f *flow) peek() byte {
	if f.pos < len(f.s) {
		return f.s[f.pos]
	}
	return 0
}

func (f *flow) value() *Node {
	f.ws()
	switch f.peek() {
	case '{':
		return f.mapping()
	case '[':
		return f.sequence()
	case '"', '\'':
		return f.quoted()
	}
	return f.plain(",}]")
}

func (f *flow) mapping() *Node {
	n := &Node{Kind: Map, Line: f.line}
	seen := map[string]bool{}
	f.pos++ // {
	for !f.p.fatal {
		f.ws()
		if f.peek() == '}' {
			f.pos++
			return n
		}
		var key string
		if c := f.peek(); c == '"' || c == '\'' {
			key = f.quoted().Value
		} else {
			key = f.plain(":,}]").Value
		}
		f.ws()
		if f.peek() != ':' {
			f.p.fail(f.line, "expected \":\" after key %q", key)
			return n
		}
		f.pos++
		val := f.value()
		if key == "" {
			f.p.fail(f.line, "empty key")
			return n
		}
		if seen[key] {
			f.p.errs = append(f.p.errs, Error{Code: "duplicate-key", Line: f.line, Msg: fmt.Sprintf("key %q is repeated", key)})
		}
		seen[key] = true
		n.Pairs = append(n.Pairs, Pair{Key: key, Line: f.line, Val: val})
		f.ws()
		switch f.peek() {
		case ',':
			f.pos++
		case '}':
			f.pos++
			return n
		default:
			f.p.fail(f.line, "expected \",\" or \"}\"")
			return n
		}
	}
	return n
}

func (f *flow) sequence() *Node {
	n := &Node{Kind: Seq, Line: f.line}
	f.pos++ // [
	for !f.p.fatal {
		f.ws()
		if f.peek() == ']' {
			f.pos++
			return n
		}
		n.Items = append(n.Items, f.value())
		f.ws()
		switch f.peek() {
		case ',':
			f.pos++
		case ']':
			f.pos++
			return n
		default:
			f.p.fail(f.line, "expected \",\" or \"]\"")
			return n
		}
	}
	return n
}

func (f *flow) plain(stop string) *Node {
	start := f.pos
	for f.pos < len(f.s) && !strings.ContainsRune(stop, rune(f.s[f.pos])) {
		f.pos++
	}
	v := strings.TrimSpace(f.s[start:f.pos])
	if v == "~" || v == "null" {
		v = ""
	}
	return &Node{Kind: Scalar, Line: f.line, Value: v}
}

func (f *flow) quoted() *Node {
	q := f.s[f.pos]
	f.pos++
	var b strings.Builder
	for f.pos < len(f.s) {
		c := f.s[f.pos]
		switch {
		case q == '"' && c == '\\' && f.pos+1 < len(f.s):
			f.pos++
			switch f.s[f.pos] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'u':
				hex := f.s[f.pos+1 : min(f.pos+5, len(f.s))]
				r, err := strconv.ParseUint(hex, 16, 32)
				if len(hex) != 4 || err != nil || !utf8.ValidRune(rune(r)) {
					f.p.fail(f.line, "\\u needs 4 hex digits that name a character")
					break
				}
				b.WriteRune(rune(r))
				f.pos += 4
			default:
				b.WriteByte(f.s[f.pos])
			}
		case c == q:
			if q == '\'' && f.pos+1 < len(f.s) && f.s[f.pos+1] == '\'' {
				b.WriteByte('\'')
				f.pos++
			} else {
				f.pos++
				return &Node{Kind: Scalar, Line: f.line, Value: b.String()}
			}
		default:
			b.WriteByte(c)
		}
		f.pos++
	}
	f.p.fail(f.line, "unterminated quoted string")
	return &Node{Kind: Scalar, Line: f.line, Value: b.String()}
}
