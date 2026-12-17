//go:build !notreesitter

// Package ts reads TypeScript and TSX files with tree-sitter. It needs cgo, so
// building diffora needs a C compiler. The rest of diffora only sees the
// lang.File values this package returns.
package ts

import (
	"context"
	"fmt"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/typescript/tsx"
	"github.com/smacker/go-tree-sitter/typescript/typescript"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// Parser implements lang.Parser for .ts and .tsx files.
type Parser struct{}

// New returns a TypeScript parser.
func New() Parser { return Parser{} }

// Handles reports whether path is a TypeScript source file (declaration files excluded).
func (Parser) Handles(path string) bool {
	return (strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".tsx")) && !strings.HasSuffix(path, ".d.ts")
}

// Parse reads one TypeScript or TSX file.
func (Parser) Parse(rel string, src []byte) (lang.File, error) {
	fi := lang.File{Path: rel}
	p := sitter.NewParser()
	defer p.Close()
	if strings.HasSuffix(rel, ".tsx") {
		p.SetLanguage(tsx.GetLanguage())
	} else {
		p.SetLanguage(typescript.GetLanguage())
	}
	tree, err := p.ParseCtx(context.Background(), nil, src)
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()
	fi.HasError = root.HasError()
	if fi.HasError {
		fi.ErrorSpots = errorSpots(root, src)
	}
	walk(root, func(n *sitter.Node) {
		switch n.Type() {
		case "import_statement":
			fi.Imports = append(fi.Imports, readImport(n, src))
		case "export_statement":
			fi.Exports = append(fi.Exports, readExport(n, src)...)
			// `export default () => ...` and other unnamed default exports:
			// give them a definition named "default" so importers can land on it.
			if isDefaultExport(n) && n.ChildByFieldName("source") == nil && defaultName(n, src) == "" {
				fi.Defs = append(fi.Defs, def("default", "function", n))
			}
		case "function_declaration", "generator_function_declaration":
			if name := fieldText(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, def(name, "function", n))
			}
		case "class_declaration":
			if name := fieldText(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, def(name, "class", n))
			}
		case "method_definition":
			name := fieldText(n, "name", src)
			if cls := enclosingClass(n, src); cls != "" && name != "" {
				name = cls + "." + name
			}
			if name != "" {
				fi.Defs = append(fi.Defs, def(name, "method", n))
			}
		case "variable_declarator":
			v := n.ChildByFieldName("value")
			if v != nil && (v.Type() == "arrow_function" || v.Type() == "function_expression" || v.Type() == "function") {
				if name := fieldText(n, "name", src); name != "" {
					fi.Defs = append(fi.Defs, def(name, "const-function", n))
				}
			} else if nm := n.ChildByFieldName("name"); nm != nil && nm.Type() == "identifier" && topLevel(n) {
				// a constant or table object other files import and use
				fi.Defs = append(fi.Defs, def(nm.Content(src), "const", n))
			}
		case "interface_declaration", "type_alias_declaration", "enum_declaration":
			if name := fieldText(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, def(name, "type", n))
			}
		case "call_expression", "new_expression":
			if mod, ok := dynamicImport(n, src); ok {
				fi.Imports = append(fi.Imports, lang.Import{Module: mod, Line: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1})
				break
			}
			fnField := "function"
			if n.Type() == "new_expression" {
				fnField = "constructor"
			}
			// `foo(x).catch(...)` is two call nodes; the inner one is the call
			// to foo, so the outer one (a call on foo's result) is skipped.
			if f := n.ChildByFieldName(fnField); f != nil && !throughCall(f) {
				callee := f.Content(src)
				fi.Calls = append(fi.Calls, lang.Call{
					Callee:  callee,
					Name:    lastName(f, src),
					Root:    rootName(f, src),
					Line:    int(n.StartPoint().Row) + 1,
					EndLine: int(n.EndPoint().Row) + 1,
					In:      enclosingDef(n, src),
				})
			}
		}
	})
	fi.Refs = readRefs(root, src, fi.Imports)
	return fi, nil
}

