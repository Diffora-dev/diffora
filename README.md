# Diffora

Draws a repo as a metro-style map and lights up what a PR changed. Planned work is in [ROADMAP.md](ROADMAP.md).

Start with a station file, which describes the parts of the repo:

- `diffora init` drafts `.diffora/stations.yaml` for a repo with an LLM.
- `diffora check` validates a station file against the repo's files (see [docs/station-file-spec.md](docs/station-file-spec.md)).

```bash
brew install Diffora-dev/tap/diffora   # builds from source; needs Homebrew
go install github.com/Diffora-dev/diffora/cmd/diffora@latest   # or, in a clone: go build -o diffora ./cmd/diffora

diffora init  -C /path/to/repo             # draft the station file
diffora check -C /path/to/repo             # check it against the files at HEAD
diffora check -C /path/to/repo -sha main~3 # station file and files at that commit
```

## How `init` reaches an LLM

| Backend | Used when | Credentials |
| --- | --- | --- |
| API | `ANTHROPIC_API_KEY` is set (or `-backend api`) | The key, read from the environment. Model: `-model` or `DIFFORA_MODEL`, default `claude-sonnet-5-5` |
| claude CLI | No key is set and `claude` is installed (or `-backend claude`) | Your existing Claude Code login. `claude -p` runs inside the repo with read-only tools |

With the API backend diffora cannot explore the repo itself, so it sends the file tree and key files (README, build files, protos, entry points). The CLI backend can read whatever it needs, so its drafts are usually better.

`init` checks its own draft with the same checker as `diffora check` and asks the model to fix errors and unowned files, up to 2 times. It never overwrites an existing file without `-force`. Exit code 0 means a clean draft, 1 means errors remain in the file it wrote, 2 means it could not run.

## Exit codes (check)

0 no errors (warnings are fine), 1 errors, 2 could not run.

## Tests

```bash
go test ./...
```

