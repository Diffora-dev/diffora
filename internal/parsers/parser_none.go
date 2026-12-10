//go:build notreesitter

package parsers

import "github.com/Diffora-dev/diffora/internal/parsers/lang"

// New is nil when diffora is built with -tags notreesitter, which leaves
// out the C dependency. `diffora scan` then says it is unavailable.
var New func() lang.Parser
