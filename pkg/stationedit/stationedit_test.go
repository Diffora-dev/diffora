package stationedit_test

import (
	"encoding/json"
	"testing"

	"github.com/Diffora-dev/diffora/pkg/stationedit"
	"github.com/Diffora-dev/diffora/pkg/stations"
)

const src = `stations:
  - {id: api, name: API, files: ["api/**"]}
  - {id: db,  name: DB,  files: ["db/**"]}

edges:
  - {from: api, to: db}
`

func TestScannerFlow(t *testing.T) {
	var ops stationedit.Ops
	if err := json.Unmarshal([]byte(`{"rename":[{"ID":"api","Name":"Gateway"}]}`), &ops); err != nil || ops.Empty() {
		t.Fatalf("ops = %+v, err = %v", ops, err)
	}
	text, err := stationedit.Apply(src, ops)
	if err != nil {
		t.Fatal(err)
	}
	var res stations.Result = stations.Check(text, []string{"api/main.go", "db/db.go"})
	for _, p := range res.Problems {
		if p.Level == stations.Error {
			t.Fatalf("edited file invalid: %s", p.Msg)
		}
	}
	if len(res.Stations) != 2 || res.Stations[0].Name != "Gateway" {
		t.Fatalf("stations = %+v", res.Stations)
	}
}
