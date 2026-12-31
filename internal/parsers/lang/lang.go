// Package lang holds what a language adapter reports about one source file.
// It has no dependencies, so everything that reasons about code can be tested
// without a parser.
package lang

// Spec is one imported name: `import { a as b } from "m"` is {Imported: a, Local: b}.
// Imported is "*" for a namespace import and "default" for a default import.
type Spec struct{ Imported, Local string }

// Import is one import statement.
type Import struct {
	Module string
	Specs  []Spec
	Line   int
	// EndLine is the last line of the statement, which differs from Line when
	// the import list spans several lines.
	EndLine int
	Alias   bool
	// Types are the local names imported for their type alone (`import type`).
	Types []string
	// TypeOnly is set when nothing of the import is left at run time.
	TypeOnly bool
}

// Load is code a file reaches without an import statement: `require("m")`, or a
// class written with its full name. Module is empty when the code computes the
// name. Text is what the file says. Only `diffora review` reads these.
type Load struct {
	Module, Text string
	Line         int
}

// Export is a re-export (`export { a } from "m"`, `export * from "m"`), a local
// rename (`export { a as b }`, Module empty) or an exported declaration
// (Module empty, Name == Original).
type Export struct {
	Name     string // exported name, "*" for export *
	Original string // name in the source module, for re-exports
	Module   string
	Line     int
	EndLine  int // last line of a re-export statement, which may span several
	TypeOnly bool
}

// Def is a function, method, class or function-valued constant.
type Def struct {
	Name      string // "foo", "Class.method"
	Kind      string // function, method, class, const-function
	StartLine int
	EndLine   int
	Erased    bool // an interface or a type alias, which is gone at run time
	Static    bool `json:",omitempty"` // a C# method declared static, callable by its type name
}

// Call is one call site.
type Call struct {
	Callee string // text of the callee, e.g. "getResendClient().emails.send"
	Name   string // last name in the callee
	Root   string // first identifier in the callee
	Line   int
	// EndLine is where the call expression ends; 0 means it is on one line.
	EndLine     int
	In          string // enclosing definition, "" at module level
	Constructor bool   `json:",omitempty"` // a C# object creation, rather than a method invocation
}

// Ref is one mention of an imported name outside the import statement: a call
// target, a value passed along, a type annotation, a JSX tag. Only names bound
// by an import are recorded, except in Go, where the reader records every
// selector operand and qualified type and the resolver filters them.
type Ref struct {
	Name   string // the name as written
	Member string // the member it names, when there is one: "make" in Baz.make or Baz::make
	Line   int
	In     string // enclosing definition, "" at module level
}

// File is everything found in one source file. Path is relative to the repo root.
type File struct {
	Path       string
	Package    string // declared package: Java's `package a.b`, Go's `package x`, or C# namespace
	Imports    []Import
	Exports    []Export
	Defs       []Def
	Calls      []Call
	Refs       []Ref
	Loads      []Load
	HasError   bool     // the grammar reported syntax errors
	ErrorSpots []string // where, as "line:col  text" (for diagnostics)
	Trivial    map[int]bool
}

// Parser reads source files of one language.
type Parser interface {
	// Handles reports whether this parser reads the file at path.
	Handles(path string) bool
	Parse(path string, src []byte) (File, error)
}
