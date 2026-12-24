package trace

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func spec(n string) []lang.Spec { return []lang.Spec{{Imported: n, Local: n}} }

func fixture() *symbols.Index {
	files := []lang.File{
		{Path: "apps/storefront/route.ts",
			Imports: []lang.Import{{Module: "@h/notifications", Specs: spec("sendVerify"), Line: 1}},
			Defs:    []lang.Def{{Name: "POST", Kind: "function", StartLine: 3, EndLine: 20}},
			Calls:   []lang.Call{{Callee: "sendVerify", Name: "sendVerify", Root: "sendVerify", Line: 10, In: "POST"}}},
		{Path: "apps/storefront/route.test.ts",
			Imports: []lang.Import{{Module: "@h/notifications", Specs: spec("sendDemo")}},
			Calls:   []lang.Call{{Callee: "sendDemo", Name: "sendDemo", Root: "sendDemo", Line: 5, In: "t"}}},
		{Path: "apps/landing/demo.ts",
			Imports: []lang.Import{{Module: "@h/notifications", Specs: spec("sendDemo")}},
			Defs:    []lang.Def{{Name: "POST", Kind: "function", StartLine: 3, EndLine: 20}},
			Calls:   []lang.Call{{Callee: "sendDemo", Name: "sendDemo", Root: "sendDemo", Line: 9, In: "POST"}}},
		{Path: "packages/notifications/index.ts",
			Exports: []lang.Export{
				{Name: "sendVerify", Original: "sendVerify", Module: "./verify", Line: 1},
				{Name: "sendDemo", Original: "sendDemo", Module: "./demo", Line: 2}}},
		{Path: "packages/notifications/verify.ts",
			Imports: []lang.Import{
				{Module: "./client", Specs: spec("getClient"), Line: 1, EndLine: 3},
				{Module: "resend", Specs: spec("Resend"), Line: 4}},
			Defs: []lang.Def{{Name: "sendVerify", Kind: "function", StartLine: 6, EndLine: 30}},
			Calls: []lang.Call{
				{Callee: "getClient", Name: "getClient", Root: "getClient", Line: 8, In: "sendVerify"},
				{Callee: "Resend.send", Name: "send", Root: "Resend", Line: 9, In: "sendVerify"},
				{Callee: "mystery", Name: "mystery", Root: "mystery", Line: 10, In: "sendVerify"}}},
		{Path: "packages/notifications/demo.ts",
			Defs: []lang.Def{{Name: "sendDemo", Kind: "function", StartLine: 3, EndLine: 9}}},
		{Path: "packages/notifications/client.ts",
			Defs: []lang.Def{{Name: "getClient", Kind: "function", StartLine: 1, EndLine: 5}}},
	}
	// make the "mystery" call unresolved: import from a missing module
	files[4].Imports = append(files[4].Imports, lang.Import{Module: "./gone", Specs: spec("mystery"), Line: 5})
	owner := func(p string) string {
		switch {
		case strings.HasPrefix(p, "apps/storefront/"):
			return "storefront"
		case strings.HasPrefix(p, "apps/landing/"):
			return "landing"
		case strings.HasPrefix(p, "packages/notifications/"):
			return "notifications"
		}
		return ""
	}
	ws := symbols.LoadWorkspace(
		[]string{"packages/notifications/package.json"},
		func(string) ([]byte, error) { return []byte(`{"name":"@h/notifications","main":"./index.ts"}`), nil },
		func(p string) bool { return true })
	return symbols.NewIndex(files, ws, owner)
}

func outside(_, spec string) []string {
	if spec == "resend" {
		return []string{"resend"}
	}
	return nil
}

func run(ch map[string][]repo.Range) Output {
	return Run(Input{Index: fixture(), Changed: ch, Outside: outside})
}

func find(o Output, from, to string) (int, bool) {
	for i, l := range o.Lits {
		if l.From == from && l.To == to {
			return i, true
		}
	}
	return 0, false
}

func TestChangeInExportedFunctionLightsOnlyItsCaller(t *testing.T) {
	o := run(map[string][]repo.Range{"packages/notifications/demo.ts": {{Start: 5, End: 5}}})
	if _, ok := find(o, "landing", "notifications"); !ok {
		t.Errorf("landing->notifications not lit: %+v", o.Lits)
	}
	if _, ok := find(o, "storefront", "notifications"); ok {
		t.Errorf("storefront->notifications lit wrongly")
	}
}

func TestRepoTestSettingSkipsMarkedFiles(t *testing.T) {
	ix := fixture()
	ix.SetTests(func(p string) bool { return symbols.IsTest(p) || strings.HasPrefix(p, "apps/landing/") })
	o := Run(Input{Index: ix, Changed: map[string][]repo.Range{"packages/notifications/demo.ts": {{Start: 5, End: 5}}}, Outside: outside})
	if _, ok := find(o, "landing", "notifications"); ok {
		t.Errorf("a file marked as a test still lights a line: %+v", o.Lits)
	}
}

