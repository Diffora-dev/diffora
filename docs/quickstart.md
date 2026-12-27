# Quickstart

## Try it with no install

Take any pull request on a public GitHub repository and replace `github.com` with `www.diffora.dev` in its URL:

```
https://github.com/Diffora-dev/diffora/pull/60
https://www.diffora.dev/Diffora-dev/diffora/pull/60
```

[Open the demo](https://www.diffora.dev/Diffora-dev/diffora/pull/60) to see Diffora review one of its own pull requests. This works for public repositories only. To map your own code, install Diffora below. You need `git`.

## 1. Install

With [Homebrew](https://brew.sh), on macOS or Linux:

```sh
brew install Diffora-dev/tap/diffora
```

Without Homebrew, build from source. You need Go 1.22 or later and a C compiler:

```sh
go install github.com/Diffora-dev/diffora/cmd/diffora@latest
```

No C compiler? See [Installation notes](#installation-notes) for a build without one.

## 2. Draft the station file

From a repository you want to map:

```sh
diffora init -C /path/to/repo
```

This asks an LLM for a first draft of `.diffora/stations.yaml`. It uses the Anthropic API if `ANTHROPIC_API_KEY` is set, and otherwise your existing Claude Code login (the `claude` command). To use OpenAI, Ollama or another OpenAI-compatible server instead, pass `-backend openai`. See [Drafting with `init`](/docs/cli-reference#diffora-init).

Treat the draft as a starting point to correct, not a finished file. `init` checks it and asks the model to fix problems up to two times. The exit code tells you how it went: `0` means it wrote `.diffora/stations.yaml` with no errors, `1` means errors remain, so it saved the draft as `.diffora/stations.draft.yaml` and did not write `stations.yaml`, and `2` means it could not run.

## 3. Check it

```sh
diffora check -C /path/to/repo
```

`check` reads the station file and compares it with the files in the repository. Errors, such as a file claimed by two stations, must be fixed. Warnings, such as a file no station owns, are fine for now. Open `.diffora/stations.yaml` and correct anything the LLM guessed: guesses are marked `# TODO(confirm)`.

## 4. Open a pull request as a map

For a public GitHub PR, with the [GitHub CLI](https://cli.github.com) (`gh`) signed in:

```sh
diffora view 123 -C /path/to/repo -open
```

This fetches the PR, builds the review and opens the page. To work from the browser instead, run the server:

```sh
diffora serve
```

Open `http://127.0.0.1:8080`, paste a pull request link, and Diffora opens it. You can also take any GitHub PR link and swap `github.com` for `127.0.0.1:8080`, keeping the rest of the path.

## 5. Read the review

Start with the review panel: a summary of the PR, its key changes and risks, and a route that suggests what to read first. Follow the route, or open the map to see where the change sits in the system, then click a part to see its files and a file to see the code. [Reading a review](/docs/reading-a-review) explains each part.

## Installation notes

- To build from a clone instead of `go install`, run `go build -o diffora ./cmd/diffora`.
- Call tracing uses tree-sitter, which needs cgo. For a source build, install the Xcode command line tools on macOS, or `build-essential` on Debian and Ubuntu.
- To build without a C compiler, use `go build -tags notreesitter ./cmd/diffora`. Every command works except `scan`.
- `view` and `serve` need `gh` to be signed in, because they ask GitHub whether the pull request exists and is public.

## Common problems

- **"could not find" page for a PR.** The repository is private, the PR does not exist, or `gh` is not signed in. Diffora shows the same page for all three.
- **`check` reports `double-claimed-file`.** Two stations' globs match the same file. Narrow the outer glob. See [Station file](/docs/station-file#globs).
- **Many files shown as Unowned.** The station file does not cover them yet. Add them to a station, or to `hide` if they are not part of the system. See [Reading a review](/docs/reading-a-review#the-unowned-zone).
