package page

import (
	"strings"
	"testing"

	"github.com/Diffora-dev/diffora/internal/gitaccess/repo"
	"github.com/Diffora-dev/diffora/internal/prcheck/match"
)

func TestTemplateHasOnePlaceholder(t *testing.T) {
	if n := strings.Count(template, placeholder); n != 1 {
		t.Fatalf("page template has %d data placeholders, want 1", n)
	}
}

func TestRenderEmbedsReport(t *testing.T) {
	rep := match.Report{
		Base: "origin/main", Head: "HEAD", Total: 1,
		Stations: []match.Station{{ID: "a", Name: "A", Group: "G", Changes: []repo.Change{{Path: "x</script><b>.go", Status: "M"}}}},
	}
	out, err := Render(rep)
	if err != nil {
		t.Fatal(err)
	}
	page := string(out)
	if strings.Contains(page, placeholder) {
		t.Error("placeholder left in page")
	}
	m := dataTag.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("data tag not found")
	}
	if strings.Contains(m[1], "</") {
		t.Error("data contains an unescaped </")
	}
	got, err := Read(out)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if got.Stations[0].Changes[0].Path != "x</script><b>.go" || got.Stations[0].Group != "G" {
		t.Errorf("round trip changed the report: %+v", got)
	}
}

func TestFillReplacesOnlyFirst(t *testing.T) {
	got := fill("a "+placeholder+" b "+placeholder, []byte(`{"$&":1}`))
	if strings.Count(got, placeholder) != 1 || !strings.Contains(got, `{"$&":1}`) {
		t.Errorf("got %q", got)
	}
}

func TestReadRefusesPageWithoutData(t *testing.T) {
	if _, err := Read([]byte("<html></html>")); err == nil {
		t.Error("page without data read as a report")
	}
}