func TestCalleeAndPackageLines(t *testing.T) {
	o := run(map[string][]repo.Range{"packages/notifications/verify.ts": {{Start: 8, End: 12}}})
	if _, ok := find(o, "storefront", "notifications"); !ok {
		t.Errorf("caller missing: %+v", o.Lits)
	}
	if _, ok := find(o, "notifications", "resend"); !ok {
		t.Errorf("package line missing: %+v", o.Lits)
	}
	if len(o.Untraced) != 1 || o.Untraced[0].Symbol != "mystery" {
		t.Errorf("untraced: %+v", o.Untraced)
	}
}

// A changed line that is not on a call lights the callers of the function, but none of
// the things the function uses: the changed code does not cross those lines.
func TestChangeAwayFromCallsLightsNoCallee(t *testing.T) {
	o := run(map[string][]repo.Range{"packages/notifications/verify.ts": {{Start: 12, End: 12}}})
	if _, ok := find(o, "storefront", "notifications"); !ok {
		t.Errorf("caller missing: %+v", o.Lits)
	}
	if _, ok := find(o, "notifications", "resend"); ok {
		t.Errorf("package line lit by a change away from the call: %+v", o.Lits)
	}
	if len(o.Untraced) != 0 {
		t.Errorf("untraced: %+v", o.Untraced)
	}
}

// A changed argument on a later line of a multi-line call is on that call.
func TestChangedArgumentOfMultiLineCall(t *testing.T) {
	fx := fixture()
	f, _ := fx.File("packages/notifications/verify.ts")
	f.Calls[1].EndLine = 11
	o := Run(Input{Index: fx, Changed: map[string][]repo.Range{"packages/notifications/verify.ts": {{Start: 11, End: 11}}}, Outside: outside})
	if _, ok := find(o, "notifications", "resend"); !ok {
		t.Errorf("multi-line call not lit: %+v", o.Lits)
	}
}

func TestCallerSideChangeLightsCalleeEdge(t *testing.T) {
	o := run(map[string][]repo.Range{"apps/storefront/route.ts": {{Start: 10, End: 10}}})
	i, ok := find(o, "storefront", "notifications")
	if !ok || o.Lits[i].Why[0].Kind != "callee" {
		t.Errorf("%+v", o.Lits)
	}
	if _, ok := find(o, "landing", "notifications"); ok {
		t.Error("landing lit wrongly")
	}
}

func TestImportLineChange(t *testing.T) {
	o := run(map[string][]repo.Range{"apps/storefront/route.ts": {{Start: 1, End: 1}}})
	if len(o.Lits) != 1 || o.Lits[0].From != "storefront" || o.Lits[0].Why[0].Kind != "import" || o.Unattributed != 0 {
		t.Errorf("%+v unattributed=%d", o.Lits, o.Unattributed)
	}
}

func TestTestFilesAndUnownedAreSkipped(t *testing.T) {
	o := run(map[string][]repo.Range{"apps/storefront/route.test.ts": {{Start: 5, End: 5}}, "docs/x.ts": {{Start: 1, End: 1}}})
	if len(o.Lits) != 0 || o.Unattributed != 0 {
		t.Errorf("%+v", o)
	}
}

func TestLooseLinesAreUnattributed(t *testing.T) {
	o := run(map[string][]repo.Range{"apps/storefront/route.ts": {{Start: 25, End: 26}}})
	if o.Unattributed != 1 || len(o.Lits) != 0 || len(o.Loose) != 1 || o.Loose[0].Start != 25 || o.Loose[0].End != 26 {
		t.Errorf("%+v", o)
	}
}

func TestMultiLineImportCoversMiddleLine(t *testing.T) {
	// lines 1-3 are one import (same station, so nothing lights), but the
	// lines are not loose code either
	o := run(map[string][]repo.Range{"packages/notifications/verify.ts": {{Start: 2, End: 2}}})
	if len(o.Lits) != 0 || o.Unattributed != 0 {
		t.Errorf("%+v unattributed=%d", o.Lits, o.Unattributed)
	}
}

func TestTrivialLines(t *testing.T) {
	src := "'use client'\n\nimport a from 'a'\n// note\n/* one */\n/*\n * two\n */\nconst x = 1 // tail\n/* c */ const y = 2\n"
	got := TrivialLines("a.ts", []byte(src))
	want := map[int]bool{1: true, 2: true, 4: true, 5: true, 6: true, 7: true, 8: true}
	for _, k := range []int{3, 9, 10} {
		if got[k] {
			t.Errorf("line %d has code: %v", k, got)
		}
	}
	for k := range want {
		if !got[k] {
			t.Errorf("line %d should be trivial: %v", k, got)
		}
	}
}

