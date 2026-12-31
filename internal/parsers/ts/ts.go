//go:build !notreesitter

// Package ts reads TypeScript and JavaScript files with tree-sitter. It needs cgo, so
// building diffora needs a C compiler. The rest of diffora only sees the
// lang.File values this package returns.
package ts

import (
	"path"
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/javascript"
	"github.com/smacker/go-tree-sitter/typescript/tsx"
	"github.com/smacker/go-tree-sitter/typescript/typescript"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/treeutil"
)

// Parser implements lang.Parser for TypeScript and JavaScript.
type Parser struct{}

// New returns a TypeScript and JavaScript parser.
func New() Parser { return Parser{} }

// Handles reports whether path is a supported source file (declaration files excluded).
func (Parser) Handles(rel string) bool {
	if isJavaScript(rel) {
		return true
	}
	return (strings.HasSuffix(rel, ".ts") || strings.HasSuffix(rel, ".tsx")) && !strings.HasSuffix(rel, ".d.ts")
}

func isJavaScript(rel string) bool {
	switch path.Ext(rel) {
	case ".js", ".mjs", ".jsx":
		return true
	}
	return false
}

// Parse reads one TypeScript or JavaScript file.
func (Parser) Parse(rel string, src []byte) (lang.File, error) {
	grammar := typescript.GetLanguage()
	if isJavaScript(rel) {
		grammar = javascript.GetLanguage()
	} else if strings.HasSuffix(rel, ".tsx") {
		grammar = tsx.GetLanguage()
	}
	fi, tree, err := treeutil.Parse(rel, src, grammar)
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()
	treeutil.Walk(root, func(n *sitter.Node) {
		switch n.Type() {
		case "import_statement":
			fi.Imports = append(fi.Imports, readImport(n, src))
		case "export_statement":
			fi.Exports = append(fi.Exports, readExport(n, src)...)
			// `export default () => ...` and other unnamed default exports:
			// give them a definition named "default" so importers can land on it.
			if isDefaultExport(n) && n.ChildByFieldName("source") == nil && defaultName(n, src) == "" {
				fi.Defs = append(fi.Defs, treeutil.Def("default", "function", n))
			}
		case "function_declaration", "generator_function_declaration":
			if name := treeutil.Field(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "function", n))
			}
		case "class_declaration":
			if name := treeutil.Field(n, "name", src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "class", n))
			}
		case "method_definition":
			name := treeutil.Field(n, "name", src)
			if cls := enclosingClass(n, src); cls != "" && name != "" {
				name = cls + "." + name
			}
			if name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "method", n))
			}
		case "variable_declarator":
			v := n.ChildByFieldName("value")
			if v != nil && (v.Type() == "arrow_function" || v.Type() == "function_expression" || v.Type() == "function") {
				if name := treeutil.Field(n, "name", src); name != "" {
					fi.Defs = append(fi.Defs, treeutil.Def(name, "const-function", n))
				}
			} else if nm := n.ChildByFieldName("name"); nm != nil && nm.Type() == "identifier" && topLevel(n) {
				// a constant or table object other files import and use
				fi.Defs = append(fi.Defs, treeutil.Def(nm.Content(src), "const", n))
			}
		case "interface_declaration", "type_alias_declaration", "enum_declaration":
			if name := treeutil.Field(n, "name", src); name != "" {
				d := treeutil.Def(name, "type", n)
				d.Erased = n.Type() != "enum_declaration"
				fi.Defs = append(fi.Defs, d)
			}
		case "identifier", "property_identifier":
			if ld, ok := readRequire(n, src); ok {
				fi.Loads = append(fi.Loads, ld)
			}
		case "call_expression", "new_expression":
			if mod, ok := dynamicImport(n, src); ok {
				fi.Imports = append(fi.Imports, lang.Import{Module: mod, Line: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1, TypeOnly: inType(n)})
				break
			}
			if computed(n, src) {
				fi.Loads = append(fi.Loads, lang.Load{Text: treeutil.Snippet(n, src), Line: treeutil.Line(n)})
			}
			fnField := "function"
			if n.Type() == "new_expression" {
				fnField = "constructor"
			}
			// `foo(x).catch(...)` is two call nodes; the inner one is the call
			// to foo, so the outer one (a call on foo's result) is skipped.
			f := n.ChildByFieldName(fnField)
			if f == nil {
				break
			}
			if name, root, ok := treeutil.Callee(f, src, callNodes); ok {
				fi.Calls = append(fi.Calls, lang.Call{
					Callee:  f.Content(src),
					Name:    name,
					Root:    root,
					Line:    int(n.StartPoint().Row) + 1,
					EndLine: int(n.EndPoint().Row) + 1,
					In:      enclosingDef(n, src),
				})
			}
		}
	})
	fi.Refs = treeutil.Refs(root, src, fi.Imports, refNodes)
	return fi, nil
}

