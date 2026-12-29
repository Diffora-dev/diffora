# Contributing to Diffora

Thanks for helping. Bug reports, docs fixes and code are all welcome.

**Looking for a place to start? Write a language parser.** Parsers are the
easiest part of Diffora to contribute to from outside: each one is a small,
self-contained package with a clear interface, there are four working ones to
copy, and you need to know the language more than you need to know Diffora. See
[Adding a language parser](#adding-a-language-parser) and the
[good first issues](https://github.com/Diffora-dev/diffora/contribute).
Agent-assisted pull requests are welcome too: see
[Contributing with AI agents](#contributing-with-ai-agents).

By taking part you agree to the [Code of Conduct](CODE_OF_CONDUCT.md). Report
security problems privately, as [SECURITY.md](SECURITY.md) describes, never in a
public issue or pull request.

## Building

You need:

- Go 1.22 or newer.
- A C compiler, because the parsers use tree-sitter through cgo: Xcode command
  line tools on macOS (`xcode-select --install`), `build-essential` on
  Debian/Ubuntu.
- git.
- For `view` and `serve`: the [GitHub CLI](https://cli.github.com), logged in.
- For `init` and the other LLM features: the `claude` CLI, `ANTHROPIC_API_KEY`
  or an OpenAI-compatible server. The tests need none of them.

```sh
go build -o diffora ./cmd/diffora
go test ./...
go vet ./...
```

cgo must be on (`CGO_ENABLED=1`, the default for native builds). If you see
undefined tree-sitter symbols, or cross-compile, check that first. To build
without a C compiler:

```sh
go build -tags notreesitter -o diffora ./cmd/diffora
```

That build has no parsers, so `scan` is unavailable. Keep it compiling: any file
that imports tree-sitter starts with `//go:build !notreesitter`.

### The web page

The map page is TypeScript in `web/`. You only need Node (22.18 or newer) if you
change it.

```sh
cd web
npm install
npm run typecheck
npm test
node build.mjs      # or: npm run build
```

`build.mjs` bundles the page into `web/dist/template.html`, copies it to
`web/page/template.html` (the copy the Go binary embeds), and rebuilds the demo
pages in `web/dist/`. **Commit those generated files with your change**, so that
`go install` works without Node. Never edit them by hand.

Text from a repository or from GitHub must not reach the page as HTML. Use
`textContent`. Comment markdown goes through `render` in `web/src/markdown.ts`,
which rebuilds it from an allowlist; a change that widens the allowlist needs a
test and a reason.

There is no CI that runs the tests yet (the only workflow publishes releases), so
please run them before opening a pull request.

## Where code lives

Diffora's own station file splits the code into 12 stations. Most stations
own one folder. Put new code in the folder of the station it belongs to.

| Station | Folder | What it does |
| --- | --- | --- |
| Command line | `cmd/diffora` | The `diffora` command and its subcommands. |
| Local server | `internal/server` | `diffora serve` and `view -edit`: pages, comments, the PR cache and saved station file edits. |
| Review page | `web` | The map page: TypeScript in `web/src`, and the Go code that builds the page in `web/page`. |
| Documentation | `docs` | These docs, embedded by `docs.go` and rendered by `docs/mdhtml`. |
| Home page | `internal/home` | The page where you paste a pull request link. |
| Configuration | `internal/config` | Reads `.diffora/config.yaml`. |
| AI features | `internal/ai`, `internal/llm`, `internal/route` | Every prompt, the one way to call a model (`internal/llm`), drafting the station file, the review route, chat and draft metrics. |
| Station file checker | `internal/stationfile` | Reads and checks the station file, with its glob matching and YAML reader. |
| Pull request analysis | `internal/prcheck` | Places a PR's changed files on stations, traces the edges they cross, builds the file graph, reviews a PR against the station rules and suggests rules. |
| Code analysis | `internal/codeanalysis` | `scan` and `verify`: compares the station file with what the code does. |
| Code parsers | `internal/parsers` | One parser per language, and import resolution. |
| Git and GitHub access | `internal/gitaccess` | Every call to git and the `gh` tool, and pull request links. |

Diffora's supported interface is the command line and the station file
format. Go packages outside `internal/` (`web/page`, `docs` and `docs/mdhtml`)
are not a supported API and can change at any time.

The one third-party Go dependency is `go-tree-sitter`; everything else is the
standard library. Please open an issue before adding another.

## Adding a language parser

A parser turns one source file into a `lang.File`: its imports, exports,
definitions, calls and mentions of imported names. A resolver then maps each
import to a file in the repo. The types are in
[`internal/parsers/lang/lang.go`](internal/parsers/lang/lang.go).

```go
type Parser interface {
	Handles(path string) bool
	Parse(path string, src []byte) (File, error)
}
```

Diffora only traces calls that go through an import. It has no type checker, so
`repo.save(x)` on a local variable is out of scope for every language.

The grammars come from `github.com/smacker/go-tree-sitter`, which already
includes many languages, so you usually need no new dependency.

Steps, using a language `foo`:

1. **Parser.** Create `internal/parsers/foosrc/foosrc.go`, starting with
   `//go:build !notreesitter`. `internal/parsers/javasrc` and `internal/parsers/gosrc` are good
   models, and `internal/parsers/treeutil` has the shared helpers. Write at the top of
   the package how the language maps onto `lang.File`.
2. **Register it** in `New` in `internal/parsers/parser_ts.go`.
3. **Resolve imports.** Add a case for the extension in `ResolveModule`
   (`internal/parsers/symbols/symbols.go`), with the resolver and its lookup tables in
   `internal/parsers/symbols/langs.go`. Return `Internal` (a file in this repo),
   `Unresolved` (looks like this repo, but nothing matches) or `External`.
   Don't skip this: an extension with no case falls through to the TypeScript
   rules. If the language lets code use names without importing them, see
   `javaImplicit`, `lookupLang` and `addLangLocals`.
4. **Test files.** Teach `IsTest` (`internal/parsers/symbols/symbols.go`) the language's
   naming habits.
5. **Manifest files.** If resolving needs one (as Go needs `go.mod`), add it to
   the files `RunAt` reads in `internal/codeanalysis/scan/scan.go` and load it in
   `LoadWorkspace` (`internal/parsers/symbols/workspace.go`).
6. **Comments.** A changed line that carries no code is skipped. Have the parser fill
   `lang.File.Trivial` (`treeutil.Parse` does it for you) and check that
   `internal/parsers/treeutil/trivial.go` reads your grammar's comments correctly.
7. **Cache.** Bump `prCacheVersion` in `internal/prcheck/cache.go`, so saved results
   without your language are rebuilt.
8. **Tests.** Parser tests beside the parser (see
   `internal/parsers/javasrc/javasrc_test.go`), resolver tests in
   `internal/parsers/symbols/langs_test.go`, and an end-to-end case in
   `cmd/diffora/langs_test.go`.
9. **Docs.** Update the language table in `README.md` and
   `docs/cli-reference.md`, the language lists in `docs/overview.md` and
   `docs/agent-guide.md`, and the message in `cmd/diffora/scan.go` that names the
   supported languages.

A first pull request does not need to resolve every corner of a language. Say in
the pull request what it does not handle.

## Contributing with AI agents

AI agents and AI-assisted contributors are welcome. You don't need to have
written every line. You do own the pull request, and you must understand it well
enough to review it:

- the user-visible behaviour and why it is needed;
- the main control and data flow;
- where state and failure handling live;
- how it fits the station layout above without a second path beside an existing one;
- what the tests and manual checks actually prove.

Read the final diff and check its claims. Delete generated boilerplate and code
nobody needs. If you can't explain a behaviour, investigate it before sending
the agent's answer on unchecked.

If you use an agent:

- Start it at the repository root and point it at this file and
  [docs/agent-guide.md](docs/agent-guide.md).
- Keep the change to one user problem. Before adding a helper or a new path,
  find the existing code that owns the job and extend it. If your code replaces
  old code, delete the old code and its tests.
- Fix the whole class of failure, not only the example that exposed it.
- Never give an agent secrets or private source you may not share.
- Say in the pull request that an agent helped, and what you ran yourself.

Pull requests we can't reason about, or that read as unchecked agent output,
will be closed with a note on what to fix.

## Pull requests

- For anything large, open an issue first so we can agree on the approach.
  [ROADMAP.md](ROADMAP.md) lists ideas that are not built yet.
- Keep each pull request to one change, with tests.
- Run `gofmt`, then `scripts/verify.sh`. It runs every check CI runs (Go with
  and without tree-sitter, the web typecheck and tests, and the template copy
  check). `scripts/verify.sh go` or `scripts/verify.sh web` runs one group.
- Write the title for a user reading release notes: it is used there as is (see
  [CHANGELOG.md](CHANGELOG.md)).
- Contributions are accepted under the [Apache License 2.0](LICENSE), as section
  5 of the license describes.

## Releases (maintainers)

Pushing a `v*` tag builds a binary for each platform on its own runner, creates
a GitHub release with those binaries and generated notes, and updates the
Homebrew tap. Pull requests that change `packaging/`, the release workflow or the
Go dependencies run the same builds without publishing. Before tagging, move the `Unreleased` entries in
[CHANGELOG.md](CHANGELOG.md) under the new version.
