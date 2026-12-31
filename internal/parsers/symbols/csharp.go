package symbols

import (
	"strings"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// C# namespaces are logical names, not directories. Ambiguous class names
// (for example two projects declaring the same type) are not guessed.
func (ix *Index) resolveCS(spec string) (string, Kind) {
	if files := ix.tabs.csTypes[spec]; len(files) != 0 {
		if len(files) == 1 {
			return files[0], Internal
		}
		return "", Unresolved
	}
	if files := ix.tabs.csByNamespace[spec]; len(files) != 0 {
		return files[0], Internal
	}
	for ns := range ix.tabs.csByNamespace {
		if ns != "" && strings.HasPrefix(spec, ns+".") {
			return "", Unresolved
		}
	}
	return "", External
}

func csQualified(namespace, name string) string {
	if namespace == "" {
		return name
	}
	return namespace + "." + name
}

// csType chooses a unique declared type from the candidate names. The second
// result distinguishes no match from an ambiguous match, so callers never
// try a lower-priority namespace to work around ambiguity.
func (ix *Index) csType(candidates []string) (name string, any bool) {
	for _, c := range candidates {
		if files := ix.tabs.csTypes[c]; len(files) > 0 {
			if len(files) > 1 || (name != "" && name != c) {
				return "", true
			}
			name, any = c, true
		}
	}
	return
}

// csReceiver finds the type named by a receiver. Explicit aliases take
// precedence, then enclosing namespaces, then namespaces introduced by using.
func (ix *Index) csReceiver(f *lang.File, receiver string) (name, module string) {
	root, suffix, _ := strings.Cut(receiver, ".")
	for i := len(f.Imports) - 1; i >= 0; i-- {
		im := f.Imports[i]
		if !im.Alias || len(im.Specs) != 1 || im.Specs[0].Local != root {
			continue
		}
		target := im.Module
		if suffix != "" {
			target += "." + suffix
		}
		name, _ := ix.csType([]string{target})
		return name, im.Module
	}
	for ns := f.Package; ns != ""; {
		if name, any := ix.csType([]string{csQualified(ns, receiver)}); any {
			return name, name
		}
		i := strings.LastIndexByte(ns, '.')
		if i < 0 {
			break
		}
		ns = ns[:i]
	}
	var candidates []string
	candidates = append(candidates, receiver)
	for _, im := range f.Imports {
		if len(im.Specs) == 0 {
			candidates = append(candidates, csQualified(im.Module, receiver))
		}
	}
	name, _ = ix.csType(candidates)
	if name == "" {
		return "", ""
	}
	for _, im := range f.Imports {
		if len(im.Specs) == 0 && name == csQualified(im.Module, receiver) {
			return name, im.Module
		}
	}
	return name, name
}

// csTarget lands on the actual defining file, not on an arbitrary file in
// the namespace. Constructors land on the type; methods must be static.
// Overloads stay at the type definition rather than picking a signature.
func (ix *Index) csTarget(full, method string, constructor bool) (Target, bool) {
	paths := ix.tabs.csTypes[full]
	if len(paths) != 1 {
		return Target{}, false
	}
	file := ix.files[paths[0]]
	name := strings.TrimPrefix(full, csQualified(file.Package, ""))
	var typ lang.Def
	for _, d := range file.Defs {
		if d.Name == name && (d.Kind == "class" || d.Kind == "type") {
			typ = d
			break
		}
	}
	if typ.Name == "" {
		return Target{}, false
	}
	if constructor {
		if typ.Kind != "class" {
			return Target{}, false
		}
		return Target{File: file.Path, Symbol: name, Def: typ}, true
	}

	symbol := name + "." + method
	var matches []lang.Def
	for _, d := range file.Defs {
		if d.Name == symbol && d.Kind == "method" && d.Static {
			matches = append(matches, d)
		}
	}
	if len(matches) == 0 {
		return Target{}, false
	}
	d := typ
	if len(matches) == 1 {
		d = matches[0]
	}
	return Target{File: file.Path, Symbol: symbol, Def: d}, true
}

func (ix *Index) csCalls(p string, f *lang.File) []Resolved {
	var out []Resolved
	for _, c := range f.Calls {
		var target Target
		var module string
		var ok bool
		if c.Constructor {
			typ, from := ix.csReceiver(f, c.Callee)
			target, ok = ix.csTarget(typ, "", true)
			module = from
		} else if at := strings.LastIndexByte(c.Callee, '.'); at >= 0 {
			typ, from := ix.csReceiver(f, c.Callee[:at])
			target, ok = ix.csTarget(typ, c.Callee[at+1:], false)
			module = from
		} else {
			// A bare call may come from 'using static'. If two distinct
			// types have such a member, do not invent a receiver.
			for _, im := range f.Imports {
				if im.Alias || len(im.Specs) != 1 || im.Specs[0].Local != "" {
					continue
				}
				if len(ix.tabs.csTypes[im.Module]) > 1 {
					ok = false
					break
				}
				if t, found := ix.csTarget(im.Module, c.Name, false); found {
					if ok && (target.File != t.File || target.Symbol != t.Symbol) {
						ok = false
						break
					}
					target, ok, module = t, true, im.Module
				}
			}
		}
		if ok && target.File != p {
			out = append(out, Resolved{From: p, Call: c, Module: module,
				Symbol: target.Symbol, Kind: Internal, To: target.File, Def: target.Def, Found: true})
		}
	}
	return out
}
