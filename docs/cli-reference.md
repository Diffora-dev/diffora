# CLI reference

```
diffora <command> [flags]
```

Flags go after the command. Most commands share these:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-C dir` | `.` | The repository directory |
| `-file path` | `.diffora/stations.yaml` | The station file, relative to `-C` |

## Exit codes

| Command | 0 | 1 | 2 |
| --- | --- | --- | --- |
| `check` | No errors (warnings are fine) | Errors found | Could not run |
| `init` | A clean draft was written | Errors remain in the file it wrote | Could not run |
| Other commands | Success | | Could not run, or bad usage |

## `diffora init`

Drafts the station file with an LLM, then checks it and asks the model to fix errors and unowned files, up to 2 times. It never overwrites an existing file unless you pass `-force`.

```sh
diffora init -C /path/to/repo
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-out path` | `.diffora/stations.yaml` | Where to write the file, relative to `-C` |
| `-force` | off | Overwrite an existing station file |
| `-backend` | `auto` | `auto`, `claude`, `api` or `openai` |
| `-model name` | `$DIFFORA_MODEL`, else `claude-sonnet-5-5` for `api` | Model for the `api` and `openai` backends. `openai` has no default, so it needs this or `$DIFFORA_MODEL` |
| `-claude-bin` | `claude` | The Claude Code command |
| `-no-log` | off | Do not write a run log |
| `-log-dir path` | `.diffora/logs` | Where to write the run log |
| `-review-backend` | `auto` | Who reviews the first draft: `auto`, `codex`, `same` or `none` |
| `-review-model` | the reviewer's default | Model for the reviewer |
| `-codex-bin` | `codex` | The Codex command |

**Review.** A second agent reviews the draft's stations, edges and coverage, and the drafter applies the fixes. The reviewer should come from a different provider than the drafter, so `auto` uses Codex when `codex login status` says you are logged in, and otherwise falls back to the drafter with a note. `codex` requires Codex and stops before drafting if it is missing or logged out. `same` uses the drafter, and `none` skips the review.

**Backends.** `api` is used when `ANTHROPIC_API_KEY` is set. It cannot explore the repository, so it sends the file tree and key files (README, build files, protos, entry points). `claude` is used when no key is set and `claude` is installed. It runs `claude -p` inside the repository with read-only tools, can read whatever it needs, and usually drafts better. With `auto`, the key decides.

`openai` talks to an OpenAI-compatible chat completions API (OpenAI, or a local model server that speaks the same protocol). It is never picked by `auto`, because sending a repository to another provider has to be your choice: pass `-backend openai`. Set `OPENAI_API_KEY` for the key, and `OPENAI_BASE_URL` to use another server (default `https://api.openai.com/v1`; Diffora adds `/chat/completions`). A local server that needs no key works with only `OPENAI_BASE_URL` set. Like `api`, it cannot explore the repository, and the key is redacted from run logs.

## `diffora check`

Validates the station file against the repository's files.

```sh
diffora check -C /path/to/repo
diffora check -C /path/to/repo -sha main~3
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-sha rev` | `HEAD` | The commit whose files are checked. When set, the station file is read from that commit too |
| `-files-from list.txt` | | Read the file list from a text file (one path per line) instead of git |

