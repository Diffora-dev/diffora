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
| `review` | Pass | Block | Could not start. `3` means ask a person |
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
| `-backend` | `llm.backend` in the config, else `auto` | `auto`, `claude`, `api` or `openai` |
| `-model name` | `$DIFFORA_MODEL`, else `claude-sonnet-5-5` | Model for the `api` backend. The `openai` backend has no default model, so it needs one |
| `-claude-bin` | `claude` | The Claude Code command |
| `-no-log` | off | Do not write a run log |
| `-log-dir path` | `.diffora/logs` | Where to write the run log |
| `-review-backend` | `auto` | Who reviews the first draft: `auto`, `codex`, `same` or `none` |
| `-review-model` | the reviewer's default | Model for the reviewer |
| `-codex-bin` | `codex` | The Codex command |
| `-timeout duration` | `30m` | Time limit for the whole run: drafting, repairs and review, for example `45m`. If it runs out during the review, the first draft is still written when it has no errors |

**Review.** A second agent reviews the draft's stations, edges and coverage, and the drafter applies the fixes. The reviewer should come from a different provider than the drafter, so `auto` uses Codex when `codex login status` says you are logged in, and otherwise falls back to the drafter with a note. `codex` requires Codex and stops before drafting if it is missing or logged out. `same` uses the drafter, and `none` skips the review.

**Backends.** `api` is used when `ANTHROPIC_API_KEY` is set. It cannot explore the repository, so it sends the file tree and key files (README, build files, protos, entry points). `claude` is used when no key is set and `claude` is installed. It runs `claude -p` inside the repository with read-only tools, can read whatever it needs, and usually drafts better. With `auto`, the key decides.

`openai` works with any server that has an OpenAI-compatible chat completions API: OpenAI, Ollama, vLLM or a gateway. `auto` never picks it. Like `api`, it sends the file tree and key files instead of exploring. Give it a model, and set `OPENAI_API_KEY`, `OPENAI_BASE_URL` or both:

```sh
# OpenAI
OPENAI_API_KEY=... diffora init -backend openai -model <model>

# Ollama on this machine, with no key
OPENAI_BASE_URL=http://localhost:11434/v1 diffora init -backend openai -model <model>
```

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

## `diffora review`

