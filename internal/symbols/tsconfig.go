package symbols

import (
	"encoding/json"
	"path"
	"sort"
	"strings"
)

// tsConfig is the part of a tsconfig.json that decides how imports resolve.
type tsConfig struct {
	dir      string              // folder of the tsconfig.json, repo-relative
	base     string              // folder paths resolve against
	patterns map[string][]string // "@/*" -> ["./*"]
	baseURL  string              // folder bare imports resolve against, "" when unset
}

// stripJSONC removes comments and trailing commas, which tsconfig files allow.
func stripJSONC(b []byte) []byte {
	var out []byte
	inStr := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			out = append(out, c)
			if c == '\\' && i+1 < len(b) {
				i++
				out = append(out, b[i])
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch {
		case c == '"':
			inStr = true
			out = append(out, c)
		case c == '/' && i+1 < len(b) && b[i+1] == '/':
			for i < len(b) && b[i] != '\n' {
				i++
			}
			out = append(out, '\n')
		case c == '/' && i+1 < len(b) && b[i+1] == '*':
			i += 2
			for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	// trailing commas: a comma followed only by whitespace and } or ]
	res := make([]byte, 0, len(out))
	for i := 0; i < len(out); i++ {
		if out[i] == ',' {
			j := i + 1
			for j < len(out) && (out[j] == ' ' || out[j] == '\t' || out[j] == '\n' || out[j] == '\r') {
				j++
			}
			if j < len(out) && (out[j] == '}' || out[j] == ']') {
				continue
			}
		}
		res = append(res, out[i])
	}
	return res
}

// loadTSConfig reads one tsconfig and the relative configs it extends.
func loadTSConfig(file string, read func(string) ([]byte, error), exists func(string) bool, depth int) (tsConfig, bool) {
	b, err := read(file)
	if err != nil || depth > 5 {
		return tsConfig{}, false
	}
	var raw struct {
		Extends         json.RawMessage `json:"extends"`
		CompilerOptions struct {
			BaseURL *string             `json:"baseUrl"`
			Paths   map[string][]string `json:"paths"`
		} `json:"compilerOptions"`
	}
	if json.Unmarshal(stripJSONC(b), &raw) != nil {
		return tsConfig{}, false
	}
	dir := path.Dir(file)
	if dir == "." {
		dir = ""
	}
	cfg := tsConfig{dir: dir}
	var parent string
	if json.Unmarshal(raw.Extends, &parent) == nil && strings.HasPrefix(parent, ".") {
		p := join(dir, parent)
		for _, cand := range []string{p, p + ".json"} {
			if exists(cand) {
				if pc, ok := loadTSConfig(cand, read, exists, depth+1); ok {
					cfg.patterns, cfg.base, cfg.baseURL = pc.patterns, pc.base, pc.baseURL
				}
				break
			}
		}
	}
	if raw.CompilerOptions.BaseURL != nil {
		cfg.baseURL = join(dir, *raw.CompilerOptions.BaseURL)
	}
	if raw.CompilerOptions.Paths != nil {
		cfg.patterns = raw.CompilerOptions.Paths
		cfg.base = dir
	}
	if cfg.baseURL != "" {
		cfg.base = cfg.baseURL
	}
	return cfg, true
}

// resolveAlias maps an import specifier seen in file `from` through the
// nearest tsconfig's paths. It returns the candidate base paths to try (no
// extension), and whether a pattern matched.
func (w Workspace) resolveAlias(from, spec string) (cands []string, matched bool) {
	cfg, ok := w.configFor(from)
	if !ok {
		return nil, false
	}
	// the longest matching pattern prefix wins, as in TypeScript
	var keys []string
	for k := range cfg.patterns {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		var cap string
		if i := strings.IndexByte(k, '*'); i >= 0 {
			pre, suf := k[:i], k[i+1:]
			if !strings.HasPrefix(spec, pre) || !strings.HasSuffix(spec, suf) || len(spec) < len(pre)+len(suf) {
				continue
			}
			cap = spec[len(pre) : len(spec)-len(suf)]
		} else if k != spec {
			continue
		}
		for _, t := range cfg.patterns[k] {
			cands = append(cands, join(cfg.base, strings.Replace(t, "*", cap, 1)))
		}
		return cands, true
	}
	if cfg.baseURL != "" {
		return []string{join(cfg.baseURL, spec)}, false
	}
	return nil, false
}

// configFor finds the tsconfig.json nearest to a file, walking up folders.
func (w Workspace) configFor(file string) (tsConfig, bool) {
	dir := path.Dir(file)
	for {
		d := dir
		if d == "." {
			d = ""
		}
		if c, ok := w.ts[d]; ok {
			return c, true
		}
		if d == "" {
			return tsConfig{}, false
		}
		dir = path.Dir(dir)
	}
}
