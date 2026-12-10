// Package config reads .diffora/config.yaml, the per-repo settings file.
//
//	logging:
//	  enabled: true          # default true
//	  dir: .diffora/logs     # default; relative paths are relative to the repo
//	                         # root, "~/" means the home folder
//	metrics:
//	  enabled: true          # default true; local only, see package metrics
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

	MetricsEnabled   bool // local fix-time records; default true
	TelemetryEnabled bool // opt-in; default false

	ReviewBackend string // who reviews the init draft: auto, codex, same or none
	ReviewModel   string // reviewer model; "" means the reviewer's default
}

// Default returns the settings used when there is no config file.
func Default() Config {
	return Config{LogEnabled: true, LogDir: DefaultLogDir, MetricsEnabled: true, ReviewBackend: "auto"}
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
			if err := loadEnabled(p, &c.TelemetryEnabled); err != nil {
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
		if p.Key == "review" {
			if err := loadReview(p, &c); err != nil {
				return Default(), err
			}
			continue
		}
		if p.Key != "logging" {
			return Default(), fmt.Errorf("%s: line %d: unknown key %q (known: logging, metrics, review, telemetry)", File, p.Line, p.Key)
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
				switch strings.ToLower(q.Val.Value) {
				case "true":
					c.LogEnabled = true
				case "false":
					c.LogEnabled = false
				default:
					return Default(), fmt.Errorf("%s: line %d: enabled must be true or false, got %q", File, q.Line, q.Val.Value)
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
		if q.Val.Kind != yamlsubset.Scalar {
			return fmt.Errorf("%s: line %d: enabled must be true or false", File, q.Line)
		}
		switch strings.ToLower(q.Val.Value) {
		case "true":
			*dst = true
		case "false":
			*dst = false
		default:
			return fmt.Errorf("%s: line %d: enabled must be true or false, got %q", File, q.Line, q.Val.Value)
		}
	}
	return nil
}

// loadReview reads the review section: backend and model.
func loadReview(p yamlsubset.Pair, c *Config) error {
	if p.Val.Kind != yamlsubset.Map {
		return fmt.Errorf("%s: line %d: review must contain backend and/or model", File, p.Line)
	}
	for _, q := range p.Val.Pairs {
		if q.Val.Kind != yamlsubset.Scalar {
			return fmt.Errorf("%s: line %d: %s must be a single value", File, q.Line, q.Key)
		}
		switch q.Key {
		case "backend":
			switch v := strings.ToLower(q.Val.Value); v {
			case "auto", "codex", "same", "none":
				c.ReviewBackend = v
			default:
				return fmt.Errorf("%s: line %d: backend must be auto, codex, same or none, got %q", File, q.Line, q.Val.Value)
			}
		case "model":
			c.ReviewModel = q.Val.Value
		default:
			return fmt.Errorf("%s: line %d: unknown key %q under review (known: backend, model)", File, q.Line, q.Key)
		}
	}
	return nil
}
