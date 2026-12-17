package trace

import (
	"bytes"
	"strings"

	"github.com/Diffora-dev/diffora/internal/parsers"
)

// TrivialLines returns the 1-based lines of a source file that carry no code:
// blank lines, comments and directives such as 'use client'. A changed line
// like that cannot cross a line of the map, so it is not worth reporting.
func TrivialLines(path string, src []byte) map[int]bool {
	if parsers.New != nil {
		if fi, err := parsers.New().Parse(path, src); err == nil && fi.Trivial != nil {
			return fi.Trivial
		}
	}
	out := map[int]bool{}
	inBlock := false
	for i, raw := range bytes.Split(src, []byte("\n")) {
		t := strings.TrimSpace(string(raw))
		n := i + 1
		switch {
		case inBlock:
			out[n] = true
			if strings.Contains(t, "*/") {
				inBlock = false
				// code after the comment on the same line makes it real
				if strings.TrimSpace(t[strings.Index(t, "*/")+2:]) != "" {
					delete(out, n)
				}
			}
		case t == "" || strings.HasPrefix(t, "//"):
			out[n] = true
		case strings.HasPrefix(t, "/*"):
			out[n] = true
			if !strings.Contains(t, "*/") {
				inBlock = true
			} else if strings.TrimSpace(t[strings.Index(t, "*/")+2:]) != "" {
				delete(out, n)
			}
		case isDirective(t):
			out[n] = true
		}
	}
	return out
}

func isDirective(t string) bool {
	t = strings.TrimSuffix(t, ";")
	switch t {
	case `'use client'`, `"use client"`, `'use server'`, `"use server"`, `'use strict'`, `"use strict"`:
		return true
	}
	return false
}
