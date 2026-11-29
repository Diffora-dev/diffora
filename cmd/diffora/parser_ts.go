//go:build !notreesitter

package main

import (
	"github.com/Diffora-dev/diffora/internal/gosrc"
	"github.com/Diffora-dev/diffora/internal/javasrc"
	"github.com/Diffora-dev/diffora/internal/lang"
	"github.com/Diffora-dev/diffora/internal/pysrc"
	"github.com/Diffora-dev/diffora/internal/ts"
)

// newParser returns the readers for every supported language: TypeScript,
// Python, Java and Go (tree-sitter, needs cgo to build). Each file goes to the
// reader for its extension.
var newParser = func() lang.Parser {
	return lang.Multi{ts.New(), pysrc.New(), javasrc.New(), gosrc.New()}
}
