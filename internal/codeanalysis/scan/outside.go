package scan

import (
	"sort"
	"strings"

	"github.com/Diffora-dev/diffora/internal/parsers/symbols"
	"github.com/Diffora-dev/diffora/internal/stationfile/stations"
)

// OutsideUse is the imports of one outside station's npm packages from one
// station of the repo.
type OutsideUse struct {
	From, To string
	Sites    []symbols.Site // Callee holds the import specifier
	Guessed  bool           // matched by name, not by a packages list
}

// PackageCount is an outside package that no outside station claims.
type PackageCount struct {
	Name  string
	Files int
	First symbols.Site
}

var nodeBuiltins = map[string]bool{
	"fs": true, "path": true, "os": true, "crypto": true, "http": true, "https": true, "url": true,
	"util": true, "stream": true, "events": true, "child_process": true, "buffer": true, "zlib": true,
	"net": true, "tls": true, "dns": true, "readline": true, "assert": true, "module": true,
	"process": true, "timers": true, "worker_threads": true, "perf_hooks": true, "querystring": true,
	"string_decoder": true, "http2": true, "cluster": true, "vm": true, "v8": true, "tty": true,
}

// packageRoot returns "@scope/name" or "name" for an import specifier, and ""
// for node built-ins.
func packageRoot(spec string) string {
	if strings.HasPrefix(spec, "node:") {
		return ""
	}
	parts := strings.Split(spec, "/")
	root := parts[0]
	if strings.HasPrefix(root, "@") && len(parts) > 1 {
		root += "/" + parts[1]
	}
	if nodeBuiltins[root] {
		return ""
	}
	return root
}

// matchOutside works out which imports of outside packages belong to which
// outside station. A station's packages list is exact: a specifier matches an
// entry when it equals it or sits under it ("pg" matches "pg/lib/x"). A
// station with no list is matched by name: its id must appear as a whole word
// in the package name ("sqs" in "@aws-sdk/client-sqs").
func matchOutside(sts []stations.Station, imports []symbols.Use) ([]OutsideUse, []PackageCount) {
	var outside []stations.Station
	claimed := map[string]bool{}
	var libs []string // packages a station with files lists as its own libraries
	for _, s := range sts {
		if s.Outside {
			outside = append(outside, s)
		} else {
			libs = append(libs, s.Packages...)
		}
	}
	type key struct{ from, to string }
	byPair := map[key]*OutsideUse{}
	var order []key
	unclaimed := map[string]*PackageCount{}
	unFiles := map[string]map[string]bool{}

	for _, u := range imports {
		for _, site := range u.Sites {
			root := packageRoot(site.Callee)
			if root == "" {
				continue
			}
			hit := false
			for _, o := range outside {
				guessed, ok := matches(o, site.Callee, root)
				if !ok {
					continue
				}
				hit = true
				k := key{u.From, o.ID}
				e := byPair[k]
				if e == nil {
					e = &OutsideUse{From: u.From, To: o.ID, Guessed: guessed}
					byPair[k] = e
					order = append(order, k)
				}
				e.Sites = append(e.Sites, site)
			}
			if !hit {
				for _, l := range libs {
					if site.Callee == l || strings.HasPrefix(site.Callee, l+"/") {
						hit = true
					}
				}
			}
			if hit {
				claimed[root] = true
				continue
			}
			c := unclaimed[root]
			if c == nil {
				c = &PackageCount{Name: root, First: site}
				unclaimed[root] = c
				unFiles[root] = map[string]bool{}
			}
			unFiles[root][site.File] = true
		}
	}
	var out []OutsideUse
	for _, k := range order {
		out = append(out, *byPair[k])
	}
	var left []PackageCount
	for name, c := range unclaimed {
		if claimed[name] {
			continue
		}
		c.Files = len(unFiles[name])
		left = append(left, *c)
	}
	sort.Slice(left, func(i, j int) bool {
		if left[i].Files != left[j].Files {
			return left[i].Files > left[j].Files
		}
		return left[i].Name < left[j].Name
	})
	return out, left
}

func matches(o stations.Station, spec, root string) (guessed, ok bool) {
	if len(o.Packages) > 0 {
		for _, p := range o.Packages {
			if spec == p || strings.HasPrefix(spec, p+"/") {
				return false, true
			}
		}
		return false, false
	}
	words := strings.FieldsFunc(strings.ToLower(root), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	joined := "-" + strings.Join(words, "-") + "-"
	return true, strings.Contains(joined, "-"+o.ID+"-")
}

// OutsideFor returns the ids of the outside stations a module specifier
// belongs to, by the same rules matchOutside uses.
func OutsideFor(sts []stations.Station, spec string) []string {
	root := packageRoot(spec)
	if root == "" {
		return nil
	}
	var ids []string
	for _, o := range sts {
		if !o.Outside {
			continue
		}
		if _, ok := matches(o, spec, root); ok {
			ids = append(ids, o.ID)
		}
	}
	return ids
}