func TestTrivialChangedLinesAreNotLoose(t *testing.T) {
	o := Run(Input{Index: fixture(), Outside: outside,
		Changed: map[string][]repo.Range{"apps/storefront/route.ts": {{Start: 25, End: 26}}},
		Trivial: func(file string, line int) bool { return true }})
	if o.Unattributed != 0 || len(o.Loose) != 0 {
		t.Errorf("%+v", o)
	}
}

func TestMultiLineReexportIsNotLoose(t *testing.T) {
	ix := symbols.NewIndex([]lang.File{{Path: "packages/notifications/index.ts",
		Exports: []lang.Export{{Name: "a", Original: "a", Module: "./demo", Line: 5, EndLine: 9}}},
		{Path: "packages/notifications/demo.ts"}}, symbols.Workspace{}, func(string) string { return "notifications" })
	o := Run(Input{Index: ix, Outside: outside, Changed: map[string][]repo.Range{"packages/notifications/index.ts": {{Start: 6, End: 8}}}})
	if o.Unattributed != 0 || len(o.Loose) != 0 {
		t.Errorf("%+v", o)
	}
}

func TestCoversNameTheTestsThatReferenceAChangedFunction(t *testing.T) {
	ix := symbols.NewIndex([]lang.File{
		{Path: "packages/notifications/demo.ts", Defs: []lang.Def{{Name: "sendDemo", Kind: "function", StartLine: 3, EndLine: 9}, {Name: "other", Kind: "function", StartLine: 11, EndLine: 14}}},
		{Path: "packages/notifications/demo.test.ts",
			Imports: []lang.Import{{Module: "./demo", Specs: spec("sendDemo")}},
			Calls:   []lang.Call{{Callee: "sendDemo", Name: "sendDemo", Root: "sendDemo", Line: 4, In: "t"}}},
	}, symbols.Workspace{}, func(string) string { return "notifications" })
	o := Run(Input{Index: ix, Outside: outside, Changed: map[string][]repo.Range{"packages/notifications/demo.ts": {{Start: 5, End: 5}, {Start: 12, End: 12}}}})
	if len(o.Covers) != 2 {
		t.Fatalf("%+v", o.Covers)
	}
	var send, other = o.Covers[1], o.Covers[0]
	if send.Def != "sendDemo" {
		send, other = other, send
	}
	if len(send.Tests) != 1 || send.Tests[0] != "packages/notifications/demo.test.ts" || len(other.Tests) != 0 {
		t.Errorf("%+v %+v", send, other)
	}
	// The page colours a function's lines, so a cover says where its function begins and ends.
	if send.Start != 3 || send.End != 9 || other.Start != 11 || other.End != 14 || send.Line != 5 {
		t.Errorf("extents: send %d-%d (first changed line %d), other %d-%d", send.Start, send.End, send.Line, other.Start, other.End)
	}
}

func TestHelperIsCoveredThroughItsCaller(t *testing.T) {
	ix := symbols.NewIndex([]lang.File{
		{Path: "packages/notifications/demo.ts",
			Defs: []lang.Def{
				{Name: "describe", Kind: "function", StartLine: 3, EndLine: 9},
				{Name: "sendDemo", Kind: "function", StartLine: 11, EndLine: 20},
				{Name: "lonely", Kind: "function", StartLine: 22, EndLine: 25}},
			Calls: []lang.Call{{Callee: "describe", Name: "describe", Root: "describe", Line: 14, In: "sendDemo"}}},
		{Path: "packages/notifications/demo.test.ts",
			Imports: []lang.Import{{Module: "./demo", Specs: spec("sendDemo")}},
			Calls:   []lang.Call{{Callee: "sendDemo", Name: "sendDemo", Root: "sendDemo", Line: 4, In: "t"}}},
	}, symbols.Workspace{}, func(string) string { return "notifications" })
	o := Run(Input{Index: ix, Outside: outside, Changed: map[string][]repo.Range{"packages/notifications/demo.ts": {{Start: 5, End: 5}, {Start: 23, End: 23}}}})
	got := map[string]match.Cover{}
	for _, c := range o.Covers {
		got[c.Def] = c
	}
	d := got["describe"]
	if len(d.Tests) != 1 || len(d.Via) != 1 || d.Via[0] != "sendDemo" {
		t.Errorf("helper: %+v", d)
	}
	if l := got["lonely"]; len(l.Tests) != 0 || len(l.Via) != 0 {
		t.Errorf("lonely: %+v", l)
	}
}
