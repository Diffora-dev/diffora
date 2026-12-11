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

- `cmd/diffora`: the command.
- `pkg/`: the packages other programs can build on, kept stable: `stations` (the station file format and checker), `stationedit` (editing it in place), `match` (the PR report), `page` (the map page, and `page.Capabilities`, which tells a page what the server behind it can do), `prurl` (pull request links) and `repo` (git).
- `internal/`: everything else, such as language parsers, call tracing, the LLM backends and prompts. It can change at any time.
- `web/`: the map page's source.
- `docs/`: this documentation as Markdown, plus `docs.go`, which embeds and renders it. `diffora serve` publishes it at `/docs`, with `/llms.txt` and `/llms-full.txt` for agents. A new file is published only once it is listed in `docs.go`.
- `internal/mdhtml`: the small Markdown-to-HTML renderer the docs use.
- `site/`: the demo pages published to GitHub Pages, together with `web/dist/demo-*.html`.

## Notes

- The one third-party dependency is [go-tree-sitter](https://github.com/smacker/go-tree-sitter). The station file is read by a small strict YAML parser in `internal/stationfile/yamlsubset`, which supports only the subset the format needs.
- The drafting prompt used by `init` is `internal/ai/prompts/station-draft.md`. `docs/draft-station-file-prompt.md` is the same prompt for running by hand in Claude Code.
- PR links are read by `internal/gitaccess/prurl`. The home page repeats the same rules in its script for live feedback, and the server checks again.
- GitHub comments are handled in `internal/server/comments.go` and rendered by `web/src/markdown.ts`.
