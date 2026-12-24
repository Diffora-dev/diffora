package scan

import (
	"slices"
	"strings"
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

func matched(sts []stations.Station, file string, specs ...string) (to map[string]string, guessed map[string]bool, left []string) {
	to, guessed = map[string]string{}, map[string]bool{}
	var in []symbols.Use
	for _, s := range specs {
		u := imp("app", file, s)
		in = append(in, u)
		out, _ := matchOutside(sts, []symbols.Use{u})
		var ids []string
		for _, o := range out {
			ids = append(ids, o.To)
			guessed[s] = o.Guessed
		}
		to[s] = strings.Join(ids, ",")
	}
	_, un := matchOutside(sts, in)
	for _, u := range un {
		left = append(left, u.Name)
	}
	slices.Sort(left)
	return to, guessed, left
}

func outsideStations(ids ...string) []stations.Station {
	var out []stations.Station
	for _, id := range ids {
		out = append(out, stations.Station{ID: id, Outside: true})
	}
	return out
}

func wantStations(t *testing.T, got, want map[string]string) {
	t.Helper()
	for spec, id := range want {
		if got[spec] != id {
			t.Errorf("%s matched %q, want %q", spec, got[spec], id)
		}
	}
}

func TestOutsideMatchingByLanguage(t *testing.T) {
	t.Run("outside stations match Go imports", func(t *testing.T) {
		sts := outsideStations("stripe", "github", "sqs")
		want := map[string]string{
			"github.com/stripe/stripe-go/v76":          "stripe",
			"github.com/google/go-github/v60/github":   "github",
			"github.com/aws/aws-sdk-go-v2/service/sqs": "sqs",
			"github.com/spf13/cobra":                   "",
		}
		var specs []string
		for s := range want {
			specs = append(specs, s)
		}
		to, _, _ := matched(sts, "a.go", specs...)
		wantStations(t, to, want)
		for spec, id := range want {
			if got := strings.Join(OutsideFor(sts, "a.go", spec), ","); got != id {
				t.Errorf("OutsideFor(%s) = %q, want %q", spec, got, id)
			}
		}
	})

	t.Run("unclaimed Go packages", func(t *testing.T) {
		sts := []stations.Station{{ID: "postgres", Outside: true, Packages: []string{"database/sql"}}}
		to, _, left := matched(sts, "a.go", "github.com/spf13/cobra", "github.com/stripe/stripe-go/v76",
			"github.com/stripe/stripe-go/v76/charge", "k8s.io/klog/v2", "fmt", "net/http", "database/sql")
		wantStations(t, to, map[string]string{"database/sql": "postgres", "net/http": ""})
		if want := []string{"github.com/spf13/cobra", "github.com/stripe/stripe-go", "k8s.io/klog"}; !slices.Equal(left, want) {
			t.Errorf("unclaimed = %q, want %q", left, want)
		}
	})

	t.Run("outside stations match Python imports", func(t *testing.T) {
		sts := append(outsideStations("stripe"), stations.Station{ID: "aws", Outside: true, Packages: []string{"boto3"}})
		to, guessed, left := matched(sts, "a.py", "stripe.error", "boto3.session", "requests.adapters")
		wantStations(t, to, map[string]string{"stripe.error": "stripe", "boto3.session": "aws", "requests.adapters": ""})
		if guessed["boto3.session"] {
			t.Error("a listed package is not a guess")
		}
		if want := []string{"requests"}; !slices.Equal(left, want) {
			t.Errorf("unclaimed = %q, want %q", left, want)
		}
	})

	t.Run("outside stations match Java imports", func(t *testing.T) {
		to, _, left := matched(outsideStations("stripe", "sqs"), "A.java", "com.stripe.model.Charge",
			"software.amazon.awssdk.services.sqs.SqsClient", "com.google.gson.Gson", "java.util.List", "javax.sql.DataSource")
		wantStations(t, to, map[string]string{"com.stripe.model.Charge": "stripe", "software.amazon.awssdk.services.sqs.SqsClient": "sqs"})
		if want := []string{"com.google"}; !slices.Equal(left, want) {
			t.Errorf("unclaimed = %q, want %q", left, want)
		}
		listed := []stations.Station{{ID: "pay", Outside: true, Packages: []string{"com.stripe"}}}
		to, _, _ = matched(listed, "A.java", "com.stripe.Stripe")
		wantStations(t, to, map[string]string{"com.stripe.Stripe": "pay"})

		to, _, _ = matched(outsideStations("email"), "A.java", "jakarta.validation.constraints.Email")
		wantStations(t, to, map[string]string{"jakarta.validation.constraints.Email": ""})
	})
}
