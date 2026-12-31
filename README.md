# Diffora

[![CI](https://github.com/Diffora-dev/diffora/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Diffora-dev/diffora/actions/workflows/ci.yml?query=branch%3Amain)

**Diffora turns a pull request into a map of your system with the changed parts lit up, plus a written review that tells you what to read first.**

![A Diffora review of a pull request: the summary and risks beside a map of the repository, then a step-by-step route through the changes](docs/images/map.gif)

## Try it with no install

Take any pull request on a public GitHub repository and replace `github.com` with `www.diffora.dev` in its URL:

```
https://github.com/Diffora-dev/diffora/pull/60
https://www.diffora.dev/Diffora-dev/diffora/pull/60
```

**[▶ Open the demo](https://www.diffora.dev/Diffora-dev/diffora/pull/60)**: Diffora reviewing one of its own pull requests, in your browser. This works for open source (public) repositories only.

If it's useful, a ⭐ helps other reviewers find it.

## Link every pull request to its map

Add this as `.github/workflows/pr-link.yml` in a public repository. Each new pull request gets one comment with its map link, edited in place when the workflow runs again. It checks out no code and can only write pull request comments.

```yaml
name: pr-link

on:
  pull_request_target:
    types: [opened, reopened]

permissions:
  pull-requests: write

jobs:
  comment:
    runs-on: ubuntu-latest
    steps:
      - name: Comment the Diffora link
        env:
          GH_TOKEN: ${{ github.token }}
          GH_REPO: ${{ github.repository }}
          PR: ${{ github.event.pull_request.number }}
        run: |
          gh pr comment "$PR" --edit-last --create-if-none \
            --body "View this PR as a map: https://www.diffora.dev/${GH_REPO}/pull/${PR}"
```

Without a station file in your repository, the page may show no map. See [Link every pull request to its map](docs/quickstart.md#link-every-pull-request-to-its-map) for what the page shows without one and how to add it.

## Run it locally

```bash
brew install Diffora-dev/tap/diffora

git clone https://github.com/Diffora-dev/diffora && cd diffora
diffora view https://github.com/Diffora-dev/diffora/pull/60 -open
```

Run `diffora view` inside a clone of the PR's repository. The page takes from half a minute to a couple of minutes, most of it the LLM. To try your own code, run it inside a clone of your repository with one of its PR links. If the repository has no [station file](docs/station-file.md) (the short YAML file that names the parts of your system), `view` has an LLM draft one first, then builds the page.

You need:

- the [GitHub CLI](https://cli.github.com), signed in (`gh auth login`)
- an LLM: [Claude Code](https://claude.com/claude-code) signed in, `ANTHROPIC_API_KEY` set, or an OpenAI-compatible server (`-backend openai`), to draft a missing station file and write the review

For other install options, see the [Quickstart](docs/quickstart.md).

## Run it in Docker, for private repositories

```bash
git clone https://github.com/Diffora-dev/diffora && cd diffora
GH_TOKEN=$(gh auth token) ANTHROPIC_API_KEY=sk-ant-… docker compose up
```

Open http://localhost:8080 and paste a PR link, public or private. With a Claude subscription, pass `CLAUDE_CODE_OAUTH_TOKEN` instead of the API key. See [Self-hosting](docs/self-hosting.md).

## Why

Agents put more code into a pull request than a person can read line by line, and a diff is a flat list of files in alphabetical order. Diffora shows you where to spend your review time:

- **A written review:** summary, key changes, risks, decisions and a recommendation.
- **A route:** the order to read the changes in, one stop at a time.
- **A map:** which parts of the system the PR touches, and what connects to them. Zoom from the whole repository down to the changed lines.
- **Callers and callees:** traced for TypeScript, Python, Java, Go and C# (static calls and named constructors).
- **One HTML file:** open it, attach it to the PR or send it to a reviewer. It needs no server.

## Docs

- [Quickstart](docs/quickstart.md)
- [Self-hosting](docs/self-hosting.md): run it in Docker for your private repositories
- [Reading a review](docs/reading-a-review.md): the panels, the route and the map
- [Viewing a pull request](docs/viewing-a-pr.md): local branches, GitHub PRs, `diffora serve`, comments
- [Station file](docs/station-file.md)
- [CLI reference](docs/cli-reference.md): every command, flag and config key
- [Agent guide](docs/agent-guide.md)
- [Development](docs/development.md): tests and code layout
- [Roadmap](ROADMAP.md): ideas that are not built

## Contributing

Have an idea or feedback? [Open an issue](https://github.com/Diffora-dev/diffora/issues/new/choose) or start a [discussion](https://github.com/Diffora-dev/diffora/discussions).

See [CONTRIBUTING.md](CONTRIBUTING.md). A new language parser is the easiest place to start: Rust, C# and JavaScript are open [good first issues](https://github.com/Diffora-dev/diffora/labels/good%20first%20issue). Report security problems privately: [SECURITY.md](SECURITY.md). Everyone taking part follows the [Code of Conduct](CODE_OF_CONDUCT.md). Changes are listed in [CHANGELOG.md](CHANGELOG.md).

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
