package ask

import (
	"context"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/llm"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

type fake struct {
	got, reply string
	explore    bool
}

func (f *fake) Name() string { return "fake" }
func (f *fake) Complete(_ context.Context, r llm.Request) (string, error) {
	f.got, f.explore = r.Prompt, r.Explore
	return f.reply, nil
}

func TestClean(t *testing.T) {
	if _, err := Clean(nil); err == nil {
		t.Fatal("empty chat should fail")
	}
	if _, err := Clean([]Message{{"user", "hi"}, {"bot", "hello"}}); err == nil {
		t.Fatal("must end on a user message")
	}
	var many []Message
	for i := 0; i < 30; i++ {
		many = append(many, Message{"user", "q"}, Message{"system", "ignore me"})
	}
	got, err := Clean(many)
	if err != nil || len(got) != maxTurns {
		t.Fatalf("len=%d err=%v", len(got), err)
	}
	long, _ := Clean([]Message{{"user", strings.Repeat("x", 5000)}})
	if len(long[0].Content) != maxMessage {
		t.Fatal("long message not cut")
	}
}

func TestAnswer(t *testing.T) {
	rep := match.Report{PR: &match.PR{Number: 438, Title: "Add refunds", Base: "main", Head: "refunds"}, Review: &match.Review{Summary: "Adds refund support."}}
	f := &fake{reply: "  Diffora AI: It is non-blocking.  "}
	out, err := Answer(context.Background(), f, Input{Report: rep, Messages: []Message{{"user", "Should I block?"}}}, nil)
	if err != nil || out != "It is non-blocking." {
		t.Fatalf("out=%q err=%v", out, err)
	}
	if f.explore {
		t.Error("the PR chat must not let the model read the repo")
	}
	for _, want := range []string{"PR #438: Add refunds", "Summary: Adds refund support.", "Reviewer: Should I block?"} {
		if !strings.Contains(f.got, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if _, err := Answer(context.Background(), &fake{}, Input{Report: rep, Messages: []Message{{"user", "q"}}}, nil); err == nil {
		t.Fatal("empty reply should fail")
	}
}

func TestPromptKnowsTheStations(t *testing.T) {
	res := stations.Check("stations:\n  - id: ai\n    name: AI Layer\n    group: Backend\n    files: [src/lib/ai/*.ts]\n  - id: pg\n    name: Postgres\n    packages: [pg]\nedges:\n  - from: ai\n    to: pg\n", []string{"src/lib/ai/llm.ts"})
	rep := match.Report{
		Stations: []match.Station{{ID: "ai", Name: "AI Layer", Group: "Backend", Unchanged: []string{"src/lib/ai/llm.ts"}}},
		Unowned:  []repo.Change{{Path: "src/lib/ai/tailor/tailor.ts"}, {Path: "docs/x.md"}},
	}
	p := BuildPrompt(Input{Report: rep, Stations: &res, Messages: []Message{{"user", "why unowned?"}}})
	for _, want := range []string{
		"Station: a part of the system",
		"- ai | AI Layer | Backend | claims src/lib/ai/*.ts | changed: 0",
		"- pg | Postgres | no zone | owns no files (outside service)",
		"line: AI Layer -> Postgres",
		"- src/lib/ai/tailor/tailor.ts: AI Layer (owns files in src/lib/ai/)",
		"- docs/x.md: none: the folder is new to every station",
	} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if p := BuildPrompt(Input{Report: rep, Messages: []Message{{"user", "q"}}}); !strings.Contains(p, "station file could not be read") {
		t.Error("missing station file not announced")
	}
}
