package symbols

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/lang"
)

// chainIndex is a small repo shaped like the excalidraw cases that were
// untraced: a default export, import-then-re-export, a re-export of an npm
// package's names, and a JSON file another station owns.
func chainIndex() *Index {
	files := []lang.File{
		{Path: "app/App.tsx",
			Imports: []lang.Import{
				{Module: "./collab/Collab", Specs: []lang.Spec{{Imported: "default", Local: "Collab"}}, Line: 1},
				{Module: "./app-jotai", Specs: []lang.Spec{{Imported: "useAtom", Local: "useAtom"}}, Line: 2},
				{Module: "@lib/editor", Specs: []lang.Spec{{Imported: "Trigger", Local: "Trigger"}}, Line: 3},
				{Module: "./Panel", Specs: []lang.Spec{{Imported: "default", Local: "Panel"}}, Line: 4},
				{Module: "./Card", Specs: []lang.Spec{{Imported: "default", Local: "Card"}}, Line: 5},
			},
			Calls: []lang.Call{
				{Callee: "useAtom", Name: "useAtom", Root: "useAtom", Line: 20, In: "App"},
				{Callee: "Collab", Name: "Collab", Root: "Collab", Line: 21, In: "App"},
			},
			Refs: []lang.Ref{{Name: "Trigger", Line: 30, In: "App"}, {Name: "Panel", Line: 31, In: "App"}, {Name: "Card", Line: 32, In: "App"}}},
		{Path: "app/collab/Collab.tsx",
			Exports: []lang.Export{{Name: "default", Original: "Collab", Line: 9}},
			Defs:    []lang.Def{{Name: "Collab", Kind: "class", StartLine: 3, EndLine: 8}}},
		{Path: "app/Panel.tsx", // an anonymous default export has a def named "default"
			Defs: []lang.Def{{Name: "default", Kind: "function", StartLine: 2, EndLine: 9}}},
		{Path: "app/Card.tsx", // no default export recorded: the def named like the file
			Defs: []lang.Def{{Name: "Card", Kind: "function", StartLine: 2, EndLine: 9}}},
		{Path: "app/app-jotai.ts",
			Imports: []lang.Import{{Module: "jotai", Specs: []lang.Spec{{Imported: "useAtom", Local: "useAtom"}}, Line: 1, EndLine: 8}},
			Exports: []lang.Export{{Name: "useAtom", Original: "useAtom", Line: 10}}},
		{Path: "lib/editor/index.ts",
			Imports: []lang.Import{{Module: "./Trigger", Specs: []lang.Spec{{Imported: "default", Local: "Trigger"}}, Line: 1}},
			Exports: []lang.Export{{Name: "Trigger", Original: "Trigger", Line: 5}}},
		{Path: "lib/editor/Trigger.tsx",
			Exports: []lang.Export{{Name: "default", Original: "Trigger", Line: 9}},
			Defs:    []lang.Def{{Name: "Trigger", Kind: "const-function", StartLine: 2, EndLine: 8}}},
		{Path: "lib/editor/i18n.ts",
			Imports: []lang.Import{
				{Module: "./locales/en.json", Specs: []lang.Spec{{Imported: "default", Local: "en"}}, Line: 1},
				{Module: "./i18n.scss", Line: 2},
			},
			Refs: []lang.Ref{{Name: "en", Line: 7, In: "t"}}},
	}
	all := []string{"lib/editor/locales/en.json", "lib/editor/i18n.scss", "lib/editor/package.json"}
	for _, f := range files {
		all = append(all, f.Path)
	}
	exists := func(p string) bool {
		for _, f := range all {
			if f == p {
				return true
			}
		}
		return false
	}
	read := func(p string) ([]byte, error) {
		return []byte(`{"name":"@lib/editor","main":"./index.ts"}`), nil
	}
	ws := LoadWorkspace(all, read, exists)
	owner := func(p string) string {
		switch {
		case strings.HasPrefix(p, "app/"):
			return "app"
		case strings.HasPrefix(p, "lib/editor/locales/"):
			return "locales"
		case strings.HasPrefix(p, "lib/editor/"):
			return "editor"
		}
		return ""
	}
	ix := NewIndex(files, ws, owner)
	ix.SetFiles(all)
	return ix
}

func TestDefaultImportResolves(t *testing.T) {
	ix := chainIndex()
	for _, r := range ix.ResolveCalls("app/App.tsx") {
		if r.Call.Callee == "Collab" && (!r.Found || r.To != "app/collab/Collab.tsx" || r.Def.Name != "Collab") {
			t.Errorf("default import call: %+v", r)
		}
	}
	got := map[string]Resolved{}
	for _, r := range ix.ResolveRefs("app/App.tsx") {
		got[r.Call.Callee] = r
	}
	if r := got["Panel"]; !r.Found || r.To != "app/Panel.tsx" || r.Def.Name != "default" {
		t.Errorf("anonymous default export: %+v", r)
	}
	if r := got["Card"]; !r.Found || r.To != "app/Card.tsx" {
		t.Errorf("def named like the file: %+v", r)
	}
}

func TestImportThenReexportOfDefault(t *testing.T) {
	ix := chainIndex()
	var r Resolved
	for _, x := range ix.ResolveRefs("app/App.tsx") {
		if x.Call.Callee == "Trigger" {
			r = x
		}
	}
	if !r.Found || r.To != "lib/editor/Trigger.tsx" || r.Def.Name != "Trigger" {
		t.Errorf("import then re-export: %+v", r)
	}
}

func TestReexportOfPackageNameIsTracedToTheReexportingFile(t *testing.T) {
	ix := chainIndex()
	var r Resolved
	for _, x := range ix.ResolveCalls("app/App.tsx") {
		if x.Call.Callee == "useAtom" {
			r = x
		}
	}
	if !r.Found || r.To != "app/app-jotai.ts" || r.Def.Kind != "reexport" {
		t.Errorf("re-exported package name: %+v", r)
	}
	for _, u := range ix.CrossStation() {
		if u.From == "app" && u.To == "app" {
			t.Errorf("a use inside one station must not cross: %+v", u)
		}
	}
}

func TestImportOfAJSONFileCountsAsAUse(t *testing.T) {
	ix := chainIndex()
	if _, kind := ix.ResolveModule("lib/editor/i18n.ts", "./locales/en.json"); kind != Internal {
		t.Errorf("a json import should resolve, got %s", kind)
	}
	if _, kind := ix.ResolveModule("lib/editor/i18n.ts", "./i18n.scss"); kind != Internal {
		t.Errorf("a style import should resolve, got %s", kind)
	}
	found := false
	for _, u := range ix.CrossStation() {
		if u.From == "editor" && u.To == "locales" {
			found = true
		}
	}
	if !found {
		t.Errorf("editor -> locales not found in %+v", ix.CrossStation())
	}
	if _, kind := ix.ResolveModule("lib/editor/i18n.ts", "./missing.json"); kind != Unresolved {
		t.Errorf("a missing file is still unresolved, got %s", kind)
	}
}
