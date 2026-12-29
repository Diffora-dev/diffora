# Development

How to build and test Diffora, and where things are in the repository.

## Build and test

```sh
go build -o diffora ./cmd/diffora
go test ./...
```

`scripts/verify.sh` runs every check CI runs; pass `go`, `web` or `template` to run one group.

Call tracing uses tree-sitter, which needs cgo, so building needs a C compiler. `go build -tags notreesitter ./cmd/diffora` builds without one; every command except `scan` still works.

The map page's source is in `web/`. After changing it, run `npm run build` there: it writes both `web/dist/template.html` and the copy the binary embeds, `web/page/template.html`.

## Code layout

Diffora's code is split into 12 stations, and most stations own one folder:

- `cmd/diffora` (Command line): the `diffora` command and its subcommands.
- `internal/server` (Local server): `diffora serve` and `view -edit`, comments, the PR cache and saved station file edits (`internal/server/stationedit`).
- `web` (Review page): the map page's TypeScript source in `web/src`, and `web/page`, the Go code that builds the page. `page.Capabilities` tells a page what the server behind it can do.
- `docs` (Documentation): this documentation as Markdown, plus `docs.go`, which embeds it and renders it with `docs/mdhtml`. `diffora serve` publishes it at `/docs`, with `/llms.txt` and `/llms-full.txt` for agents. A new file is published only once it is listed in `docs.go`.
- `internal/home` (Home page): the page where you paste a pull request link.
- `internal/config` (Configuration): reads `.diffora/config.yaml`.
- `internal/ai` (AI features): the prompts, chat, station drafting and draft metrics. The same station owns `internal/llm`, the one way to call a model, and `internal/route`, the review route and its review file.
- `internal/stationfile` (Station file checker): reads and checks the station file, with its glob matching and YAML reader.
- `internal/prcheck` (Pull request analysis): places a PR's changed files on stations, traces the edges they cross and builds the file graph. `internal/prcheck/review` reviews a PR against the station rules and suggests rules.
- `internal/codeanalysis` (Code analysis): `scan` and `verify`.
- `internal/parsers` (Code parsers): one parser per language, and import resolution.
- `internal/gitaccess` (Git and GitHub access): every call to git and the `gh` tool, and pull request links.

Diffora's supported interface is the command line and the station file format. Go packages outside `internal/` (`web/page`, `docs` and `docs/mdhtml`) are not a supported API and can change at any time.

`site/` holds the demo pages published to GitHub Pages, together with `web/dist/demo-*.html`. No station owns it.

## Notes

- The one third-party dependency is [go-tree-sitter](https://github.com/smacker/go-tree-sitter). The station file is read by a small strict YAML parser in `internal/stationfile/yamlsubset`, which supports only the subset the format needs.
- The drafting prompt used by `init` is `internal/ai/prompts/station-draft.md`. `docs/draft-station-file-prompt.md` is the same prompt for running by hand in Claude Code.
- PR links are read by `internal/gitaccess/prurl`. The home page repeats the same rules in its script for live feedback, and the server checks again.
- GitHub comments are handled in `internal/server/comments.go` and rendered by `web/src/markdown.ts`.