Checks a pull request against the [rules](/docs/station-file#rules) on its base branch and prints the result as JSON.

```sh
diffora review -base origin/main -head HEAD
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-base rev` | required | The branch or commit the PR merges into. The PR is judged by this commit's station file, never by its own |
| `-head rev` | `HEAD` | The PR's last commit |
| `-backend name` | `auto` | How to reach a model for `must` rules: `auto`, `claude`, `api` or `openai`. Unlike `map`, the `llm` section of `.diffora/config.yaml` is not read, so a pull request cannot choose its own judge |
| `-model name` | `DIFFORA_MODEL` | As for `map` |
| `-claude-bin path` | `claude` | As for `map` |
| `-timeout duration` | `12m` | Time limit for all of the model's answers together. Rules it leaves unjudged count as could not be checked |

**Plain-word rules.** For each `must` rule on a station the pull request touches, one request goes to the model, which gets no tools. It holds the rule, the diff and full text of every changed file, and the lines elsewhere that call into them. Files the base station file hides are named but not sent, and `limits` lists them. If such a file is also in the station, the rule counts as could not be checked: `ask`. The pull request's text is fenced off as data. A repo with only `callers` rules never calls a model.

- Nothing is cut. A request over 300,000 bytes is not sent, and the rule counts as could not be checked: `ask`.
- A changed file with a zero byte in it, or a submodule or symlink in the station, cannot be shown, so the rule could not be checked: `ask`. Images, fonts and archives are skipped and listed in `limits`.
- A model that fails or replies with something unreadable is tried once more, then `ask`. A model that is unsure, or that cites no line, or a file or line the head does not have, gives `ask`.
- The diff decides whether a problem is new. On a line the PR added or changed it is a `block`. On an old line it is a `comment`, unless the PR changed the same function (the whole file, outside a function) or the model says the PR caused it or does not say: then `ask`. A line the PR only moved or re-indented is also `ask`.
- A rule has at most one finding per file. Its `id` comes from the rule and the file.

```json
{
  "version": 1,
  "base": "1f0c...",
  "head": "9ab2...",
  "outcome": "pass",
  "wouldBe": "block",
  "findings": [
    {
      "id": "5d0e1c9a7b32",
      "result": "block",
      "rule": "only-checkout",
      "mode": "report",
      "station": "payments",
      "file": "src/billing/run.ts",
      "line": 3,
      "proof": "src/billing/run.ts:3 (station billing) uses charge from src/payments/charge.ts. Rule only-checkout lets only checkout call payments.",
      "clears": "Remove the call, or make it from checkout."
    }
  ],
  "checked": ["only-checkout"],
  "limits": ["Call tracing follows imports. ..."]
}
```

| Field | Meaning |
| --- | --- |
| `outcome` | `pass`, `block` or `ask`. It matches the exit code. A rule on `report` never holds it, not even with a question |
| `wouldBe` | The outcome if every rule were on `block` |
| `findings[].id` | The same for the same problem on a later commit, even if the line moved |
| `findings[].result` | `block`; `ask`; or `comment`, for a problem the base branch already had |
| `findings[].mode` | The rule's setting. On a question about several rules, `block` if any of them is. Missing on a question about the station file, which always counts |
| `checked` | The ids of the rules that were judged in full, sorted. A rule with something the review could not read is left out, even if it has a finding |
| `limits` | What the review cannot see |

When the review cannot read or follow something that a rule covers, it asks. If all the rules it concerns are on `report`, the question shows in `wouldBe` and not in `outcome`. A station file on the base with errors always asks. A block wins over a question, and the result lists both.

It asks about these, when a file is not allowed to call a station with a `callers` rule:

- A changed code file with no parser or with syntax errors, a script with a `#!` line that it cannot parse, or a build with no parser.
- A new import that leads to no file in the repo, or to a package that no `package.json` or `go.mod` lists.
- A new import by a name that is worked out when the code runs: `import(name)`, `require(name)`, `eval`, `importlib`, `import_string`, `sys.path`, `Class.forName`, `//go:linkname`.
- A change to `imports` in a `package.json`, to `paths` or `baseUrl` in a `tsconfig.json`, or to the package a `tsconfig` or `jsconfig` extends.
- A submodule, or a symlink that leads out of the repo or to a station with rules.
- A file, function or class that moves out of a station with rules.
- An old call whose function or class gets a new name in the same pull request.

A call the base branch already had is a `comment`. If the PR takes one such call away and adds another like it, it may only have moved one, so that is an `ask`. So is an old call in a file that moved to a folder no station owns.

Tracing shows that a forbidden call exists; it cannot show that none does. These gaps are left open, and `limits` names them: calls on variables or fields, code started as another process or by a build tool, a call that an allowed station makes for someone else, ruled code that is copied elsewhere or rewritten as it moves, and code in files Diffora does not know as code.

The review also asks when the PR itself changes something in the station file that could loosen a review. The finding shows the old and new value.

- A rule added, edited or removed, `mode` included.
- A station's `files` changed, a new station that takes files, or a station removed or given a new `id`.
- The `packages` of an outside station changed.
- The `hide`, `tests` or `not_tests` list changed.
- The station file added, deleted or left with errors.

Comments, spacing, order, station names, groups and edges do not ask. The PR's change is what differs between the commit it forked from and `-head`, so a rule changed on `-base` since then does not ask.

If `-base` has no station file but `-head` does, there are no rules to check yet: a PR that adds the file asks, with a note on stderr. If neither has one, the review cannot start: exit code `2`.

## `diffora suggest`

Proposes [rules](/docs/station-file#rules) for the station file, so you do not start from an empty list. It prints them and changes nothing: you paste the ones you want.

```sh
diffora suggest -findings past-review-comments.txt
```

| Flag | Default | Meaning |
| --- | --- | --- |
| `-rev rev` | `HEAD` | Commit whose station file and code are read |
| `-findings file` | none | A text file of past review findings, in any layout. Diffora does not fetch them |
| `-backend name`, `-model name`, `-claude-bin path` | as for `review` | How to reach a model |

It scans the code, then sends one request to a model with no tools: the station file, the files of each station, the traced calls between stations and your findings. All of it is fenced off as data. A request over 300,000 bytes is not sent.

```text
# station payments: add after line 6
    rules:
      # only-checkout (who may call): payments takes money
      # evidence: call src/checkout/buy.ts:3 uses charge from src/payments/charge.ts
      - {id: only-checkout, callers: [checkout], mode: report}
```

Each suggestion names its station and kind, gives the exact rule and its evidence, and is report-only. A station written on one line is printed as a whole replacement line. Code checks every suggestion before it is printed, and says on stderr what it left out:

- A station, file or call that does not exist, or a quote that is not word for word in your findings (20 characters or more, spacing aside), drops the suggestion.
- A "who may call" rule gets every station that calls it today added to `callers`, so the code you have now does not break it. If a file no station owns calls it, the rule is dropped.
- The pasted file must pass `diffora check`.
- At most 8 are kept.

Evidence shows that what the model cited exists, not that the rule is a good one: read each before you paste it. Exit code `0` means it could say (even with nothing to suggest), `1` it could not (station file errors, no usable model answer), `2` bad usage. A build with no parser suggests only plain-word rules.

## `diffora map`

Builds the review page for a branch. It also checks whether the branch conflicts with the tip of `-base`; that needs git 2.38 or later, else the page says "could not check for conflicts". It takes the same flags as `match` (except `-json`), plus:

| Flag | Default | Meaning |
| --- | --- | --- |
| `-out file.html` | `diffora-map.html` | Where to write the page |
| `-open` | off | Open the page in the default browser |
| `-no-route` | off | Do not ask an LLM for the review route; use one stop per station |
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
| `-edit` | off | Serve the page on 127.0.0.1 so you can edit the map from it. Add `-open` to open it in the browser. Stop with Ctrl-C. Cannot be used with `-stations-rev` |
| `-rescan`, `-no-trace`, `-no-route`, `-reviewer`, `-backend`, `-model`, `-claude-bin`, `-file`, `-stations-rev` | | As for `map` |

## `diffora serve`

Serves the home page and GitHub-style PR addresses. See [Viewing a pull request](/docs/viewing-a-pr#diffora-serve-the-web-page).

| Flag | Default | Meaning |
| --- | --- | --- |
| `-addr host:port` | `127.0.0.1:8080` | Address to listen on. Local only by default |
| `-cache dir` | `~/.diffora/serve` | Where clones and finished pages are kept |
| `-backend`, `-model`, `-claude-bin` | as for `init` | How to reach an LLM |
| `-no-route` | off | Do not ask an LLM for the review route |
| `-no-trace` | off | Match files to stations only |
| `-private` | off | Also open PRs in private repositories your `gh` login can read. For your own machine only: anyone who reaches the server can read them. Opening a PR then needs an LLM login too, unless `-no-route` is set |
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
| TypeScript | `.ts`, `.tsx` | Relative paths, `tsconfig` paths and workspace `package.json` packages |
| Python | `.py` | Relative imports; absolute names from the repo root, `src/` and each top-level package's folder; `from pkg import module`; names a package's `__init__.py` re-exports |
| Java | `.java` | The full class name against each file's `package` line; static and wildcard imports; classes in the same package |
| Go | `.go` | The import path against the module path in `go.mod`; a package is a folder, so a name can come from any file in it |
| C# | `.cs` | Namespace and type declarations, namespace and alias usings, static usings and same-namespace types; traces statically named methods and constructors |

C# support is syntax-based. It handles a single block or file-scoped namespace
per file, and skips test files named `*Tests.cs` or under a `*.Tests` folder.
Global using directives are read in their own file, not propagated across a
project. Multiple or mixed namespace scopes, project references and NuGet package
resolution, instance calls needing type inference, explicit `global::` qualification, and exact overload selection
are not supported yet. Ambiguous type names are left untraced.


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
llm:
  backend: auto          # auto, claude, api or openai
  model: ""              # model for this backend; empty means its default (openai has none, so set one)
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

- **LLM.** `init`, `map` and `view` read the `llm` section when you do not pass `-backend`. `-model` and `DIFFORA_MODEL` override its `model`. `serve` ignores it, because the repositories it opens may not be yours. Keys and the base URL are read only from environment variables, so a repository cannot choose where your key and prompts are sent.
- **Run logs.** `init` writes `.diffora/logs/init-<timestamp>.log` with each prompt, each raw reply, timings and every problem the checker found. Logs can contain repository source, so the folder gets a `.gitignore` containing `*`. API keys are replaced with `[redacted]`.
- **Metrics.** `init` saves its draft and one line about the run in `.diffora/metrics/`, a git-ignored folder on your machine. Nothing is sent anywhere.
- **Telemetry.** Off unless you turn it on. It is limited to counts and timings, and never includes source code, file names, prompts, replies or log contents. Nothing is sent in this version; the key records your choice.

## Environment variables

| Variable | Used by | Meaning |
| --- | --- | --- |
| `ANTHROPIC_API_KEY` | `init`, `map`, `view`, `serve` | Selects the `api` backend under `-backend auto` |
| `OPENAI_API_KEY` | `init`, `map`, `view`, `serve` | Key for the `openai` backend. Not needed when `OPENAI_BASE_URL` is a server without keys |
| `OPENAI_BASE_URL` | `init`, `map`, `view`, `serve` | Server for the `openai` backend, usually ending in `/v1`. Default `https://api.openai.com/v1` |
| `DIFFORA_MODEL` | `init`, `map`, `view`, `serve` | Default for `-model` |
