# Diffora

[![CI](https://github.com/Diffora-dev/diffora/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Diffora-dev/diffora/actions/workflows/ci.yml?query=branch%3Amain)

**Diffora turns a pull request into a map of your system with the changed parts lit up, plus a written review that tells you what to read first.**

![A Diffora review of a pull request: the summary and risks beside a map of the repository, then a step-by-step route through the changes](docs/images/map.gif)

**[▶ Try the live demo](https://diffora-dev.github.io/diffora/pr-10.html)**: Diffora reviewing one of its own pull requests, in your browser. [More demos](https://diffora-dev.github.io/diffora/)

## Try it

```bash
brew install Diffora-dev/tap/diffora

git clone https://github.com/Diffora-dev/diffora && cd diffora
diffora view https://github.com/Diffora-dev/diffora/pull/10 -open
```

No setup step: if the repository has no station file (the short YAML file that names the parts of your system), `view` has an LLM draft one, then builds the page. To try your own code, run it inside a clone of your repository with one of its PR links.

You need:

- the [GitHub CLI](https://cli.github.com), signed in (`gh auth login`)
- [Claude Code](https://claude.com/claude-code), signed in, or `ANTHROPIC_API_KEY` set

The first run on a repository takes a minute or two, most of it the LLM. Homebrew installs a prebuilt binary on macOS and Linux. Without Homebrew, [download one](docs/quickstart.md#1-install).

## Why

Agents put more code into a pull request than a person can read line by line, and a diff is a flat list of files in alphabetical order. Diffora shows you where to spend your review time:

- **A written review:** summary, key changes, risks, decisions and a recommendation.
- **A route:** the order to read the changes in, one stop at a time.
- **A map:** which parts of the system the PR touches, and what connects to them. Zoom from the whole repository down to the changed lines.
- **Callers and callees:** traced for TypeScript, Python, Java and Go.
- **One HTML file:** open it, attach it to the PR or send it to a reviewer. It needs no server.

## Docs

- [Quickstart](docs/quickstart.md)
- [Reading a review](docs/reading-a-review.md): the panels, the route and the map
- [Viewing a pull request](docs/viewing-a-pr.md): local branches, GitHub PRs, `diffora serve`, comments
- [Station file](docs/station-file.md)
- [CLI reference](docs/cli-reference.md): every command, flag and config key
- [Agent guide](docs/agent-guide.md)
- [Development](docs/development.md): tests and code layout
- [Roadmap](ROADMAP.md): ideas that are not built

## Contributing

Have an idea or feedback? [Open an issue](https://github.com/Diffora-dev/diffora/issues/new/choose) or start a [discussion](https://github.com/Diffora-dev/diffora/discussions).

See [CONTRIBUTING.md](CONTRIBUTING.md). A new language parser is the easiest place to start. Report security problems privately: [SECURITY.md](SECURITY.md). Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md). Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
