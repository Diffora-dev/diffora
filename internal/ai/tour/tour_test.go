package tour

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/ai/story"
	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func rep() match.Report {
	return match.Report{
		Stations: []match.Station{{ID: "a", Name: "A", Changes: []repo.Change{{Path: "a/x.go", Status: "M"}, {Path: "a/y.go", Status: "A"}}}},
		Covers:   []match.Cover{{File: "a/x.go", Def: "Run"}},
	}
}

func result() story.Result {
	return story.Result{
		Stories: []match.Story{{Title: `Quote "this"`, Why: "Line one.\nLine two.", Files: []string{"a/x.go", "a/y.go"}}},
		Review: &match.Review{
			Summary: "Does a thing: with a colon.", KeyChanges: []string{"One", "Two"}, By: "m-1",
			Decisions:      []match.Decision{{Question: "Retry?", Context: "c", At: "fn:a/x.go#Run", Path: "a/x.go", Name: "Run", Source: "s"}},
			Risks:          []match.Risk{{Title: "R", Text: "t", At: "a/x.go", Path: "a/x.go", Source: "s"}},
			Recommendation: &match.Recommendation{Verdict: "discuss", Reason: "r", Source: "s"},
		},
	}
}

func TestWriteThenReadRoundTrips(t *testing.T) {
	p := filepath.Join(t.TempDir(), "r", "abc.yaml")
	if err := Write(p, "abc", "main", result()); err != nil {
		t.Fatal(err)
	}
	l, err := Read(p, rep())
	if err != nil {
		t.Fatal(err)
	}
	if l.Head != "abc" {
		t.Errorf("head = %s", l.Head)
	}
	if b, _ := os.ReadFile(p); strings.Contains(string(b), "status") {
		t.Errorf("the file has no status line any more:\n%s", b)
	}
	st := l.Result.Stories
	if len(st) != 1 || st[0].Title != `Quote "this"` || st[0].Why != "Line one.\nLine two." || len(st[0].Files) != 2 {
		t.Errorf("stories = %+v", st)
	}
	rv := l.Result.Review
	if rv == nil || rv.Summary != "Does a thing: with a colon." || len(rv.KeyChanges) != 2 || rv.By != "m-1" {
		t.Fatalf("review = %+v", rv)
	}
	if len(rv.Decisions) != 1 || rv.Decisions[0].At != "fn:a/x.go#Run" || len(rv.Risks) != 1 || rv.Recommendation.Verdict != "discuss" {
		t.Errorf("review parts = %+v", rv)
	}
}

func TestEditedFileIsReadAndNeverOverwrittenByWrite(t *testing.T) {
	p := filepath.Join(t.TempDir(), "abc.yaml")
	if err := Write(p, "abc", "main", result()); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	edited := strings.Replace(string(b), `"Does a thing: with a colon."`, `"The author's own words."`, 1)
	if err := os.WriteFile(p, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(p, "abc", "main", result()); err == nil {
		t.Fatal("Write must not replace an existing file")
	}
	l, err := Read(p, rep())
	if err != nil || l.Result.Review.Summary != "The author's own words." {
		t.Fatalf("l = %+v err=%v", l, err)
	}
	// Save is for the author's edits made in the page: it replaces the file.
	res := result()
	res.Review.Summary = "Edited in the page."
	if err := Save(p, "abc", "main", res); err != nil {
		t.Fatal(err)
	}
	if l, err := Read(p, rep()); err != nil || l.Result.Review.Summary != "Edited in the page." {
		t.Fatalf("after Save: %+v err=%v", l, err)
	}
}

func TestGeneratedFileIsNotEdited(t *testing.T) {
	p := filepath.Join(t.TempDir(), "abc.yaml")
	if err := Write(p, "abc", "main", result()); err != nil {
		t.Fatal(err)
	}
	if l, err := Read(p, rep()); err != nil || l.Edited {
		t.Fatalf("fresh file: edited=%v err=%v", l.Edited, err)
	}
	b, _ := os.ReadFile(p)
	os.WriteFile(p, []byte(strings.ReplaceAll(string(b), "\n", "\r\n")), 0o644)
	if l, err := Read(p, rep()); err != nil || l.Edited {
		t.Fatalf("CRLF checkout: edited=%v err=%v", l.Edited, err)
	}
}

func TestChangedFileIsEdited(t *testing.T) {
	cases := []struct{ name, old, new string }{
		{"verdict", `verdict: "discuss"`, `verdict: "approve"`},
		{"written_by", `written_by: "m-1"`, `written_by: "someone"`},
		{"other field", `reason: "r"`, `reason: "fine"`},
		{"hash replaced", "hash: \"", "hash: \"0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "abc.yaml")
			if err := Write(p, "abc", "main", result()); err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(p)
			if !strings.Contains(string(b), c.old) {
				t.Fatalf("no %q in\n%s", c.old, b)
			}
			os.WriteFile(p, []byte(strings.Replace(string(b), c.old, c.new, 1)), 0o644)
			if l, err := Read(p, rep()); err != nil || !l.Edited {
				t.Fatalf("edited=%v err=%v", l.Edited, err)
			}
		})
	}
	t.Run("hash line deleted", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "abc.yaml")
		if err := Write(p, "abc", "main", result()); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(p)
		s := string(b)
		i := strings.Index(s, "\nhash: ")
		if i < 0 {
			t.Fatalf("no hash line in\n%s", s)
		}
		os.WriteFile(p, []byte(s[:i+1]), 0o644)
		if l, err := Read(p, rep()); err != nil || !l.Edited {
			t.Fatalf("edited=%v err=%v", l.Edited, err)
		}
	})
	t.Run("saved from the page", func(t *testing.T) {
		p := filepath.Join(t.TempDir(), "abc.yaml")
		if err := Save(p, "abc", "main", result()); err != nil {
			t.Fatal(err)
		}
		if l, err := Read(p, rep()); err != nil || !l.Edited {
			t.Fatalf("edited=%v err=%v", l.Edited, err)
		}
	})
}

func TestReadDropsWhatTheChangeDoesNotHave(t *testing.T) {
	p := filepath.Join(t.TempDir(), "abc.yaml")
	os.WriteFile(p, []byte("status: approved\nstops:\n  - title: T\n    why: w\n    files:\n      - a/x.go\n      - gone.go\nrisks:\n  - title: R\n    text: t\n    at: gone.go\n"), 0o644)
	l, err := Read(p, rep())
	if err != nil {
		t.Fatal(err)
	}
	if l.Result.Review != nil && len(l.Result.Review.Risks) != 0 {
		t.Errorf("risk on a file the PR did not change should go: %+v", l.Result.Review)
	}
	got := l.Result.Stories
	if len(got) != 2 || len(got[0].Files) != 1 || got[0].Files[0] != "a/x.go" || got[1].Title != "Everything else" || got[1].Files[0] != "a/y.go" {
		t.Errorf("stories = %+v (gone.go dropped, a/y.go in Everything else)", got)
	}
}

func TestReadRejectsBrokenFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "abc.yaml")
	os.WriteFile(p, []byte("status: approved\nstops: []\n"), 0o644)
	if _, err := Read(p, rep()); err == nil {
		t.Error("a file with no stops should fail")
	}
}
