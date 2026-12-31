// Package yamlparse reads YAML into the ordered, line-numbered values used by station files.
package yamlparse

import (
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Kind int

const (
	Scalar Kind = iota
	Map
	Seq
)

type Node struct {
	Kind  Kind
	Line  int
	Value string
	Pairs []Pair
	Items []*Node
}
type Pair struct {
	Key  string
	Line int
	Val  *Node
}

func (n *Node) Get(key string) *Node {
	if n == nil {
		return nil
	}
	for _, p := range n.Pairs {
		if p.Key == key {
			return p.Val
		}
	}
	return nil
}

type Error struct {
	Code string
	Line int
	Msg  string
}

func (e Error) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

var errorLine = regexp.MustCompile(`line ([0-9]+)`)
var blockScalar = regexp.MustCompile(`^[|>](?:[+-]?[1-9]?|[1-9][+-])$`)

// yaml.v3 can report the start of a block rather than the offending line.
// Scan indentation and flow delimiters locally to improve that location.
// Quoted text and comments do not contribute delimiters.
func errorLocation(src string, fallback int) int {
	var flow []byte
	var quote byte
	seqIndent, keyIndent, seqParent := -1, -1, -1
	previousIndent := -1
	lastFlowLine, flowIndent := fallback, -1
	blockIndent := -1
	for index, line := range strings.Split(src, "\n") {
		body := strings.TrimLeft(line, " ")
		indent := len(line) - len(body)
		if strings.TrimSpace(body) == "" || strings.HasPrefix(body, "#") {
			continue
		}
		if len(flow) > 0 && quote == 0 && indent <= flowIndent &&
			!strings.HasPrefix(body, "]") && !strings.HasPrefix(body, "}") {
			return lastFlowLine
		}
		if blockIndent >= 0 {
			if indent > blockIndent {
				continue
			}
			blockIndent = -1
		}
		if len(flow) == 0 && quote == 0 {
			isItem := strings.HasPrefix(body, "- ") || body == "-"
			if seqIndent >= 0 {
				if indent < seqIndent {
					seqIndent, keyIndent = -1, -1
				} else if indent == seqIndent && !isItem && seqParent == seqIndent {
					seqIndent, keyIndent = -1, -1
				} else if indent == seqIndent && !isItem || indent > seqIndent && indent < keyIndent {
					return index + 1
				}
			}
			if isItem {
				rest := strings.TrimLeft(strings.TrimPrefix(body, "-"), " ")
				if strings.Contains(rest, ":") && !strings.HasPrefix(rest, "{") {
					seqIndent, keyIndent, seqParent = indent, len(line)-len(rest), previousIndent
				} else {
					seqIndent, keyIndent = -1, -1
				}
			}
			trimmed := strings.TrimSpace(StripComment(body))
			if colon := strings.LastIndexByte(trimmed, ':'); colon >= 0 &&
				blockScalar.MatchString(strings.TrimSpace(trimmed[colon+1:])) {
				blockIndent = indent
			}
		}
		for pos := 0; pos < len(line); pos++ {
			c := line[pos]
			if quote != 0 {
				if quote == '"' && c == '\\' {
					pos++
				} else if c == quote {
					if quote == '\'' && pos+1 < len(line) && line[pos+1] == '\'' {
						pos++
					} else {
						quote = 0
					}
				}
				continue
			}
			switch c {
			case '#':
				if pos == 0 || line[pos-1] == ' ' || line[pos-1] == '\t' {
					pos = len(line)
				}
			case '\'', '"':
				if pos == 0 || strings.ContainsRune(" \t:[{,", rune(line[pos-1])) {
					quote = c
				}
			case '[', '{':
				// Flow collections begin at a token boundary. Brackets in plain
				// block text are ordinary characters.
				before := strings.TrimRight(line[:pos], " \t")
				if len(before) == 0 || strings.ContainsRune(":-[{,", rune(before[len(before)-1])) {
					if len(flow) == 0 {
						flowIndent = indent
					}
					flow = append(flow, c)
					lastFlowLine = index + 1
				}
			case ']', '}':
				if len(flow) == 0 {
					continue
				}
				open := flow[len(flow)-1]
				if c == ']' && open != '[' || c == '}' && open != '{' {
					return index + 1
				}
				flow = flow[:len(flow)-1]
			}
		}
		if len(flow) > 0 {
			lastFlowLine = index + 1
		}
		previousIndent = indent
	}
	if len(flow) > 0 {
		return lastFlowLine
	}
	return fallback
}

func syntaxError(src string, err error) Error {
	line := 1
	msg := strings.TrimPrefix(err.Error(), "yaml: ")
	if m := errorLine.FindStringSubmatch(msg); len(m) > 1 {
		line, _ = strconv.Atoi(m[1])
		msg = strings.TrimPrefix(msg, m[0]+": ")
	}
	if strings.Contains(msg, "did not find expected node content") {
		line++
	}
	line = errorLocation(src, line)
	if strings.Contains(msg, "did not find expected alphabetic or numeric character") && strings.Contains(src, "*") {
		msg += "; quote globs that start with `*`"
	}
	return Error{Code: "bad-yaml", Line: line, Msg: msg}
}

func Parse(src string) (*Node, []Error) {
	dec := yaml.NewDecoder(strings.NewReader(src))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if err == io.EOF {
			return nil, []Error{{Code: "bad-yaml", Line: 1, Msg: "the file is empty"}}
		}
		return nil, []Error{syntaxError(src, err)}
	}
	var next yaml.Node
	if err := dec.Decode(&next); err != io.EOF {
		if err != nil {
			return nil, []Error{syntaxError(src, err)}
		}
		return nil, []Error{{Code: "bad-yaml", Line: next.Line, Msg: "multiple documents are not supported"}}
	}
	if len(doc.Content) == 0 {
		return nil, []Error{{Code: "bad-yaml", Line: 1, Msg: "the file is empty"}}
	}
	var errs []Error
	var convert func(*yaml.Node) *Node
	convert = func(y *yaml.Node) *Node {
		n := &Node{Line: y.Line, Value: y.Value}
		if y.ShortTag() == "!!null" {
			n.Value = ""
		}
		switch y.Kind {
		case yaml.MappingNode:
			n.Kind = Map
			seen := map[string]bool{}
			for i := 0; i+1 < len(y.Content); i += 2 {
				key, value := y.Content[i], y.Content[i+1]
				if key.Kind != yaml.ScalarNode {
					errs = append(errs, Error{"bad-yaml", key.Line, "mapping keys must be scalars"})
					continue
				}
				if seen[key.Value] {
					errs = append(errs, Error{"duplicate-key", key.Line, fmt.Sprintf("duplicate key %q", key.Value)})
					continue
				}
				seen[key.Value] = true
				n.Pairs = append(n.Pairs, Pair{key.Value, key.Line, convert(value)})
			}
		case yaml.SequenceNode:
			n.Kind = Seq
			for _, item := range y.Content {
				n.Items = append(n.Items, convert(item))
			}
		case yaml.AliasNode:
			errs = append(errs, Error{"bad-yaml", y.Line, "aliases are not supported"})
		}
		return n
	}
	root := convert(doc.Content[0])
	return root, errs
}

// StripComment finds comments in a single line while preserving quoted text for the editor.
func StripComment(s string) string {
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
			if c == '\'' && i+1 < len(s) && s[i+1] == '\'' {
				i++
			} else if c == '\'' {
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
