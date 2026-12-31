//go:build !notreesitter

// Package cssrc reads C# files with one namespace (block or file scoped).
// A plain using imports a namespace (no Specs); a static using has an
// unnamed "*" spec, and a using alias has a named "*" spec. Definitions
// have names relative to the namespace, like the Java reader.
package cssrc

import (
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/csharp"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/treeutil"
)

type Parser struct{}

func New() Parser { return Parser{} }

func (Parser) Handles(p string) bool { return strings.HasSuffix(p, ".cs") }

var typeDecl = map[string]string{
	"class_declaration": "class", "struct_declaration": "class",
	"record_declaration": "class", "interface_declaration": "type",
	"enum_declaration": "type",
}

func (Parser) Parse(p string, src []byte) (lang.File, error) {
	fi, tree, err := treeutil.Parse(p, src, csharp.GetLanguage())
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()

	// File.Package and Imports describe one namespace and its using scope.
	// Do not attribute calls in files with multiple namespace scopes to the
	// wrong namespace. A later reader can represent those scopes separately.
	var namespaces []*sitter.Node
	treeutil.Walk(root, func(n *sitter.Node) {
		if n.Type() == "namespace_declaration" || n.Type() == "file_scoped_namespace_declaration" {
			namespaces = append(namespaces, n)
		}
	})
	if len(namespaces) > 1 {
		return fi, fmt.Errorf("C# files with multiple namespace declarations are not traced yet")
	}
	if len(namespaces) == 1 {
		fi.Package = dotted(namespaces[0].ChildByFieldName("name"), src)
		if fi.Package == "" {
			return fi, nil // do not turn a broken namespace header into a global type
		}
	}

	inside := func(n *sitter.Node) bool {
		if len(namespaces) == 0 || namespaces[0].Type() == "file_scoped_namespace_declaration" {
			return true
		}
		for p := n.Parent(); p != nil; p = p.Parent() {
			if p.Equal(namespaces[0]) {
				return true
			}
		}
		return false
	}

	// A global type or top-level call beside a block namespace would have
	// a different using scope. Refuse that file instead of attaching its
	// calls to the namespace. Returning an error also lets review ask a
	// person about a change to code that was not traced.
	mixed := false
	treeutil.Walk(root, func(n *sitter.Node) {
		if (typeDecl[n.Type()] != "" || n.Type() == "invocation_expression" || n.Type() == "object_creation_expression") && !inside(n) {
			mixed = true
		}
	})
	if mixed {
		return fi, fmt.Errorf("C# files mixing global and namespace declarations are not traced yet")
	}

	// Local names and members can hide a type or a using-static member.
	// Record declarations before tracing calls rather than guessing types.
	names := map[uint32]map[string]bool{}
	treeutil.Walk(root, func(n *sitter.Node) {
		switch n.Type() {
		case "variable_declarator", "parameter", "property_declaration", "method_declaration", "local_function_statement":
			name := dotted(n.ChildByFieldName("name"), src)
			for p := n.Parent(); p != nil; p = p.Parent() {
				if typeDecl[p.Type()] != "" || function(p) {
					id := p.StartByte()
					if names[id] == nil {
						names[id] = map[string]bool{}
					}
					names[id][name] = true
					break
				}
			}
		}
	})
	treeutil.Walk(root, func(n *sitter.Node) {
		if n.Type() == "using_directive" {
			if im, ok := readUsing(n, src); ok {
				fi.Imports = append(fi.Imports, im)
			}
			return
		}
		if !inside(n) {
			return
		}
		switch {
		case typeDecl[n.Type()] != "":
			if name := qualified(n, src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, typeDecl[n.Type()], n))
			}
		case n.Type() == "method_declaration" || n.Type() == "constructor_declaration":
			if name := qualified(n, src); name != "" {
				d := treeutil.Def(name, "method", n)
				d.Static = hasModifier(n, src, "static")
				fi.Defs = append(fi.Defs, d)
			}
		case n.Type() == "invocation_expression" || n.Type() == "object_creation_expression":
			isNew := n.Type() == "object_creation_expression"
			field := "function"
			if isNew {
				field = "type"
			}
			callee := dotted(n.ChildByFieldName(field), src)
			if callee == "" {
				return // a computed receiver or a type the reader cannot name
			}
			first, _, _ := strings.Cut(callee, ".")
			if !isNew {
				for scope := n.Parent(); scope != nil; scope = scope.Parent() {
					if (function(scope) || typeDecl[scope.Type()] != "") && names[scope.StartByte()][first] {
						return // local variable, parameter, or member, not an imported name
					}
				}
			}
			fi.Calls = append(fi.Calls, lang.Call{
				Callee: callee, Name: last(callee), Root: first,
				Line: treeutil.Line(n), EndLine: treeutil.EndLine(n),
				In: enclosing(n, src), Constructor: isNew,
			})
		}
	})
	return fi, nil
}

func hasModifier(n *sitter.Node, src []byte, want string) bool {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c.Type() == "modifier" && c.Content(src) == want {
			return true
		}
	}
	return false
}

func readUsing(n *sitter.Node, src []byte) (lang.Import, bool) {
	im := lang.Import{Line: treeutil.Line(n), EndLine: treeutil.EndLine(n)}
	if n.NamedChildCount() == 0 {
		return im, false
	}
	aliasNode := n.ChildByFieldName("name")
	for i := int(n.NamedChildCount()) - 1; i >= 0; i-- {
		c := n.NamedChild(i)
		if c.Type() == "comment" {
			continue
		}
		if aliasNode == nil || !c.Equal(aliasNode) {
			im.Module = dotted(c, src)
		}
		break
	}
	if im.Module == "" {
		return im, false
	}
	if alias := dotted(aliasNode, src); alias != "" {
		im.Alias = true
		im.Specs = []lang.Spec{{Imported: "*", Local: alias}}
	} else {
		for i := 0; i < int(n.ChildCount()); i++ {
			if n.Child(i).Type() == "static" {
				im.Specs = []lang.Spec{{Imported: "*"}}
			}
		}
	}
	return im, true
}

// dotted returns a name or an uncomputed chain of names, dropping generic
// argument lists. An invocation, indexer, or other expression is not a name.
func dotted(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	switch n.Type() {
	case "identifier":
		return strings.TrimPrefix(n.Content(src), "@")
	case "generic_name":
		return dotted(n.NamedChild(0), src)
	case "qualified_name", "member_access_expression":
		field := "qualifier"
		if n.Type() == "member_access_expression" {
			field = "expression"
		}
		a := dotted(n.ChildByFieldName(field), src)
		b := dotted(n.ChildByFieldName("name"), src)
		if a != "" && b != "" {
			return a + "." + b
		}
	}
	return ""
}

func last(s string) string { return s[strings.LastIndexByte(s, '.')+1:] }

func qualified(n *sitter.Node, src []byte) string {
	name := dotted(n.ChildByFieldName("name"), src)
	if name == "" {
		return ""
	}
	for p := n.Parent(); p != nil; p = p.Parent() {
		if typeDecl[p.Type()] != "" {
			name = dotted(p.ChildByFieldName("name"), src) + "." + name
		}
	}
	return name
}

func function(n *sitter.Node) bool {
	switch n.Type() {
	case "method_declaration", "constructor_declaration", "local_function_statement",
		"lambda_expression", "anonymous_method_expression":
		return true
	}
	return false
}

func enclosing(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "method_declaration" || p.Type() == "constructor_declaration" || p.Type() == "local_function_statement" {
			return qualified(p, src)
		}
	}
	return ""
}
