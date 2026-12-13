package metrics

import (
	"strings"
	"testing"
	"time"

	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

const draft = `stations:
  - {id: api,    name: API,    group: Apps, files: ["src/api/**"]}
  - {id: db,     name: DB,     group: Core, files: ["src/db/**"]}
  - {id: stripe, name: Stripe, group: External}
edges:
  - {from: api, to: db, label: reads}
  - {from: api, to: stripe, label: charges}
hide: ["docs/**"]
`

func TestRecordAndLast(t *testing.T) {
	dir := t.TempDir()
	if _, _, err := Last(dir); err != ErrNoDraft {
		t.Fatalf("want ErrNoDraft, got %v", err)
	}
	e1 := InitEvent{At: time.Unix(100, 0).UTC(), Backend: "claude", Stations: 3}
	e2 := InitEvent{At: time.Unix(200, 0).UTC(), Backend: "api", Stations: 4}
	if err := Record(dir, e1, "one\n"); err != nil {
		t.Fatal(err)
	}
	if err := Record(dir, e2, draft); err != nil {
		t.Fatal(err)
	}
	got, y, err := Last(dir)
	if err != nil || got.Backend != "api" || got.Stations != 4 || y != draft {
		t.Errorf("Last = %+v %q %v", got, y, err)
	}
}

func TestDiffUnchanged(t *testing.T) {
	r := stations.Check(draft, nil)
	if e := Diff(r, r); e.Total != 0 {
		t.Errorf("%+v", e)
	}
}

func TestDiffEdits(t *testing.T) {
	cur := `stations:
  - {id: api,    name: Public API, group: Apps,     files: ["src/api/**", "src/web/**"]}
  - {id: db,     name: DB,         group: Platform, files: ["src/db/**"]}
  - {id: queue,  name: Queue,      group: Platform, files: ["src/queue/**"]}
edges:
  - {from: api, to: db, label: reads rows}
  - {from: api, to: queue, label: enqueues}
hide: ["docs/**", "vendor/**"]
`
	e := Diff(stations.Check(draft, nil), stations.Check(cur, nil))
	check := func(name string, got []string, want string) {
		if strings.Join(got, ",") != want {
			t.Errorf("%s = %v, want %s", name, got, want)
		}
	}
	check("added", e.StationsAdded, "queue")
	check("removed", e.StationsRemoved, "stripe")
	check("renamed", e.Renamed, "api")
	check("group", e.GroupChanged, "db")
	check("files", e.FilesChanged, "api")
	check("edges added", e.EdgesAdded, "api->queue")
	check("edges removed", e.EdgesRemoved, "api->stripe")
	check("relabeled", e.EdgesRelabeled, "api->db")
	if !e.HideChanged || e.Total != 9 {
		t.Errorf("hide=%v total=%d", e.HideChanged, e.Total)
	}
}

func TestBuildTiming(t *testing.T) {
	ev := InitEvent{At: time.Unix(1000, 0), DurationMs: 30000}
	// Untouched file: no review time, not changed.
	st := Build(ev, draft, draft, time.Unix(5000, 0))
	if st.Changed || st.ReviewSecs != 0 {
		t.Errorf("%+v", st)
	}
	// Comment-only change: changed but zero map edits.
	st = Build(ev, draft, "# note\n"+draft, time.Unix(1030+600, 0))
	if !st.Changed || st.Edits.Total != 0 || st.ReviewSecs != 600 {
		t.Errorf("%+v", st)
	}
	if !strings.Contains(st.Text(), "comments or spacing only") {
		t.Errorf("text: %s", st.Text())
	}
	// Saved before init finished (clock skew): no negative time.
	st = Build(ev, draft, draft+"# x\n", time.Unix(1010, 0))
	if st.ReviewSecs != 0 {
		t.Errorf("%+v", st)
	}
}
