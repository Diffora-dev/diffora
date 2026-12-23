//go:build !notreesitter

package treeutil

import (
	"bytes"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
)

func TrivialLines(root *sitter.Node, src []byte) map[int]bool {
	rest := bytes.Clone(src)
	inString := map[int]bool{}
	var visit func(n *sitter.Node)
	visit = func(n *sitter.Node) {
		t := n.Type()
		if strings.HasSuffix(t, "comment") || isDocstring(n, src) || isDirective(n, src) {
			for i := n.StartByte(); i < n.EndByte(); i++ {
				if rest[i] != '\n' {
					rest[i] = ' '
				}
			}
			return
		}
		if t != "concatenated_string" && (strings.Contains(t, "string") || t == "text_block") {
			for l := Line(n) + 1; l <= EndLine(n); l++ {
				inString[l] = true
			}
		}
		for i := 0; i < int(n.ChildCount()); i++ {
			visit(n.Child(i))
		}
	}
	visit(root)
	out := map[int]bool{}
	for i, l := range bytes.Split(rest, []byte("\n")) {
		if len(bytes.TrimSpace(l)) == 0 && !inString[i+1] {
			out[i+1] = true
		}
	}
	return out
}

func isDirective(n *sitter.Node, src []byte) bool {
	if n.Type() != "expression_statement" || n.NamedChildCount() != 1 {
		return false
	}
	if p := n.Parent().Type(); p != "program" && p != "statement_block" {
		return false
	}
	switch strings.Trim(n.NamedChild(0).Content(src), `'"`) {
	case "use client", "use server", "use strict":
		return n.NamedChild(0).Type() == "string"
	}
	return false
}

func isDocstring(n *sitter.Node, src []byte) bool {
	if n.Type() != "expression_statement" || n.NamedChildCount() != 1 || n.NamedChild(0).Type() != "string" {
		return false
	}
	text := n.NamedChild(0).Content(src)
	if quote := strings.IndexAny(text, `"'`); quote < 0 || strings.ContainsAny(text[:quote], "fF") {
		return false
	}
	p := n.Parent()
	switch p.Type() {
	case "module":
	case "block":
		if o := p.Parent().Type(); o != "function_definition" && o != "class_definition" {
			return false
		}
	default:
		return false
	}
	for i := 0; i < int(p.NamedChildCount()); i++ {
		if c := p.NamedChild(i); c.Type() != "comment" {
			return c.Equal(n)
		}
	}
	return false
}