// readRefs finds every mention of an imported name outside import statements
// and `export ... from` re-exports.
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
		case "import_statement":
			return
		case "export_statement":
			if n.ChildByFieldName("source") != nil {
				return
			}
		case "identifier", "type_identifier", "shorthand_property_identifier":
			if name := n.Content(src); locals[name] {
				out = append(out, lang.Ref{Name: name, Line: int(n.StartPoint().Row) + 1, In: enclosingDef(n, src)})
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

// topLevel reports whether a variable declarator sits directly in a
// module-level `const x = ...` (possibly exported).
func topLevel(n *sitter.Node) bool {
	d := n.Parent()
	if d == nil || (d.Type() != "lexical_declaration" && d.Type() != "variable_declaration") {
		return false
	}
	g := d.Parent()
	if g == nil {
		return false
	}
	if g.Type() == "export_statement" {
		g = g.Parent()
	}
	return g != nil && g.Type() == "program"
}

func def(name, kind string, n *sitter.Node) lang.Def {
	return lang.Def{Name: name, Kind: kind, StartLine: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1}
}

func walk(n *sitter.Node, fn func(*sitter.Node)) {
	fn(n)
	for i := 0; i < int(n.ChildCount()); i++ {
		walk(n.Child(i), fn)
	}
}

func fieldText(n *sitter.Node, field string, src []byte) string {
	if c := n.ChildByFieldName(field); c != nil {
		return c.Content(src)
	}
	return ""
}

func unquote(s string) string { return strings.Trim(s, "\"'`") }

func readImport(n *sitter.Node, src []byte) lang.Import {
	im := lang.Import{Line: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1, Module: unquote(fieldText(n, "source", src))}
	walk(n, func(c *sitter.Node) {
		switch c.Type() {
		case "import_specifier":
			imp := fieldText(c, "name", src)
			loc := imp
			if a := fieldText(c, "alias", src); a != "" {
				loc = a
			}
			im.Specs = append(im.Specs, lang.Spec{Imported: imp, Local: loc})
		case "namespace_import", "import_require_clause":
			if c.Type() == "import_require_clause" {
				im.Module = unquote(fieldText(c, "source", src))
			}
			for i := 0; i < int(c.NamedChildCount()); i++ {
				if id := c.NamedChild(i); id.Type() == "identifier" {
					im.Specs = append(im.Specs, lang.Spec{Imported: "*", Local: id.Content(src)})
				}
			}
		case "import_clause":
			// A default import is an identifier directly inside the clause.
			for i := 0; i < int(c.NamedChildCount()); i++ {
				if id := c.NamedChild(i); id.Type() == "identifier" {
					im.Specs = append(im.Specs, lang.Spec{Imported: "default", Local: id.Content(src)})
				}
			}
		}
	})
	return im
}

func dynamicImport(n *sitter.Node, src []byte) (string, bool) {
	f, args := n.ChildByFieldName("function"), n.ChildByFieldName("arguments")
	if f == nil || f.Type() != "import" || args == nil {
		return "", false
	}
	for i := 0; i < int(args.NamedChildCount()); i++ {
		a := args.NamedChild(i)
		if a.Type() == "comment" {
			continue
		}
		if a.Type() != "string" && a.Type() != "template_string" {
			break
		}
		for j := 0; j < int(a.NamedChildCount()); j++ {
			if a.NamedChild(j).Type() == "template_substitution" {
				return "", false
			}
		}
		return unquote(a.Content(src)), true
	}
	return "", false
}

func readExport(n *sitter.Node, src []byte) []lang.Export {
	line := int(n.StartPoint().Row) + 1
	end := int(n.EndPoint().Row) + 1
	mod := unquote(fieldText(n, "source", src))
	var out []lang.Export
	hasClause := false
	walk(n, func(c *sitter.Node) {
		if c.Type() == "export_specifier" {
			hasClause = true
			orig := fieldText(c, "name", src)
			name := orig
			if a := fieldText(c, "alias", src); a != "" {
				name = a
			}
			out = append(out, lang.Export{Name: name, Original: orig, Module: mod, Line: line, EndLine: end})
		}
	})
	if !hasClause && mod != "" {
		// `export * from "m"` or `export * as ns from "m"`
		out = append(out, lang.Export{Name: "*", Original: "*", Module: mod, Line: line, EndLine: end})
	}
	if isDefaultExport(n) && mod == "" {
		if name := defaultName(n, src); name != "" {
			out = append(out, lang.Export{Name: "default", Original: name, Line: line})
		}
	}
	if decl := n.ChildByFieldName("declaration"); decl != nil && !isDefaultExport(n) {
		if name := fieldText(decl, "name", src); name != "" {
			out = append(out, lang.Export{Name: name, Original: name, Line: line})
		}
		if decl.Type() == "lexical_declaration" {
			for i := 0; i < int(decl.NamedChildCount()); i++ {
				if v := decl.NamedChild(i); v.Type() == "variable_declarator" {
					if name := fieldText(v, "name", src); name != "" {
						out = append(out, lang.Export{Name: name, Original: name, Line: line})
					}
				}
			}
		}
	}
	return out
}

// isDefaultExport reports whether an export statement has the `default` keyword.
func isDefaultExport(n *sitter.Node) bool {
	for i := 0; i < int(n.ChildCount()); i++ {
		if n.Child(i).Type() == "default" {
			return true
		}
	}
	return false
}

// defaultName returns the local name a default export stands for:
// `export default function Foo`, `export default Foo`, `export default memo(Foo)`.
// It returns "" for an anonymous function, class or object.
func defaultName(n *sitter.Node, src []byte) string {
	if decl := n.ChildByFieldName("declaration"); decl != nil {
		return fieldText(decl, "name", src)
	}
	v := n.ChildByFieldName("value")
	if v == nil {
		return ""
	}
	switch v.Type() {
	case "identifier":
		return v.Content(src)
	case "call_expression":
		return firstIdentArg(v, src)
	}
	return ""
}

// firstIdentArg returns the first plain name passed to a call, looking
// through nested calls: `observer(memo(App))` gives App.
func firstIdentArg(call *sitter.Node, src []byte) string {
	args := call.ChildByFieldName("arguments")
	if args == nil {
		return ""
	}
	for i := 0; i < int(args.NamedChildCount()); i++ {
		a := args.NamedChild(i)
		switch a.Type() {
		case "identifier":
			return a.Content(src)
		case "call_expression":
			if name := firstIdentArg(a, src); name != "" {
				return name
			}
		}
	}
	return ""
}

func enclosingClass(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "class_declaration" || p.Type() == "class" {
			return fieldText(p, "name", src)
		}
	}
	return ""
}

