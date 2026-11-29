//go:build notreesitter

package main

import "github.com/Diffora-dev/diffora/internal/lang"

// newParser is nil when diffora is built with -tags notreesitter, which leaves
// out the C dependency. `diffora scan` then says it is unavailable.
var newParser func() lang.Parser
