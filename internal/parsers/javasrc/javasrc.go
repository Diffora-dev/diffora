//go:build !notreesitter

// Package javasrc reads Java files with tree-sitter and returns lang.File
// values. It needs cgo, like the TypeScript reader.
//
// How Java maps onto lang.File:
//   - File.Package is the `package` line.
//   - `import com.foo.Baz;` is Import{Module: "com.foo.Baz", Specs: [{Baz, Baz}]}:
//     the module is the class's full name, and the resolver finds the file that
//     declares it. `import com.foo.*;` has Module "com.foo.*" and no Specs.
//     `import static com.foo.Util.helper;` is Module "com.foo.Util" with the
//     spec {helper, helper}.
//   - Defs are classes, interfaces, enums and records ("Outer.Inner") and their
//     methods and constructors ("Outer.run", "Outer.Outer").
//   - A call has Root set to the first name in the callee. A call with no
//     receiver (`helper(1)`) has Root equal to the method name, so a static
//     import of it matches.
package javasrc

import (
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/java"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/treeutil"
)

// Parser implements lang.Parser for .java files.
type Parser struct{}

// New returns a Java reader.
func New() Parser { return Parser{} }

// Handles reports whether path is a Java source file.
func (Parser) Handles(path string) bool { return strings.HasSuffix(path, ".java") }

var classLike = map[string]bool{
	"class_declaration": true, "interface_declaration": true, "enum_declaration": true,
	"record_declaration": true, "annotation_type_declaration": true,
}

// Parse reads one Java file.
func (Parser) Parse(rel string, src []byte) (lang.File, error) {
	fi, tree, err := treeutil.Parse(rel, src, java.GetLanguage())
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()
	treeutil.Walk(root, func(n *sitter.Node) {
		switch n.Type() {
		case "package_declaration":
			for i := 0; i < int(n.NamedChildCount()); i++ {
				if c := n.NamedChild(i); c.Type() == "scoped_identifier" || c.Type() == "identifier" {
					fi.Package = c.Content(src)
				}
			}
		case "import_declaration":
			if im, ok := readImport(n, src); ok {
				fi.Imports = append(fi.Imports, im)
			}
		case "class_declaration", "enum_declaration", "record_declaration", "annotation_type_declaration":
			if name := qualified(n, src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "class", n))
			}
		case "interface_declaration":
			if name := qualified(n, src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "type", n))
			}
		case "method_declaration", "constructor_declaration":
			if name := methodName(n, src); name != "" {
				fi.Defs = append(fi.Defs, treeutil.Def(name, "method", n))
			}
		case "method_invocation":
			name := treeutil.Field(n, "name", src)
			obj := n.ChildByFieldName("object")
			if name == "" || (obj != nil && obj.Type() == "method_invocation") {
				return // a call on the result of another call is that call's business
			}
			c := lang.Call{Name: name, Callee: name, Root: name, Line: treeutil.Line(n), EndLine: treeutil.EndLine(n), In: enclosingDef(n, src)}
			if obj != nil {
				c.Callee = obj.Content(src) + "." + name
				c.Root = rootName(obj, src)
			}
			fi.Calls = append(fi.Calls, c)
		case "object_creation_expression":
			if t := n.ChildByFieldName("type"); t != nil {
				callee := typeName(t, src)
				fi.Calls = append(fi.Calls, lang.Call{
					Callee: callee, Name: lastSegment(callee), Root: firstSegment(callee),
					Line: treeutil.Line(n), EndLine: treeutil.EndLine(n), In: enclosingDef(n, src),
				})
			}
		}
	})
	fi.Refs = readRefs(root, src, fi.Imports)
	return fi, nil
}