See [Station file](/docs/station-file#problems-check-reports) for every problem code.

## `diffora match`

Lists the files a PR changed and the station that owns each. Files matching `hide` are skipped and counted. Files no station owns appear as **Unowned**. Renames are reported as a delete plus an add.

```sh
diffora match -base origin/main
diffora match -base origin/main -head my-branch -json
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-base rev` | required | The branch or commit the PR merges into |
| `-head rev` | `HEAD` | The PR's last commit |
| `-stations-rev rev` | `-head` | Commit to read the station file and file list from |
| `-json` | off | Print the match as JSON |
| `-rescan` | off | Scan the code again even if a saved result exists in `.diffora/cache` |
| `-no-trace` | off | Match files to stations only; do not trace changed lines |

If no files changed, nothing is printed to stdout and the exit code is 0. If the station file has errors, the command stops and points you to `check`. `-json` prints every station (touched or not, with its `group`), the edges, and the unowned files.

## `diffora map`

Builds the review page for a branch. It takes the same flags as `match` (except `-json`), plus:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-out file.html` | `diffora-map.html` | Where to write the page |
| `-open` | off | Open the page in the default browser |
| `-no-stories` | off | Do not ask an LLM for the review route; use one stop per station |
| `-reviewer` | off | Show only the review file kept for this commit; never call an LLM |
| `-backend`, `-model`, `-claude-bin` | as for `init` | How to reach an LLM for the route |

## `diffora view`

Builds the review page for a GitHub pull request. Needs the GitHub CLI (`gh`).

```sh
diffora view 123 -open
diffora view https://github.com/owner/repo/pull/123 -edit
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-C dir` | `.` | A clone of the repository the PR belongs to |
| `-remote name` | `origin` | The git remote that has the PR |
| `-out file.html` | `diffora-pr-<number>.html` | Where to write the page |
| `-open` | off | Open the page in the default browser |
| `-edit` | off | Serve the page on 127.0.0.1 so you can edit the map from it. Stop with Ctrl-C |
| `-rescan`, `-no-trace`, `-no-stories`, `-reviewer`, `-backend`, `-model`, `-claude-bin`, `-file`, `-stations-rev` | | As for `map` |

## `diffora serve`

Serves the home page and GitHub-style PR addresses. See [Viewing a pull request](/docs/viewing-a-pr#diffora-serve-the-web-page).

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr host:port` | `127.0.0.1:8080` | Address to listen on. Local only by default |
| `-cache dir` | `~/.diffora/serve` | Where clones and finished pages are kept |
| `-backend`, `-model`, `-claude-bin` | as for `init` | How to reach an LLM |
| `-no-stories` | off | Do not ask an LLM for the review route |
| `-no-trace` | off | Match files to stations only |
| `-log-dir dir` | `<cache>/logs` | Where the daily log files go |
| `-no-log` | off | Write the log to the terminal only |
| `-v` | off | Also log status polls and every line a build prints |

## `diffora scan`

Reads the source with tree-sitter, resolves each import to the file that defines the symbol, and lists the calls that cross from one station into another. It also says which station pairs are not in the station file. Test files are left out.

```sh
diffora scan -C path/to/repo
diffora scan -C path/to/repo -from apps/x/route.ts -name sendEmail
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-sites n` | `3` | Call sites to show per station pair |
| `-unresolved` | off | List imports that point into the repository but match no file |
| `-from file` | | Trace the calls in this file (repo-relative). Use with `-name` |
| `-name symbol` | | With `-from`: only calls to this symbol |

| Language | Files | How an import is resolved |
| --- | --- | --- |
| TypeScript, JavaScript | `.ts`, `.tsx`, `.js`, `.jsx`, `.mjs`, `.cjs` | Relative paths, `tsconfig` paths and workspace `package.json` packages; a `./x` import finds `x.ts`, `x.tsx` or `x.js`, and a folder import finds its `index.*` |
| Python | `.py` | Relative imports; absolute names from the repo root, `src/` and each top-level package's folder; `from pkg import module`; names a package's `__init__.py` re-exports |
| Java | `.java` | The full class name against each file's `package` line; static and wildcard imports; classes in the same package |
| Go | `.go` | The import path against the module path in `go.mod`; a package is a folder, so a name can come from any file in it |

## `diffora verify`

Checks each line in the station file against the code, and reports whether the code backs it.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-sites n` | `2` | Call sites to show per line |
| `-json` | off | Print the report as JSON |

## `diffora stats`

Compares the current station file with the draft `init` wrote, and reports how many edits you made, split into stations added or removed, renames, group changes, changed globs, edges added, removed or relabelled, and `hide` changes. It also reports the wall-clock time from the end of the draft to the last save, which includes any time you were away. Each `init` starts a new measurement. It reports "none" when you accepted the draft unchanged, and "comments or spacing only" when nothing that changes the map moved.

| Flag | Default | Meaning |
| --- | --- | --- |
| `-json` | off | Print the stats as JSON |

## Configuration

Settings live in `.diffora/config.yaml`. The file is optional, and unknown keys are errors.

```yaml
logging:
  enabled: true          # false turns the run log off
  dir: .diffora/logs     # relative paths are from the repo root; "~/" and absolute paths work
review:
  backend: auto          # auto, codex, same or none
  model: ""              # reviewer model; empty means the reviewer's own default
metrics:
  enabled: true          # false stops init from recording the draft and run summary
telemetry:
  enabled: false         # opt-in usage analytics, off by default
```

Command-line flags override the file.

- **Run logs.** `init` writes `.diffora/logs/init-<timestamp>.log` with each prompt, each raw reply, timings and every problem the checker found. Logs can contain repository source, so the folder gets a `.gitignore` containing `*`. The API key is replaced with `[redacted]`.
- **Metrics.** `init` saves its draft and one line about the run in `.diffora/metrics/`, a git-ignored folder on your machine. Nothing is sent anywhere.
- **Telemetry.** Off unless you turn it on. It is limited to counts and timings, and never includes source code, file names, prompts, replies or log contents. Nothing is sent in this version; the key records your choice.

## Environment variables

| Variable | Used by | Meaning |
| --- | --- | --- |
| `ANTHROPIC_API_KEY` | `init`, `map`, `view`, `serve` | Selects the `api` backend under `-backend auto` |
| `OPENAI_API_KEY` | `init`, `map`, `view`, `serve` | Key for `-backend openai`. Never selects a backend on its own |
| `OPENAI_BASE_URL` | `init`, `map`, `view`, `serve` | Server for `-backend openai`, default `https://api.openai.com/v1` |
| `DIFFORA_MODEL` | `init`, `map` | Default for `-model` |
