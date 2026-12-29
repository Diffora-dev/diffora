//go:build !notreesitter

// Package pysrc reads Python files with tree-sitter and returns lang.File
// values. It needs cgo, like the TypeScript reader.
//
// How Python maps onto lang.File:
//   - `import a.b as c` is Import{Module: "a.b", Specs: [{*, c}]}; without an
//     alias the local name is the first segment: `import a.b` binds "a".
//   - `from .x import y as z` is Import{Module: ".x", Specs: [{y, z}]}. The
//     leading dots are kept; the resolver counts them.
//   - Every `from m import y` also becomes an Export, because in Python the
//     importing module has y as an attribute. That is how a package's
//     __init__.py re-exports names its submodules define.
//   - Defs are module-level functions, classes, module-level assignments and
//     the methods of classes ("Class.method"). Functions nested inside other
//     functions are left out; their lines belong to the outer definition.
package pysrc

import (
	"strings"

	sitter "github.com/smacker/go-tree-sitter"
	"github.com/smacker/go-tree-sitter/python"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/treeutil"
)

// Parser implements lang.Parser for .py files.
type Parser struct{}

// New returns a Python reader.
func New() Parser { return Parser{} }

// Handles reports whether path is a Python source file.
func (Parser) Handles(path string) bool { return strings.HasSuffix(path, ".py") }

// Parse reads one Python file.
func (Parser) Parse(rel string, src []byte) (lang.File, error) {
	fi, tree, err := treeutil.Parse(rel, src, python.GetLanguage())
	if err != nil {
		return fi, err
	}
	defer tree.Close()
	root := tree.RootNode()
	treeutil.Walk(root, func(n *sitter.Node) {
		if loadsCode(n, src) {
			fi.Loads = append(fi.Loads, lang.Load{Text: treeutil.Snippet(n, src), Line: treeutil.Line(n)})
		}
		switch n.Type() {
		case "import_statement":
			for _, im := range readImport(n, src) {
				fi.Imports = append(fi.Imports, forTypes(im, n, src))
			}
		case "import_from_statement":
			im := forTypes(readFrom(n, src), n, src)
			fi.Imports = append(fi.Imports, im)
			for _, s := range im.Specs {
				fi.Exports = append(fi.Exports, lang.Export{Name: s.Local, Original: s.Imported, Module: im.Module, Line: im.Line, EndLine: im.EndLine, TypeOnly: im.TypeOnly})
			}
			if hasWildcard(n) {
				fi.Exports = append(fi.Exports, lang.Export{Name: "*", Original: "*", Module: im.Module, Line: im.Line, EndLine: im.EndLine, TypeOnly: im.TypeOnly})
			}
		case "function_definition":
			if name := treeutil.Field(n, "name", src); name != "" {
				if cls, ok := directClass(n, src); ok {
					if cls != "" {
						fi.Defs = append(fi.Defs, treeutil.Def(cls+"."+name, "method", n))
					}
				} else if !insideFunction(n) {
					fi.Defs = append(fi.Defs, treeutil.Def(name, "function", n))
				}
			}
		case "class_definition":
			if name := treeutil.Field(n, "name", src); name != "" && !insideFunction(n) {
				if outer, ok := directClass(n, src); ok && outer != "" {
					name = outer + "." + name
				}
				fi.Defs = append(fi.Defs, treeutil.Def(name, "class", n))
			}
		case "assignment":
			if left := n.ChildByFieldName("left"); left != nil && left.Type() == "identifier" && moduleLevel(n) {
				fi.Defs = append(fi.Defs, treeutil.Def(left.Content(src), "const", n))
			}
		case "call":
			f := n.ChildByFieldName("function")
			if f == nil {
				return
			}
			name, root, ok := treeutil.Callee(f, src, callNodes)
			if !ok {
				return
			}
			fi.Calls = append(fi.Calls, lang.Call{
				Callee:  f.Content(src),
				Name:    name,
				Root:    root,
				Line:    treeutil.Line(n),
				EndLine: treeutil.EndLine(n),
				In:      enclosingDef(n, src),
			})
		}
	})
	fi.Refs = treeutil.Refs(root, src, fi.Imports, refNodes)
	return fi, nil
}

// forTypes marks an import that sits under `if TYPE_CHECKING:`, which never runs.
func forTypes(im lang.Import, n *sitter.Node, src []byte) lang.Import {
	for p := n.Parent(); p != nil; n, p = p, p.Parent() {
		if p.Type() != "if_statement" || !treeutil.IsField(p, "consequence", n) {
			continue
		}
		if c := treeutil.Field(p, "condition", src); c == "TYPE_CHECKING" || c == "typing.TYPE_CHECKING" {
			im.TypeOnly = true
			for _, s := range im.Specs {
				im.Types = append(im.Types, s.Local)
			}
			break
		}
	}
	return im
}

// loadsCode reports whether n loads code by a name no import statement shows, or
// changes where imports are looked up.
func loadsCode(n *sitter.Node, src []byte) bool {
	switch n.Type() {
	case "import_statement":
		for _, im := range readImport(n, src) {
			if loaders[im.Module] {
				return true
			}
		}
	case "import_from_statement":
		im := readFrom(n, src)
		return loaders[im.Module] && !(len(im.Specs) == 1 && (im.Specs[0].Imported == "metadata" || im.Specs[0].Imported == "resources"))
	case "attribute":
		s := n.Content(src)
		return s == "sys.path" || s == "sys.modules" || s == "sys.meta_path"
	case "call":
		s := treeutil.Field(n, "function", src)
		last := s[strings.LastIndexByte(s, '.')+1:]
		return s == "__import__" || s == "exec" || s == "eval" || last == "import_module" || last == "import_string"
	}
	return false
}