func readImport(n *sitter.Node, src []byte) (lang.Import, bool) {
	im := lang.Import{Line: treeutil.Line(n), EndLine: treeutil.EndLine(n)}
	name, static, star := "", false, false
	for i := 0; i < int(n.ChildCount()); i++ {
		switch c := n.Child(i); c.Type() {
		case "scoped_identifier", "identifier":
			name = c.Content(src)
		case "static":
			static = true
		case "asterisk":
			star = true
		}
	}
	if name == "" {
		return im, false
	}
	last := lastSegment(name)
	switch {
	case star:
		im.Module = name + ".*"
	case static:
		im.Module = strings.TrimSuffix(name, "."+last)
		im.Specs = []lang.Spec{{Imported: last, Local: last}}
	default:
		im.Module = name
		im.Specs = []lang.Spec{{Imported: last, Local: last}}
	}
	return im, true
}

// qualified names a class-like declaration with its enclosing classes: "Outer.Inner".
func qualified(n *sitter.Node, src []byte) string {
	name := treeutil.Field(n, "name", src)
	if name == "" {
		return ""
	}
	if outer := classChain(n, src); outer != "" {
		return outer + "." + name
	}
	return name
}

// classChain is the dotted names of the classes around n, outermost first.
func classChain(n *sitter.Node, src []byte) string {
	var names []string
	for p := n.Parent(); p != nil; p = p.Parent() {
		if classLike[p.Type()] {
			if nm := treeutil.Field(p, "name", src); nm != "" {
				names = append([]string{nm}, names...)
			}
		}
	}
	return strings.Join(names, ".")
}

func methodName(n *sitter.Node, src []byte) string {
	name := treeutil.Field(n, "name", src)
	if name == "" {
		return ""
	}
	if cls := classChain(n, src); cls != "" {
		return cls + "." + name
	}
	return name
}

// enclosingDef names the method or constructor around n.
func enclosingDef(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "method_declaration" || p.Type() == "constructor_declaration" {
			return methodName(p, src)
		}
	}
	return ""
}

// rootName returns the first name of a receiver: `a.b.c` gives a.
func rootName(f *sitter.Node, src []byte) string {
	for f != nil {
		switch f.Type() {
		case "identifier", "type_identifier":
			return f.Content(src)
		case "this", "super":
			return f.Content(src)
		case "field_access":
			f = f.ChildByFieldName("object")
		case "scoped_identifier", "scoped_type_identifier":
			return firstSegment(f.Content(src))
		case "method_invocation":
			f = f.ChildByFieldName("object")
		case "parenthesized_expression", "cast_expression":
			if f.NamedChildCount() == 0 {
				return ""
			}
			f = f.NamedChild(int(f.NamedChildCount()) - 1)
		default:
			return ""
		}
	}
	return ""
}

// typeName is the plain name of a type in `new T<X>(...)`: generics are dropped.
func typeName(t *sitter.Node, src []byte) string {
	if t.Type() == "generic_type" && t.NamedChildCount() > 0 {
		return typeName(t.NamedChild(0), src)
	}
	return t.Content(src)
}

func firstSegment(s string) string {
	if i := strings.IndexByte(s, '.'); i >= 0 {
		return s[:i]
	}
	return s
}

func lastSegment(s string) string {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[i+1:]
	}
	return s
}

// readRefs finds mentions of imported names outside import and package lines:
// a type in a declaration or cast, a value passed along, a receiver.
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
		case "import_declaration", "package_declaration":
			return
		case "identifier", "type_identifier":
			if name := n.Content(src); locals[name] && !isDeclaredName(n) {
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

// isDeclaredName reports whether an identifier only names a method, field,
// variable or parameter rather than referring to something imported.
func isDeclaredName(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	field := func(f string) bool { c := p.ChildByFieldName(f); return c != nil && c.Equal(n) }
	switch p.Type() {
	case "method_invocation", "method_declaration", "constructor_declaration", "variable_declarator", "formal_parameter", "enum_constant":
		return field("name")
	case "field_access":
		return field("field")
	case "class_declaration", "interface_declaration", "enum_declaration", "record_declaration":
		return field("name")
	}
	return false
}
