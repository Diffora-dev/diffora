// Package config reads .diffora/config.yaml, the per-repo settings file.
//
//	logging:
//	  enabled: true          # default true
//	  dir: .diffora/logs     # default; relative paths are relative to the repo
//	                         # root, "~/" means the home folder
//	metrics:
//	  enabled: true          # default true; local only, see package metrics
//	llm:
//	  backend: auto          # auto, claude, api or openai; -backend wins
//	  model: ""              # used with this backend unless a model is given
//	review:
//	  backend: auto          # auto (codex if ready), codex, same or none
//	  model: ""              # reviewer model; empty means the reviewer's default
//	telemetry:
//	  enabled: false         # default false; usage analytics are opt-in
//
// Telemetry never includes source code, file names or log contents. Nothing is
// sent yet; this key is reserved so the choice is recorded in the repo.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Diffora-dev/diffora/internal/stationfile/yamlsubset"
)

// File is the config path relative to the repo root.
const File = ".diffora/config.yaml"

// DefaultLogDir is where logs go when the config does not say otherwise.
const DefaultLogDir = ".diffora/logs"

// Config holds the settings. Zero values are not defaults; use Default.
type Config struct {
	LogEnabled bool
	LogDir     string // as written in the file or the default

	MetricsEnabled bool // local fix-time records; default true

	Backend string // how to reach an LLM: auto, claude, api or openai
	Model   string // model for Backend; "" means its default, or an error for openai, which has none

	ReviewBackend string // who reviews the init draft: auto, codex, same or none
	ReviewModel   string // reviewer model; "" means the reviewer's default
}

// Default returns the settings used when there is no config file.
func Default() Config {
	return Config{LogEnabled: true, LogDir: DefaultLogDir, MetricsEnabled: true, Backend: "auto", ReviewBackend: "auto"}
}

// Load reads the config of the repo at dir. A missing file gives the defaults.
// Unknown keys and bad values are errors, as in the station file.
func Load(dir string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(filepath.Join(dir, File))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	root, errs := yamlsubset.Parse(string(b))
	if len(errs) > 0 {
		return Default(), fmt.Errorf("%s: %v", File, errs[0])
	}
	if root == nil || (root.Kind == yamlsubset.Map && len(root.Pairs) == 0) {
		return c, nil
	}
	if root.Kind != yamlsubset.Map {
		return Default(), fmt.Errorf("%s: line %d: expected keys such as logging:", File, root.Line)
	}
	for _, p := range root.Pairs {
		if p.Key == "telemetry" {
			var reserved bool
			if err := loadEnabled(p, &reserved); err != nil {
				return Default(), err
			}
			continue
		}
		if p.Key == "metrics" {
			if err := loadEnabled(p, &c.MetricsEnabled); err != nil {
				return Default(), err
			}
			continue
		}
		if p.Key == "llm" {
			if err := loadAgent(p, &c.Backend, &c.Model, "auto", "claude", "api", "openai"); err != nil {
				return Default(), err
			}
			continue
		}
		if p.Key == "review" {
			if err := loadAgent(p, &c.ReviewBackend, &c.ReviewModel, "auto", "codex", "same", "none"); err != nil {
				return Default(), err
			}
			continue
		}
		if p.Key != "logging" {
			return Default(), fmt.Errorf("%s: line %d: unknown key %q (known: llm, logging, metrics, review, telemetry)", File, p.Line, p.Key)
		}
		if p.Val.Kind != yamlsubset.Map {
			return Default(), fmt.Errorf("%s: line %d: logging must contain enabled and/or dir", File, p.Line)
		}
		for _, q := range p.Val.Pairs {
			if q.Val.Kind != yamlsubset.Scalar {
				return Default(), fmt.Errorf("%s: line %d: %s must be a single value", File, q.Line, q.Key)
			}
			switch q.Key {
			case "enabled":
				if c.LogEnabled, err = enabledValue(q); err != nil {
					return Default(), err
				}
			case "dir":
				if strings.TrimSpace(q.Val.Value) == "" {
					return Default(), fmt.Errorf("%s: line %d: dir must not be empty", File, q.Line)
				}
				c.LogDir = q.Val.Value
			default:
				return Default(), fmt.Errorf("%s: line %d: unknown key %q under logging (known: enabled, dir)", File, q.Line, q.Key)
			}
		}
	}
	return c, nil
}

// ResolveLogDir turns the configured dir into a filesystem path.
func (c Config) ResolveLogDir(repoDir string) (string, error) {
	d := c.LogDir
	if d == "~" || strings.HasPrefix(d, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		d = filepath.Join(home, strings.TrimPrefix(d, "~"))
	}
	if filepath.IsAbs(d) {
		return d, nil
	}
	return filepath.Join(repoDir, d), nil
}

// loadEnabled reads a section whose only key is enabled: true|false.
func loadEnabled(p yamlsubset.Pair, dst *bool) error {
	if p.Val.Kind != yamlsubset.Map {
		return fmt.Errorf("%s: line %d: %s must contain enabled", File, p.Line, p.Key)
	}
	for _, q := range p.Val.Pairs {
		if q.Key != "enabled" {
			return fmt.Errorf("%s: line %d: unknown key %q under %s (known: enabled)", File, q.Line, q.Key, p.Key)
		}
		var err error
		if *dst, err = enabledValue(q); err != nil {
			return err
		}
	}
	return nil
}

func enabledValue(q yamlsubset.Pair) (bool, error) {
	if q.Val.Kind != yamlsubset.Scalar {
		return false, fmt.Errorf("%s: line %d: enabled must be true or false", File, q.Line)
	}
	switch strings.ToLower(q.Val.Value) {
	case "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s: line %d: enabled must be true or false, got %q", File, q.Line, q.Val.Value)
}

// loadAgent reads a section that picks an LLM: backend, one of known, and model.
func loadAgent(p yamlsubset.Pair, backend, model *string, known ...string) error {
	if p.Val.Kind != yamlsubset.Map {
		return fmt.Errorf("%s: line %d: %s must contain backend and/or model", File, p.Line, p.Key)
	}
	for _, q := range p.Val.Pairs {
		if q.Val.Kind != yamlsubset.Scalar {
			return fmt.Errorf("%s: line %d: %s must be a single value", File, q.Line, q.Key)
		}
		switch q.Key {
		case "backend":
			v := strings.ToLower(q.Val.Value)
			if !slices.Contains(known, v) {
				last := len(known) - 1
				return fmt.Errorf("%s: line %d: backend must be %s or %s, got %q", File, q.Line, strings.Join(known[:last], ", "), known[last], q.Val.Value)
			}
			*backend = v
		case "model":
			*model = q.Val.Value
		default:
			return fmt.Errorf("%s: line %d: unknown key %q under %s (known: backend, model)", File, q.Line, q.Key, p.Key)
		}
	}
	return nil
}