The one third-party dependency is [go-tree-sitter](https://github.com/smacker/go-tree-sitter), used to scan source code. It needs cgo, so a C compiler is required (see [Scanning code for calls](#scanning-code-for-calls-diffora-scan)). The station file is read by a small strict YAML parser in `internal/yamlsubset`, which supports only the subset the spec needs.

The drafting prompt used by `init` is `internal/prompts/station-draft.md`. [docs/draft-station-file-prompt.md](docs/draft-station-file-prompt.md) is the same prompt for running by hand in Claude Code.

## Matching a PR to stations

```
diffora match -base origin/main            # head defaults to HEAD
diffora match -base origin/main -head my-branch -json
```

Lists the files the PR changed (`git diff base...head`, so only the PR's own changes) and places each on the station that owns it. Files matching `hide` are skipped and counted; files no station owns are shown as **Unowned**. The station file and file list are read from `-head` (override with `-stations-rev`); if the station file is not committed yet, the copy on disk is used and a note is printed. If the station file has errors the command stops and points you to `diffora check`. Renames are reported as a delete plus an add, so each side lands on its own station. If no files changed, nothing is printed to stdout (a one-line note goes to stderr) and the exit code is 0. `-json` prints every station (touched or not, with its `group` if it has one), the edges, and the unowned files, which is what the map page reads.

## Drawing the map

```sh
diffora map -base origin/main                    # writes diffora-map.html
diffora map -base origin/main -out pr.html -open
```

Matches the PR exactly like `diffora match` (same flags, same station-file fallback, same "no changed files: write nothing, exit 0"), then writes one self-contained HTML file you can open, attach to a PR, or send to a reviewer. The page needs no network and loads no fonts or scripts from elsewhere. The page template is embedded in the binary (`pkg/page/template.html`, a copy of `web/dist/template.html`); after changing `web/`, run `node build.mjs` there, which refreshes both copies.

## Viewing a GitHub PR (`diffora view`)

```sh
diffora view 123 -open          # or a PR URL; needs the GitHub CLI (gh)
diffora view 123 -edit          # the same page, served on 127.0.0.1 so you can edit the map from it
```

Fetches the PR's two ends into refs of its own, then builds the same page as `diffora map` for it. You do not have to run `init` or `map` first: if the repo has no station file, `view` runs `diffora init` on the latest commit (using `-backend`, `-model` and `-claude-bin`) and stops with a message if that fails. It then builds the map and call graph for the PR's head, reusing a saved result when the commits and station file have not changed (`-rescan` forces a fresh scan).

**Giving unowned files an owner (`-edit`).** The Unowned zone is a system zone: always red, with a dashed edge, at every zoom and on the minimap; no other zone is drawn red. With `-edit`, `view` serves the page on a free port of 127.0.0.1 (it prints the address and opens it) until you press Ctrl-C. Drag an unowned file, or the whole Unowned tile, onto a station or onto a zone's empty ground; or right-click it; or use **Give an owner…** in the panel. The dialog picks what (the files, their folders, or a pattern; folders are the default only when no station already has files in them) and where (a station, or a new station in a zone or a new zone), and shows the exact change to `.diffora/stations.yaml` before you save. Saving edits that file in place (comments and columns stay, and nothing is written unless it passes `diffora check`), builds the page again without calling an LLM, and reloads it, with **Undo**. Nothing is committed or pushed: if git does not track the station file, the change stays on your machine; if it does, it is left in your working tree for you to commit. A PR that ships its own station file is not edited here. The page's **Edit** button (description and diagram) works in this mode too. Writes are accepted only from the page this process served.

## Comments synced with GitHub

When the page is served by `diffora view -edit` or `diffora serve`, it reads and writes the PR's GitHub comments as your `gh` login (no extra setup; `gh auth login` is enough). A saved page has no server behind it and shows none of this.

- **Comment on PR** (toolbar) or the blue bar in the sidebar opens the PR-level conversation, with a box that posts a conversation comment at once.
- **Classic Diff** shows GitHub's inline comments under their lines. Hover a line and press **+** to add one. Under a line, **Comment now** posts that one comment to GitHub at once (**Reply now** inside a thread GitHub already has). **Add to review** keeps it as a draft (kept in the browser, so a reload does not lose them) that goes to GitHub together with the verdict, like a pending review.
- **Submit review** (the Classic footer, or the last stop of the route) asks for Approve, Request changes or Comment only, plus a note, and sends the review with your drafts in one call.

Comments are shown as GitHub-flavoured markdown (`web/src/markdown.ts`), including the HTML bots put in them. Text is never inserted as HTML: it is rebuilt node by node from an allowlist of tags and attributes, so scripts, event handlers, styles, forms, iframes and `javascript:` links are dropped. Images are shown only over `https`, with no referrer sent, which means a comment that carries an image makes your browser fetch it (as GitHub's own page does).

The server side is `cmd/diffora/comments.go` (`GET/POST /api/comments/<owner>/<repo>/<number>[/pr|/review]`); writes are accepted only from the page the server itself served.

## The home page and GitHub-style addresses (`diffora serve`)

```sh
diffora serve                      # http://127.0.0.1:8080
diffora serve -addr 127.0.0.1:9000 -cache ~/.diffora/serve -no-stories
```

Serves the home page, where you paste a GitHub pull request link, and a map page at the same address GitHub uses: replace `github.com` with the server's host and keep the path (`/owner/repo/pull/123`). `/files` and `/commits/<sha>` open the same page for now; other GitHub tabs (`/checks`, ...) redirect to the PR.

- **Public repositories only.** The server asks GitHub (through your `gh` login) whether the repo is public and the PR exists. A private repo gets the same "could not find" page as a missing one, so it never confirms that a private repo exists.
- **First visit** shows the opening state while it clones the repo into the cache (once, `--filter=blob:none`), runs `diffora view` (including `init` if the repo has no station file, which calls an LLM), and then reloads into the map. The page is kept in the cache; add `?refresh=1` to build it again.
- **Local only by default.** It listens on `127.0.0.1` because opening a PR uses your `gh` login and your LLM backend. It is not set up to be hosted for other people.
- **Logs.** One line per request and per step of a job (started, each step, done / not found / failed with the reason and the seconds it took), to the terminal and to `<cache>/logs/serve-YYYY-MM-DD.log` (a new file each day, mode 0600, never deleted for you). `-v` adds the status polls and every line the build prints, which is what to read when a build fails; `-log-dir` moves the folder and `-no-log` keeps the log on the terminal only. The log names the repositories and PRs people opened, so treat it like the cache. The `init` log for a repo stays in that repo's clone (`.diffora/logs/`).
- **Any file can be read.** The code view opens every file of the pull request's head commit, not only the ones the page embeds: the page asks `/api/file/<owner>/<repo>/<number>?path=<path>` and the server reads the file from its clone (public repositories it has already opened only; binary files and files over 1 MB are refused). A page saved by `diffora map` or `view -out` has no server, so it only has the files it embeds, which are the changed files and the ones around them.
- **Callers and callees for any file.** A saved page only has the graph around the changed code. Through `serve`, a file the PR did not change is looked up the first time it is opened: the server reads the whole repo at the PR's head once (about 5 seconds for a 4,000-file Python repo; the page says it is working and checks again), keeps the file graph in memory, and every later file answers at once (`/api/graph/<owner>/<repo>/<number>?path=<path>`). The graph covers imports, re-exports and calls through an import, tests included; a file with more than 24 of either shows the first 24 and says so. Changed files keep using the graph in the page, which has the traced calls.
- **The author can edit the review and the map in the page.** The panel has an **Edit** button when the page comes from `serve`. *Description* edits the summary, key changes, risks, decisions, recommendation and the route; saving writes `.diffora/reviews/<sha>.yaml` in the clone and the page is built again from it. *Diagram* renames stations, moves them to another zone, adds, removes or relabels lines, and moves a file's claim to another station; saving changes `.diffora/stations.yaml` in place (comments and columns stay; the first version is kept as `stations.yaml.orig`) and nothing is written unless the result passes `diffora check`. A file claimed through a folder pattern (`src/**`) cannot be moved, because the station file has no way to leave one file out of a pattern. A PR that ships its own station file is not edited here. The edits are in the server's clone, not pushed anywhere: copy the files into your branch to share them. Writes are accepted only from the page this server served.
- **How the map is drawn.** Rules taken from the diagram-design style guide, and tested: roads turn at right angles with rounded corners, roads sharing a gutter run at least 12px apart, a line's label is at most 14 characters in capitals (mono, on a mask 8px off its line, drawn when zoomed in), and a change is marked without colour (`+` new with a second outline, `~` edited with a bar down the edge, `-` deleted and dashed). The legend is a strip below the map. A repo with more than 12 stations and two or more zones opens *Full architecture* as one node per zone (about 9 nodes and 12 lines, the size a diagram reads well at); click a zone, or *Open all zones*, to see its stations.
- **Moving dots.** Dots run along the lines the PR touches, from the line's start to its end: lines crossed by changed code, and lines the PR added (green dots) or removed (red dots, in Before). The **Flow** button in the toolbar turns them off, and they stay off when your system asks for reduced motion. With Before and After, the dots show the path as it was and as it is now. They are drawn with SVG animation, so they cost the page nothing per frame, and at most 60 lines get dots. Each line has its own dots.
- **Ask the agent about the PR.** When `serve` can reach an LLM (same `-backend`/`-model` as the rest), a round ✦ button appears at the map's corner and opens a chat panel. The reviewer types a question, or taps *Explain test gaps*, *Breaking changes?* or *Suggest reviewers*, and the model answers from the PR's own facts (the AI summary, changed files, connections, changed functions and the diffs). The page posts the conversation to `/api/ask/<owner>/<repo>/<number>`; the server keeps no chat state. Without an LLM the button is not shown. It is off in `view -edit` and in saved pages.
- Progress for the opening page is at `/api/status/<owner>/<repo>/<number>`.
- Links are read by `pkg/prurl`; the page repeats the same rules in its script for live feedback, and the server checks again.

## Logging and configuration

Every `diffora init` run writes a log to `.diffora/logs/init-<timestamp>.log`: each prompt, each raw reply, timings, and every problem the checker found. Logs can contain repo source, so the folder gets a `.gitignore` containing `*`. The API key is replaced with `[redacted]`.

Settings live in `.diffora/config.yaml` (optional; unknown keys are errors):

```yaml
logging:
  enabled: true          # default true; false turns the run log off
  dir: .diffora/logs     # default. Relative paths are from the repo root; "~/" and absolute paths work
```

```yaml
review:
  backend: auto          # who reviews the first draft: auto, codex, same or none
  model: ""              # reviewer model; empty means the reviewer's own default
```

`diffora init` has a second agent review the draft's stations, edges and coverage, then the drafter applies the fixes. The reviewer should be a different provider from the drafter (Claude), so `auto` uses Codex when `codex login status` says you are logged in, and otherwise falls back to the drafter with a note. `codex` requires Codex and stops before drafting if it is missing or logged out. `same` and `none` use the drafter or skip the review. Flags `-review-backend`, `-review-model` and `-codex-bin` override the file.

Command-line flags override the file: `-no-log` turns logging off for one run, `-log-dir <path>` picks a folder (and turns logging on).

### Measuring the fix time

`diffora init` saves the draft it wrote and one line about the run (when, how long, backend, repair rounds, station/edge/group counts) in `.diffora/metrics/`, a git-ignored folder on your machine. Nothing is sent anywhere. After you review and fix the file, run:

```sh
diffora stats          # or: diffora stats -json
```

It compares the current `.diffora/stations.yaml` with the draft and reports:

- how many edits you made, split into stations added or removed, renames, group changes, changed file globs, edges added, removed or relabeled, and hide-list changes;
- "none" when you accepted the draft unchanged, and "comments or spacing only" when nothing that changes the map moved;
- wall-clock time from the end of the draft to the last save of the file. This includes any time you were away, so it is an upper bound, not time spent working.

Each `init` starts a new measurement. To turn recording off:

```yaml
# .diffora/config.yaml
metrics:
  enabled: false
```

### Telemetry (opt-in)

Usage analytics are **off unless you turn them on**:

```yaml
telemetry:
  enabled: false   # default
```

When analytics are sent they will contain only counts and timings (command, version, backend, repair rounds, error and warning counts, duration, an anonymous install id). They never contain source code, file names, prompts, replies or log contents. Nothing is sent in this version; the key exists so the choice is recorded.

## Scanning code for calls (`diffora scan`)

`diffora scan` reads the source files in a repo with tree-sitter, resolves
each import to the file that defines the symbol, and lists the calls that cross
from one station into another. It also says which pairs are not in the station
file. Test files are left out. The same scan gives the map page its callers and
callees.

| Language | Files | How an import is resolved |
| --- | --- | --- |
| TypeScript | `.ts`, `.tsx` | relative paths, `tsconfig` paths and workspace `package.json` packages |
| Python | `.py` | relative imports (`from ..x import y`); absolute names from the repo root, `src/`, and the folder that holds each top-level package; `from pkg import module`; names a package's `__init__.py` re-exports |
| Java | `.java` | the full class name against each file's `package` line; static imports; wildcard imports; classes in the same package need no import |
| Go | `.go` | the import path against the module path in `go.mod` (any number of modules); a package is a folder, so a name can come from any file in it |

What none of them can do without a type checker: a call on a variable or field
(`repo.save(x)`, `s.client.Get()`), because the scan does not know the variable's
type. Only calls through an import are traced, as for TypeScript. Standard
library and third-party imports count as outside the repo.

Tree-sitter needs cgo, so building diffora needs a C compiler (Xcode command
line tools on macOS, `build-essential` on Debian/Ubuntu). To build without it,
use `go build -tags notreesitter ./cmd/diffora`; every command except `scan`
still works.

```
go install ./cmd/diffora
diffora scan -C path/to/repo
diffora scan -C path/to/repo -from apps/x/route.ts -name sendEmail
```

## Code layout

- `cmd/diffora`: the command.
- `pkg/`: the packages other programs can build on, kept stable: `stations` (the station file format and checker), `stationedit` (editing it in place), `match` (the PR report), `page` (the map page, and `page.Capabilities`, which tells a page what the server behind it can do), `prurl` (pull request links) and `repo` (git).
- `internal/`: everything else (language parsers, call tracing, the LLM backends and prompts). It can change at any time.
- `web/`: the map page's source; `npm run build` there writes `pkg/page/template.html`.
- `docs/`: the documentation as Markdown (published by `diffora serve` at `/docs`, with `/llms.txt` and `/llms-full.txt` for agents), plus `docs.go`, which embeds and renders it. Also the [station file spec](docs/station-file-spec.md) and the [drafting prompt](docs/draft-station-file-prompt.md).
- `internal/mdhtml`: the small Markdown-to-HTML renderer the docs use.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). A new language parser is the easiest place to start. Report security problems privately: [SECURITY.md](SECURITY.md). Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md). Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
