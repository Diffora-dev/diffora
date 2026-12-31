//go:build !notreesitter

package parsers

import (
	"github.com/Diffora-dev/diffora/internal/parsers/cssrc"
	"github.com/Diffora-dev/diffora/internal/parsers/gosrc"
	"github.com/Diffora-dev/diffora/internal/parsers/javasrc"
	"github.com/Diffora-dev/diffora/internal/parsers/lang"
	"github.com/Diffora-dev/diffora/internal/parsers/pysrc"
	"github.com/Diffora-dev/diffora/internal/parsers/ts"
)

// New returns the readers for every supported language: TypeScript,
// Python, Java, Go and C# (tree-sitter, needs cgo to build). Each file goes to the
// reader for its extension.
var New = func() lang.Parser {
	return lang.Multi{ts.New(), pysrc.New(), javasrc.New(), gosrc.New(), cssrc.New()}
}
