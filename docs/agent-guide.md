# Agent guide

This page is for AI agents and automation that work with Diffora. It lists what to run, what each command prints, and what not to touch. Every page on this site is also available as plain Markdown by adding `.md` to its address, and the whole site is in one file at `/llms-full.txt`.

## What Diffora needs from a repository

One file: `.diffora/stations.yaml`. It names the stations (parts of the system), the files each one owns, and the edges between them. Everything else is derived from it and from git. Read [Station file](/docs/station-file) before editing it.

## Common tasks

### Draft a station file

```sh
diffora init -C <repo>
```

Needs `ANTHROPIC_API_KEY`, the `claude` command signed in, or `-backend openai` with a model and `OPENAI_API_KEY` or `OPENAI_BASE_URL`. It refuses to overwrite an existing file unless you pass `-force`, so do not pass `-force` unless the user asked you to replace their file.

### Validate a station file

```sh
diffora check -C <repo>
```

Exit code `0` means no errors; warnings are acceptable. Exit code `1` means errors, each printed with a code such as `double-claimed-file`. Exit code `2` means the command could not run. Fix errors and run `check` again until it exits `0`. See [problem codes](/docs/station-file#problems-check-reports).

Typical fixes:

| Code | Fix |
| --- | --- |
| `double-claimed-file` | Narrow the outer station's glob so it stops short of the inner folder |
| `empty-station` | Correct the glob, or remove the station |
| `unresolved-ref` | Make the edge's `from` or `to` match a station `id` |
| `unowned-file` | Add the path to a station's `files`, or to `hide` if it is not part of the system |
| `similar-group` | Spell the `group` the same way on every station |

### Find which stations a change touches

```sh
diffora match -base origin/main -head HEAD -json
```

The JSON lists every station (touched or not, with its `group`), the edges, and the files no station owns. Use `-json` rather than parsing the text output. If nothing changed, stdout is empty and the exit code is `0`.

### Check a pull request against the rules

```sh
diffora review -base origin/main -head HEAD
```

Prints JSON. Exit code `0` is pass, `1` block, `3` ask a person, `2` could not start. For each finding with `result: block`, do what `clears` says. Do not edit the rules to get a pass: they are read from the base branch, and editing them makes the review ask a person. See [`diffora review`](/docs/cli-reference#diffora-review).

### Build a review page

```sh
diffora map -base origin/main -out pr.html
diffora view 123 -out pr.html          # a GitHub PR; needs gh
```

Pass `-no-route` if you do not want an LLM called for the review route. Pass `-reviewer` to use only a review file already saved for this commit.

### See the calls between stations

```sh
diffora scan -C <repo>
diffora verify -C <repo> -json
```

`scan` lists the calls that cross from one station to another and the station pairs missing from the file. `verify` checks each edge against the code.

## What the scan can and cannot prove

The scan follows calls through imports, for TypeScript, Python, Java, Go and C#. For C#, it follows statically named methods and constructor calls; namespace aliases and static using are resolved only in the file that declares them. Files with multiple namespace declarations and calls requiring project-wide global using, type inference or overload selection are not fully traced. It cannot follow a call on a variable or field (`repo.save(x)`), because that needs a type checker. A missing line therefore does not prove there is no call. Standard library and third-party imports count as outside the repository.

An edge in the station file with `prov: asserted` is a claim a person made that the code cannot show, such as plain HTTP between two apps. Do not remove it because the scan does not find it.

## Files Diffora writes

| Path | What it is | Commit it? |
| --- | --- | --- |
| `.diffora/stations.yaml` | The station file | Yes |
| `.diffora/config.yaml` | Optional settings | Yes |
| `.diffora/reviews/<sha>.yaml` | An edited review for one commit | Optional |
| `.diffora/logs/` | Run logs. May contain repository source | No (it ignores itself) |
| `.diffora/metrics/` | The last draft and run summary | No (git-ignored) |
| `.diffora/cache` | Saved scan results | No |
| `stations.yaml.orig` | The station file before the first edit from the page | No |

## Rules for agents

- Do not edit `.diffora/stations.yaml` without running `diffora check` afterwards.
- Keep YAML comments, especially `# TODO(confirm)` marks, unless you have resolved the question they ask.
- Do not invent stations. Every station must own real files (`files`) or stand for a named outside service (no `files`).
- Do not commit logs. They can contain source code.
- Do not run `diffora serve` on a public address. It listens on `127.0.0.1` by default because it uses the signed-in `gh` account and LLM credentials.
- Only public GitHub repositories open through `view` and `serve`.

## Reading this documentation

| Address | Content |
| --- | --- |
| `/llms.txt` | An index of every page with a one-line description |
| `/llms-full.txt` | Every page in one Markdown file |
| `/docs/<page>.md` | One page as Markdown |
| `/docs/<page>` | The same page as HTML |
