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

// yaml.v3 reports source lines in syntax errors when available.
func syntaxError(err error) Error {
	line := 1
	msg := err.Error()
	if m := errorLine.FindStringSubmatch(msg); len(m) > 1 {
		line, _ = strconv.Atoi(m[1])
		// yaml.v3 reports the parser's zero-based context mark for this error.
		// Scanner errors already use one-based line numbers.
		if strings.Contains(msg, "did not find expected node content") {
			line++
			msg = strings.Replace(msg, m[0], fmt.Sprintf("line %d", line), 1)
		}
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
		return nil, []Error{syntaxError(err)}
	}
	var next yaml.Node
	if err := dec.Decode(&next); err != io.EOF {
		if err != nil {
			return nil, []Error{syntaxError(err)}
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
