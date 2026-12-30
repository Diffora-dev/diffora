//go:build !notreesitter

// Package treeutil holds the small tree-sitter helpers every language reader
// uses. Like the readers themselves it needs cgo.
package treeutil

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// Parse reads src with the given grammar and fills the parts of a lang.File
// every language shares: the path and the syntax-error report. The caller
// closes the returned tree.
func Parse(rel string, src []byte, l *sitter.Language) (lang.File, *sitter.Tree, error) {
	fi := lang.File{Path: rel}
	p := sitter.NewParser()
	defer p.Close()
	p.SetLanguage(l)
	tree, err := p.ParseCtx(context.Background(), nil, src)
	if err != nil {
		return fi, nil, err
	}
	root := tree.RootNode()
	fi.Trivial = TrivialLines(root, src)
	fi.HasError = root.HasError()
	if fi.HasError {
		fi.ErrorSpots = ErrorSpots(root, src)
	}
	return fi, tree, nil
}

// Walk calls fn on n and every node below it, parents first.
func Walk(n *sitter.Node, fn func(*sitter.Node)) {
	fn(n)
	for i := 0; i < int(n.ChildCount()); i++ {
		Walk(n.Child(i), fn)
	}
}

// Field returns the text of a named child, or "".
func Field(n *sitter.Node, field string, src []byte) string {
	if c := n.ChildByFieldName(field); c != nil {
		return c.Content(src)
	}
	return ""
}

// Def builds a definition spanning n.
func Def(name, kind string, n *sitter.Node) lang.Def {
	return lang.Def{Name: name, Kind: kind, StartLine: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1}
}

// Snippet is the text of n on one line, cut short.
func Snippet(n *sitter.Node, src []byte) string {
	s := []rune(strings.Join(strings.Fields(n.Content(src)), " "))
	return string(s[:min(len(s), 80)])
}

// Line is the 1-based line n starts on.
func Line(n *sitter.Node) int { return int(n.StartPoint().Row) + 1 }

func IsField(p *sitter.Node, field string, n *sitter.Node) bool {
	c := p.ChildByFieldName(field)
	return c != nil && c.Equal(n)
}

// EndLine is the 1-based line n ends on.
func EndLine(n *sitter.Node) int { return int(n.EndPoint().Row) + 1 }

type CallNodes struct {
	Calls      map[string]string
	Members    map[string][2]string
	Names      map[string]bool
	Wraps      map[string]bool
	WrapsChain bool
}

func Callee(f *sitter.Node, src []byte, c CallNodes) (last, root string, ok bool) {
	if c.Names[f.Type()] {
		last = f.Content(src)
	} else if m, isMember := c.Members[f.Type()]; isMember {
		last = Field(f, m[1], src)
	}
	chain := true
	for n, top := f, true; n != nil; top = false {
		t := n.Type()
		m, isMember := c.Members[t]
		switch {
		case c.Names[t]:
			return last, n.Content(src), true
		case isMember:
			n = n.ChildByFieldName(m[0])
		case c.Wraps[t]:
			chain = chain && c.WrapsChain && !top
			n = lastNamed(n)
		case c.Calls[t] != "":
			if chain {
				return "", "", false
			}
			n = n.ChildByFieldName(c.Calls[t])
		default:
			return last, "", true
		}
	}
	return last, "", true
}

func lastNamed(n *sitter.Node) *sitter.Node {
	if n.NamedChildCount() == 0 {
		return nil
	}
	return n.NamedChild(int(n.NamedChildCount()) - 1)
}

type RefNodes struct {
	Skip     func(*sitter.Node) bool
	Names    map[string]bool
	NameOnly func(*sitter.Node) bool
	Also     func(*sitter.Node) bool // names that count even when not imported
	In       func(*sitter.Node, []byte) string
	Member   func(*sitter.Node, []byte) string
}

func Refs(root *sitter.Node, src []byte, imports []lang.Import, r RefNodes) []lang.Ref {
	locals := map[string]bool{}
	for _, im := range imports {
		for _, s := range im.Specs {
			locals[s.Local] = true
		}
	}
	if len(locals) == 0 {
		return nil
	}
	var out []lang.Ref
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if r.Skip(n) {
			return
		}
		if r.Names[n.Type()] {
			if name := n.Content(src); (locals[name] || (r.Also != nil && r.Also(n))) && (r.NameOnly == nil || !r.NameOnly(n)) {
				ref := lang.Ref{Name: name, Line: Line(n), In: r.In(n, src)}
				if r.Member != nil {
					ref.Member = r.Member(n, src)
				}
				out = append(out, ref)
			}
			return
		}
		for i := 0; i < int(n.ChildCount()); i++ {
			visit(n.Child(i))
		}
	}
	visit(root)
	return out
}

// ErrorSpots lists the outermost ERROR nodes: line:col plus a short snippet.
func ErrorSpots(root *sitter.Node, src []byte) []string {
	var out []string
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		if n.Type() == "ERROR" {
			txt := strings.Join(strings.Fields(n.Content(src)), " ")
			if len(txt) > 90 {
				txt = txt[:90] + "..."
			}
			out = append(out, fmt.Sprintf("%d:%d  %s", n.StartPoint().Row+1, n.StartPoint().Column+1, txt))
			return
		}
		if n.HasError() {
			for i := 0; i < int(n.ChildCount()); i++ {
				visit(n.Child(i))
			}
		}
	}
	visit(root)
	return out
}