var loaders = map[string]bool{"importlib": true, "importlib.util": true, "importlib.machinery": true, "runpy": true, "imp": true}

// readImport reads `import a, b.c as d`: one Import per module named.
func readImport(n *sitter.Node, src []byte) []lang.Import {
	var out []lang.Import
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		im := lang.Import{Line: treeutil.Line(n), EndLine: treeutil.EndLine(n)}
		switch c.Type() {
		case "dotted_name":
			im.Module = c.Content(src)
			local := im.Module
			if j := strings.IndexByte(local, '.'); j >= 0 {
				local = local[:j]
			}
			im.Specs = []lang.Spec{{Imported: "*", Local: local}}
		case "aliased_import":
			im.Module = treeutil.Field(c, "name", src)
			im.Specs = []lang.Spec{{Imported: "*", Local: treeutil.Field(c, "alias", src)}}
		default:
			continue
		}
		out = append(out, im)
	}
	return out
}

// readFrom reads `from m import a, b as c`. The module keeps its leading dots.
func readFrom(n *sitter.Node, src []byte) lang.Import {
	im := lang.Import{Line: treeutil.Line(n), EndLine: treeutil.EndLine(n)}
	if m := n.ChildByFieldName("module_name"); m != nil {
		im.Module = strings.Join(strings.Fields(m.Content(src)), "")
	}
	for i := 0; i < int(n.NamedChildCount()); i++ {
		c := n.NamedChild(i)
		if c == n.ChildByFieldName("module_name") {
			continue
		}
		switch c.Type() {
		case "dotted_name":
			name := c.Content(src)
			im.Specs = append(im.Specs, lang.Spec{Imported: name, Local: name})
		case "aliased_import":
			name := treeutil.Field(c, "name", src)
			im.Specs = append(im.Specs, lang.Spec{Imported: name, Local: treeutil.Field(c, "alias", src)})
		}
	}
	return im
}

func hasWildcard(n *sitter.Node) bool {
	for i := 0; i < int(n.NamedChildCount()); i++ {
		if n.NamedChild(i).Type() == "wildcard_import" {
			return true
		}
	}
	return false
}

// directClass reports whether n sits directly in a class body (possibly under
// a decorator), and the class's dotted name when it does ("" if the class has none).
func directClass(n *sitter.Node, src []byte) (string, bool) {
	p := n.Parent()
	if p != nil && p.Type() == "decorated_definition" {
		p = p.Parent()
	}
	if p == nil || p.Type() != "block" {
		return "", false
	}
	cls := p.Parent()
	if cls == nil || cls.Type() != "class_definition" {
		return "", false
	}
	name := treeutil.Field(cls, "name", src)
	if outer, ok := directClass(cls, src); ok && outer != "" {
		name = outer + "." + name
	}
	return name, true
}

// insideFunction reports whether n is nested in a function body.
func insideFunction(n *sitter.Node) bool {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "function_definition" {
			return true
		}
	}
	return false
}

// moduleLevel reports whether an assignment is a statement directly in the module.
func moduleLevel(n *sitter.Node) bool {
	st := n.Parent()
	if st == nil || st.Type() != "expression_statement" {
		return false
	}
	g := st.Parent()
	return g != nil && g.Type() == "module"
}

// enclosingDef names the function or method around n.
func enclosingDef(n *sitter.Node, src []byte) string {
	for p := n.Parent(); p != nil; p = p.Parent() {
		if p.Type() == "function_definition" {
			name := treeutil.Field(p, "name", src)
			if cls, ok := directClass(p, src); ok && cls != "" {
				return cls + "." + name
			}
			if !insideFunction(p) {
				return name
			}
		}
	}
	return ""
}

var callNodes = treeutil.CallNodes{
	Calls:   map[string]string{"call": "function"},
	Members: map[string][2]string{"attribute": {"object", "attribute"}},
	Names:   map[string]bool{"identifier": true},
}

var refNodes = treeutil.RefNodes{
	Skip: func(n *sitter.Node) bool {
		return n.Type() == "import_statement" || n.Type() == "import_from_statement"
	},
	Names:    map[string]bool{"identifier": true},
	NameOnly: isNameOnly,
	In:       enclosingDef,
	Member: func(n *sitter.Node, src []byte) string {
		if p := n.Parent(); p != nil && p.Type() == "attribute" && treeutil.IsField(p, "object", n) {
			return treeutil.Field(p, "attribute", src)
		}
		return ""
	},
}

// isNameOnly reports whether an identifier only names something (an attribute
// after a dot, a keyword argument, a definition) instead of referring to a variable.
func isNameOnly(n *sitter.Node) bool {
	p := n.Parent()
	if p == nil {
		return false
	}
	switch p.Type() {
	case "attribute":
		return p.ChildByFieldName("attribute") != nil && p.ChildByFieldName("attribute").Equal(n)
	case "keyword_argument":
		return p.ChildByFieldName("name") != nil && p.ChildByFieldName("name").Equal(n)
	case "function_definition", "class_definition":
		return p.ChildByFieldName("name") != nil && p.ChildByFieldName("name").Equal(n)
	}
	return false
}
