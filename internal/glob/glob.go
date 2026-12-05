// Package glob matches repo-relative file paths against the glob syntax of the
// station file: "*" matches within one folder level and "**" matches any depth.
package glob

import (
	"errors"
	"fmt"
	"strings"
)

// Pattern is a compiled glob.
type Pattern struct {
	segs []string
}

// Compile checks a glob and prepares it for matching.
func Compile(p string) (*Pattern, error) {
	if p == "" {
		return nil, errors.New("glob is empty")
	}
	if strings.HasPrefix(p, "/") {
		return nil, errors.New("glob must not start with /")
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		if s == "" {
			if i == len(segs)-1 {
				return nil, errors.New("glob must not end with /; use " + p + "** to match a folder")
			}
			return nil, errors.New("glob has an empty path segment")
		}
		if strings.Contains(s, "**") && s != "**" {
			return nil, errors.New("** must be a whole path segment")
		}
		if s == "." || s == ".." {
			return nil, fmt.Errorf("glob has a %q path segment; write the path from the repo root without it", s)
		}
		// Only * and ** are wildcards; these look like wildcards but would match only themselves.
		// [ ] stay allowed: bracket folders like app/[id] are real paths.
		if i := strings.IndexAny(s, "?{}"); i >= 0 {
			return nil, fmt.Errorf("glob has %q, which is not supported; only * and ** are wildcards", s[i:i+1])
		}
	}
	return &Pattern{segs: segs}, nil
}

// Match reports whether a repo-relative path (forward slashes) matches.
// Matching is case-sensitive.
func (p *Pattern) Match(path string) bool {
	return matchSegs(p.segs, strings.Split(path, "/"))
}

func matchSegs(pat, parts []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for len(pat) > 1 && pat[1] == "**" {
				pat = pat[1:]
			}
			if len(pat) == 1 {
				// A trailing ** needs at least one more path segment.
				return len(parts) >= 1
			}
			for k := 0; k <= len(parts); k++ {
				if matchSegs(pat[1:], parts[k:]) {
					return true
				}
			}
			return false
		}
		if len(parts) == 0 || !segMatch(pat[0], parts[0]) {
			return false
		}
		pat, parts = pat[1:], parts[1:]
	}
	return len(parts) == 0
}

// segMatch matches one path segment, where "*" stands for any run of characters.
func segMatch(pattern, name string) bool {
	px, nx := 0, 0
	star, mark := -1, 0
	for nx < len(name) {
		switch {
		case px < len(pattern) && pattern[px] == '*':
			star, mark = px, nx
			px++
		case px < len(pattern) && pattern[px] == name[nx]:
			px++
			nx++
		case star >= 0:
			px = star + 1
			mark++
			nx = mark
		default:
			return false
		}
	}
	for px < len(pattern) && pattern[px] == '*' {
		px++
	}
	return px == len(pattern)
}
