package scan

import (
	"testing"

	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

func imp(station, file, spec string) symbols.Use {
	return symbols.Use{From: station, Sites: []symbols.Site{{File: file, Line: 1, Callee: spec}}}
}

func TestMatchOutside(t *testing.T) {
	sts := []stations.Station{
		{ID: "notifications"},
		{ID: "db", Outside: false},
		{ID: "postgres", Outside: true, Packages: []string{"pg", "drizzle-orm/node-postgres"}},
		{ID: "sqs", Outside: true},
		{ID: "resend", Outside: true},
		{ID: "observability", Packages: []string{"winston", "newrelic"}},
	}
	in := []symbols.Use{
		imp("db", "db/a.ts", "pg"),
		imp("db", "db/b.ts", "drizzle-orm/node-postgres"),
		imp("db", "db/c.ts", "drizzle-orm"),
		imp("queue", "queue/q.ts", "@aws-sdk/client-sqs"),
		imp("queue", "queue/r.ts", "node:fs"),
		imp("queue", "queue/s.ts", "path"),
		imp("notifications", "n/a.ts", "resend"),
		imp("notifications", "n/b.ts", "react"),
		imp("notifications", "n/c.ts", "react/jsx-runtime"),
		imp("notifications", "n/d.ts", "pg-boss"),
		imp("notifications", "n/e.ts", "winston"),
		imp("notifications", "n/f.ts", "newrelic/api"),
	}
	out, left := matchOutside(sts, in)
	got := map[string]OutsideUse{}
	for _, o := range out {
		got[o.From+">"+o.To] = o
	}
	if o, ok := got["db>postgres"]; !ok || len(o.Sites) != 2 || o.Guessed {
		t.Errorf("db>postgres: %+v", o)
	}
	if o, ok := got["queue>sqs"]; !ok || !o.Guessed {
		t.Errorf("queue>sqs: %+v", o)
	}
	if o, ok := got["notifications>resend"]; !ok || !o.Guessed {
		t.Errorf("notifications>resend: %+v", o)
	}
	if len(out) != 3 {
		t.Errorf("out = %+v", out)
	}
	names := map[string]int{}
	for _, l := range left {
		names[l.Name] = l.Files
	}
	// drizzle-orm (the bare package) and pg-boss are not claimed; react twice counts as one package with 2 files.
	if names["react"] != 2 || names["drizzle-orm"] != 0 && names["drizzle-orm"] != 1 || names["pg-boss"] != 1 {
		t.Errorf("unclaimed = %+v", left)
	}
	if _, bad := names["fs"]; bad {
		t.Error("node built-ins must not be listed")
	}
	if _, bad := names["winston"]; bad {
		t.Error("a library an inside station lists is claimed")
	}
	if _, bad := names["newrelic"]; bad {
		t.Error("subpath of a claimed library is claimed")
	}
	if _, bad := names["pg"]; bad {
		t.Error("claimed packages must not be listed")
	}
}
