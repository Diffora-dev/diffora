//go:build !notreesitter

// Package gosrc reads Go files with tree-sitter and returns lang.File values.
// It needs cgo, like the TypeScript reader.
//
// How Go maps onto lang.File:
//   - File.Package is the package name from the `package` line.
//   - `import u "a/b/util"` is Import{Module: "a/b/util", Specs: [{*, u}]}. With
//     no alias the local name is the last path element (`gopkg.in/yaml.v3`
//     gives yaml, `x/y/v2` gives y); the resolver corrects it from the
//     package's own `package` line when the repo has that package. Blank and
//     dot imports have the module but no Specs.
//   - Defs are functions, methods ("Server.Handle"), and top-level types,
//     consts and vars. A Go package is a folder, so the resolver looks a
//     name up in every file of the folder, not just one.
package gosrc

import (
	"regexp"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/golang"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/treeutil"
)

// Parser implements lang.Parser for .go files.
type Parser struct{}

// New returns a Go reader.
func New() Parser { return Parser{} }

// Handles reports whether path is a Go source file.
func (Parser) Handles(path string) bool { return strings.HasSuffix(path, ".go") }

// Parse reads one Go file.
func (Parser) Parse(rel string, src []byte) (lang.File, error) {
	fi, tree, err := treeutil.Parse(rel, src, golang.GetLanguage())
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()
	treeutil.Walk(root, func(n *sitter.Node) {
		switch n.Type() {
		case "package_clause":
			for i := 0; i < int(n.NamedChildCount()); i++ {
				if c := n.NamedChild(i); c.Type() == "package_identifier" {
					fi.Package = c.Content(src)
				}
			}
		case "import_spec":
			if im, ok := readImport(n, src); ok {
				fi.Imports = append(fi.Imports, im)
			}
		case "function_declaration":
			if name := treeutil.Field(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "function", n))
			}
		case "method_declaration":
			if name := methodName(n, src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "method", n))
			}
		case "type_spec", "type_alias":
			if name := treeutil.Field(n, "name", src); name != "" && topLevel(n) {
				kind := "type"
				if t := n.ChildByFieldName("type"); t != nil && t.Type() == "struct_type" {
					kind = "class"
				}
				fi.Defs = append(fi.Defs, treeutil.Def(name, kind, n))
			}
		case "const_spec", "var_spec":
			if topLevel(n) {
				for i := 0; i < int(n.NamedChildCount()); i++ {
					c := n.NamedChild(i)
					if c.Type() != "identifier" {
						break // the names come first; then the type and value
					}
					if c.Content(src) != "_" {
						fi.Defs = append(fi.Defs, treeutil.Def(c.Content(src), "const", n))
					}
				}
			}
		case "call_expression":
			f := n.ChildByFieldName("function")
			if f == nil || f.Type() == "func_literal" || throughCall(f) {
				return
			}
			fi.Calls = append(fi.Calls, lang.Call{
				Callee:  f.Content(src),
				Name:    lastName(f, src),
				Root:    rootName(f, src),
				Line:    treeutil.Line(n),
				EndLine: treeutil.EndLine(n),
				In:      enclosingDef(n, src),
			})
		}
	})
	fi.Refs = readRefs(root, src, fi.Imports)
	return fi, nil
}

var majorVersion = regexp.MustCompile(`^v[0-9]+$`)

// guessName is the package name an import path most likely declares.
func guessName(p string) string {
	parts := strings.Split(p, "/")
	last := parts[len(parts)-1]
	if majorVersion.MatchString(last) && len(parts) > 1 {
		last = parts[len(parts)-2]
	}
	if i := strings.LastIndexByte(last, '.'); i > 0 && majorVersion.MatchString(last[i+1:]) {
		last = last[:i]
	}
	return last
}

func readImport(n *sitter.Node, src []byte) (lang.Import, bool) {
	p := n.ChildByFieldName("path")
	if p == nil {
		return lang.Import{}, false
	}
	im := lang.Import{Module: strings.Trim(p.Content(src), "`\""), Line: treeutil.Line(n), EndLine: treeutil.EndLine(n)}
	local := guessName(im.Module)
	if nm := n.ChildByFieldName("name"); nm != nil {
		switch nm.Type() {
		case "package_identifier":
			local, im.Alias = nm.Content(src), true
		default: // "_" and "."
			return im, true
		}
	}
	im.Specs = []lang.Spec{{Imported: "*", Local: local}}
	return im, true
}

// recvType finds the type name in a method receiver: `(s *Server)` gives Server.
func recvType(n *sitter.Node, src []byte) string {
	r := n.ChildByFieldName("receiver")
	if r == nil {
		return ""
	}
	name := ""
	treeutil.Walk(r, func(c *sitter.Node) {
		if name == "" && c.Type() == "type_identifier" {
			name = c.Content(src)
		}
	})
	return name
}

func methodName(n *sitter.Node, src []byte) string {
	name := treeutil.Field(n, "name", src)
	if name == "" {
		return ""
	}
	if t := recvType(n, src); t != "" {
		return t + "." + name
	}
	return name
}

// topLevel reports whether a type, const or var spec is at package level.
func topLevel(n *sitter.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Type() {
		case "function_declaration", "method_declaration", "func_literal":
			return false
		case "source_file":
			return true
		}
	}
	return false
}

// enclosingDef names the function or method around n (a closure counts as its parent).
func enclosingDef(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Type() {
		case "function_declaration":
			return treeutil.Field(p, "name", src)
		case "method_declaration":
			return methodName(p, src)
		}
	}
	return ""
}

func lastName(f *sitter.Node, src []byte) string {
	switch f.Type() {
	case "selector_expression":
		return treeutil.Field(f, "field", src)
	case "identifier":
		return f.Content(src)
	}
	return ""
}

// throughCall reports whether a callee hangs off another call: `a.Get(x).Err`.
func throughCall(f *sitter.Node) bool {
	for f != nil && f.Type() == "selector_expression" {
		f = f.ChildByFieldName("operand")
	}
	return f != nil && f.Type() == "call_expression"
}

// rootName returns the first identifier of a callee: `a.b.c` gives a.
func rootName(f *sitter.Node, src []byte) string {
	for f != nil {
		switch f.Type() {
		case "identifier", "package_identifier":
			return f.Content(src)
		case "selector_expression":
			f = f.ChildByFieldName("operand")
		case "call_expression":
			f = f.ChildByFieldName("function")
		case "parenthesized_expression":
			if f.NamedChildCount() == 0 {
				return ""
			}
			f = f.NamedChild(0)
		default:
			return ""
		}
	}
	return ""
}

// readRefs finds what may mention a package outside the import block: imported
// names, selector operands and qualified types. The resolver filters them.
func readRefs(root *sitter.Node, src []byte, imports []lang.Import) []lang.Ref {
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
		switch n.Type() {
		case "import_declaration":
			return
		case "identifier", "package_identifier":
			parent := n.Parent().Type()
			if name := n.Content(src); locals[name] || parent == "selector_expression" || parent == "qualified_type" {
				out = append(out, lang.Ref{Name: name, Line: treeutil.Line(n), In: enclosingDef(n, src)})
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