// enclosingDef names the function, method or const-function around n.
func enclosingDef(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Type() {
		case "function_declaration", "generator_function_declaration":
			return fieldText(p, "name", src)
		case "method_definition":
			name := fieldText(p, "name", src)
			if cls := enclosingClass(p, src); cls != "" {
				return cls + "." + name
			}
			return name
		case "arrow_function", "function_expression", "function":
			if pp := p.Parent(); pp != nil && pp.Type() == "variable_declarator" {
				return fieldText(pp, "name", src)
			}
		}
	}
	return ""
}

// lastName returns the final identifier of a callee: `a.b.c` gives c.
func lastName(f *sitter.Node, src []byte) string {
	switch f.Type() {
	case "member_expression":
		return fieldText(f, "property", src)
	case "identifier":
		return f.Content(src)
	}
	return ""
}

// throughCall reports whether a callee is a member chain hanging off another
// call, like `foo(x).catch`.
func throughCall(f *sitter.Node) bool {
	for f != nil && f.Type() == "member_expression" {
		f = f.ChildByFieldName("object")
		for f != nil && (f.Type() == "await_expression" || f.Type() == "parenthesized_expression" || f.Type() == "non_null_expression") && f.NamedChildCount() > 0 {
			f = f.NamedChild(0)
		}
	}
	return f != nil && f.Type() == "call_expression"
}

// rootName returns the first identifier of a callee: `a.b.c` gives a.
func rootName(f *sitter.Node, src []byte) string {
	for f != nil {
		switch f.Type() {
		case "identifier":
			return f.Content(src)
		case "member_expression":
			f = f.ChildByFieldName("object")
		case "call_expression":
			f = f.ChildByFieldName("function")
		case "await_expression", "parenthesized_expression", "non_null_expression":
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

// errorSpots lists the outermost ERROR nodes: line:col plus a short snippet.
func errorSpots(root *sitter.Node, src []byte) []string {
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