var callNodes = treeutil.CallNodes{
	Calls:      map[string]string{"call_expression": "function"},
	Members:    map[string][2]string{"member_expression": {"object", "property"}},
	Names:      map[string]bool{"identifier": true},
	Wraps:      map[string]bool{"await_expression": true, "parenthesized_expression": true, "non_null_expression": true},
	WrapsChain: true,
}

var refNodes = treeutil.RefNodes{
	Skip: func(n *sitter.Node) bool {
		return n.Type() == "import_statement" || (n.Type() == "export_statement" && n.ChildByFieldName("source") != nil)
	},
	Names: map[string]bool{"identifier": true, "type_identifier": true, "shorthand_property_identifier": true},
	In:    enclosingDef,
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

func unquote(s string) string { return strings.Trim(s, "\"'`") }

func readImport(n *sitter.Node, src []byte) lang.Import {
	im := lang.Import{Line: int(n.StartPoint().Row) + 1, EndLine: int(n.EndPoint().Row) + 1, Module: unquote(treeutil.Field(n, "source", src))}
	treeutil.Walk(n, func(c *sitter.Node) {
		switch c.Type() {
		case "import_specifier":
			imp := treeutil.Field(c, "name", src)
			loc := imp
			if a := treeutil.Field(c, "alias", src); a != "" {
				loc = a
			}
			im.Specs = append(im.Specs, lang.Spec{Imported: imp, Local: loc})
			if hasType(c) {
				im.Types = append(im.Types, loc)
			}
		case "namespace_import", "import_require_clause":
			if c.Type() == "import_require_clause" {
				im.Module = unquote(treeutil.Field(c, "source", src))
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
	if hasType(n) {
		im.Types = nil
		for _, s := range im.Specs {
			im.Types = append(im.Types, s.Local)
		}
	}
	im.TypeOnly = len(im.Specs) > 0 && len(im.Types) == len(im.Specs)
	return im
}

// hasType reports whether n itself says `type`, as in `import type` and `{ type A }`.
func hasType(n *sitter.Node) bool {
	for i := 0; i < int(n.ChildCount()); i++ {
		if n.Child(i).Type() == "type" {
			return true
		}
	}
	return false
}

// inType reports whether n is part of a type, as in `let m: typeof import("m")`.
func inType(n *sitter.Node) bool {
	for p := n.Parent(); p != nil && !strings.HasSuffix(p.Type(), "_statement"); p = p.Parent() {
		if strings.HasPrefix(p.Type(), "type_") {
			return p.Type() != "type_assertion"
		}
	}
	return false
}

var globals = map[string]bool{"globalThis": true, "global": true, "window": true, "self": true}

// readRequire reads one mention of require or eval. Naming a variable or a parameter
// `require` loads nothing, and neither does `require.main`.
func readRequire(n *sitter.Node, src []byte) (lang.Load, bool) {
	name := n.Content(src)
	if name == "eval" || strings.Contains(name, `\u`) { // an escape can spell any name
		p := n.Parent()
		return lang.Load{Text: treeutil.Snippet(p, src), Line: treeutil.Line(n)}, n.Type() == "identifier" || globals[treeutil.Field(p, "object", src)]
	}
	if name != "require" {
		return lang.Load{}, false
	}
	at := n
	p := n.Parent()
	if p.Type() == "member_expression" && treeutil.IsField(p, "property", n) {
		at, p = p, p.Parent()
	} else if n.Type() == "property_identifier" {
		return lang.Load{}, false
	}
	switch {
	case p.Type() == "member_expression" && treeutil.Field(p, "property", src) == "main",
		p.Type() == "variable_declarator" && treeutil.IsField(p, "name", at),
		p.Type() == "required_parameter", p.Type() == "formal_parameters":
		return lang.Load{}, false
	case p.Type() == "call_expression" && treeutil.IsField(p, "function", at):
		mod, _ := onlyString(p, src)
		return lang.Load{Module: mod, Text: treeutil.Snippet(p, src), Line: treeutil.Line(p)}, true
	}
	return lang.Load{Text: treeutil.Snippet(p, src), Line: treeutil.Line(n)}, true
}

// computed reports whether a call loads code whose name or text is worked out at
// run time.
func computed(n *sitter.Node, src []byte) bool {
	f := n.ChildByFieldName("function")
	if f == nil {
		return treeutil.Field(n, "constructor", src) == "Function"
	}
	switch s := f.Content(src); s {
	case "import":
		return true
	case "createRequire":
		p := n.Parent()
		return p.Type() != "variable_declarator" || treeutil.Field(p, "name", src) != "require"
	default:
		return s == "Function" || strings.HasPrefix(s, "import.meta.glob")
	}
}

func dynamicImport(n *sitter.Node, src []byte) (string, bool) {
	if f := n.ChildByFieldName("function"); f == nil || f.Type() != "import" {
		return "", false
	}
	return onlyString(n, src)
}

// onlyString is the first argument of a call, when it is a fixed string.
func onlyString(call *sitter.Node, src []byte) (string, bool) {
	args := call.ChildByFieldName("arguments")
	if args == nil {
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
	mod := unquote(treeutil.Field(n, "source", src))
	var out []lang.Export
	hasClause := false
	treeutil.Walk(n, func(c *sitter.Node) {
		if c.Type() == "export_specifier" {
			hasClause = true
			orig := treeutil.Field(c, "name", src)
			name := orig
			if a := treeutil.Field(c, "alias", src); a != "" {
				name = a
			}
			out = append(out, lang.Export{Name: name, Original: orig, Module: mod, Line: line, EndLine: end, TypeOnly: hasType(n) || hasType(c)})
		}
	})
	if !hasClause && mod != "" {
		// `export * from "m"` or `export * as ns from "m"`
		out = append(out, lang.Export{Name: "*", Original: "*", Module: mod, Line: line, EndLine: end, TypeOnly: hasType(n)})
	}
	if isDefaultExport(n) && mod == "" {
		if name := defaultName(n, src); name != "" {
			out = append(out, lang.Export{Name: "default", Original: name, Line: line})
		}
	}
	if decl := n.ChildByFieldName("declaration"); decl != nil && !isDefaultExport(n) {
		if name := treeutil.Field(decl, "name", src); name != "" {
			out = append(out, lang.Export{Name: name, Original: name, Line: line})
		}
		if decl.Type() == "lexical_declaration" || decl.Type() == "variable_declaration" {
			for i := 0; i < int(decl.NamedChildCount()); i++ {
				if v := decl.NamedChild(i); v.Type() == "variable_declarator" {
					if name := treeutil.Field(v, "name", src); name != "" {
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
		return treeutil.Field(decl, "name", src)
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
			return treeutil.Field(p, "name", src)
		}
	}
	return ""
}

// enclosingDef names the function, method or const-function around n.
func enclosingDef(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		switch p.Type() {
		case "function_declaration", "generator_function_declaration":
			return treeutil.Field(p, "name", src)
		case "method_definition":
			name := treeutil.Field(p, "name", src)
			if cls := enclosingClass(p, src); cls != "" {
				return cls + "." + name
			}
			return name
		case "arrow_function", "function_expression", "function":
			if pp := p.Parent(); pp != nil && pp.Type() == "variable_declarator" {
				return treeutil.Field(pp, "name", src)
			}
		}
	}
	return ""
}
