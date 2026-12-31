# Changelog

**Release notes are generated automatically.** Every `v*` tag creates a
[GitHub release](https://github.com/Diffora-dev/diffora/releases) whose notes
list the merged pull requests by title. That list is the complete record.

This file is the short, hand-written version: what a user would notice, and any
breaking change to the station file or the command line. Versions follow
[Semantic Versioning](https://semver.org); before 1.0, a minor version may break
things.

## Unreleased

### Added

- A station can carry `rules` that say which stations may call it, and
  `diffora review -base <rev>` checks a pull request against them: pass, block or
  ask, as JSON. Rules report by default. A PR that changes the rules or file ownership asks, and so does
  code the review cannot follow. Older versions refuse a station file
  that has rules.
- A rule can also be written in plain words (`must: "..."`). `diffora review`
  asks a model about it and checks the line it cites.
- `diffora suggest` proposes rules from the code and from past review findings.
  It prints them and changes nothing.
- `-backend openai` works with any OpenAI-compatible server, such as OpenAI,
  Ollama, vLLM or a gateway. Set `OPENAI_API_KEY` and `OPENAI_BASE_URL`, or pick
  the backend and model under `llm` in `.diffora/config.yaml`.
- Self-hosting works with Ollama and other OpenAI-compatible servers: `serve`
  reads `DIFFORA_BACKEND` as the default for `-backend`, and `docker-compose.yml`
  passes it, `DIFFORA_MODEL`, `OPENAI_API_KEY` and `OPENAI_BASE_URL` to the
  container.
- `view` and `serve` read `DIFFORA_MODEL` as the default for `-model`, as `init`
  and `map` do.

### Changed

- Station files use yaml.v3. Quote globs beginning with `*`, such as
  `"**/*.go"`; an unquoted leading asterisk denotes a YAML alias.

### Fixed

- A file name with a line break no longer shifts the text of the files read
  after it, in every command that reads files from git.
- A comment after the module path in `go.mod` (`module ex.com/a // note`) no
  longer hides the Go imports inside that repository from `map`, `match`, `scan`
  and `verify`.

## [0.2.0] - 2026-12-26

### Fixed

- TypeScript imports that only a `.js`, `.jsx`, `.mts` or `.d.ts` file
  satisfies are no longer reported as unresolved. `import x = require()` and
  `import()` with a fixed path now count as imports.

### Added

- Self-hosting: `docker compose up` runs Diffora on your own machine and opens
  pull requests in private repositories. The image is published to
  `ghcr.io/diffora-dev/diffora` for linux/amd64 and linux/arm64. See
  [docs/self-hosting.md](docs/self-hosting.md).
- `serve -private` opens private repositories. Without it, `serve` refuses them
  as before.
- `map` checks whether the pull request conflicts with the latest base branch
  (git 2.38 or later), and the page shows a banner such as "3 files conflict
  with main (as of abc1234)", or "could not check for conflicts".
  On the map, each station that owns a conflicting file, and the Unowned area,
  shows a ⚠ before its name. In the Classic Diff tab each conflicting file is
  marked, with this PR's lines and the base branch's lines above its diff, or a
  plain reason such as "main deleted this file; this PR changed it".
- A chat panel in `serve` for asking an agent about the pull request.
- `init` has a second agent review its draft before saving it (`-review-backend`,
  `-review-model`, `-codex-bin`, and `review` in `.diffora/config.yaml`).
- The sidebar shows the pull request stack, and stacked pull requests open in
  place.
- Contributing guide, security policy, code of conduct and issue templates.
- Prebuilt binaries for macOS and Linux (arm64 and amd64) on each release.

### Changed

- The home page is simpler, and hides the link explainer for returning users.
- Homebrew installs a prebuilt binary, so it no longer needs Go or a C compiler.
- A code scan gives no station to a file that two stations list, or that `hide`
  matches. Before, the first station got it.
- `view -edit` opens the browser only with `-open`; it always prints the address.
- `view -edit -stations-rev` is refused with exit 2. Saved edits went to the file
  on disk, but the page was rebuilt from the station file at that commit, so they
  never showed.
- **Breaking:** `-no-stories` is now `-no-route` on `map`, `view` and `serve`;
  the old name is refused. Messages say "route" and "stops".
- The review file in `.diffora/reviews/` is the only saved answer. Delete it
  and the next run asks the model again; `.diffora/stories/` is no longer used.
- **Breaking:** the station file, config and review files now reject a nested
  list item (`- - x`), an unquoted block value that contains `: ` or ends with
  `:`, and a `\u` in double quotes without four hex digits. A `#` after a quote
  inside an unquoted value now starts a comment.

### Fixed

- `init` no longer hangs forever on a stuck `claude` or `codex` command. A run
  stops after 30 minutes; change the limit with `-timeout`.
- Outside stations match Go, Python and Java imports by each language's rules,
  so Go dependencies no longer all land on a station named `github`.
- A repeated key in the station file is now the only error reported for it.
  `\uXXXX` works in double-quoted text, and `it's # note` drops the comment.
- Broken station files are repaired instead of stopping the build.
- Very large pull requests get a review route on Linux with the claude CLI
  backend, instead of falling back to one stop per station.
- Non-ASCII file paths (such as `é.go`) keep their unquoted names and line
  counts in `diffora map`.
- Go code that only mentions a package named differently from its folder is now
  traced to it, and types declared inside functions no longer count as
  package-level.
- Comment-only Python changes and docstrings no longer light lines on the map,
  and code inside multi-line strings that looks like a comment is no longer
  skipped.

### Removed

- The Go packages under `pkg/`. They moved and are no longer a supported API.
  The command line and the station file format stay stable.

## [0.1.0] - 2026-12-01

First tagged release.

### Added

- `init`, `check`, `match`, `map`, `view`, `serve`, `scan`, `stats` and `verify`.
- Call tracing for TypeScript, Python, Java and Go.
- Pull request comments and reviews synced with GitHub.
- Docs served at `/docs`, with `/llms.txt` for agents.
- Homebrew install: `brew install Diffora-dev/tap/diffora`.

[0.2.0]: https://github.com/Diffora-dev/diffora/releases/tag/v0.2.0
[0.1.0]: https://github.com/Diffora-dev/diffora/releases/tag/v0.1.0
