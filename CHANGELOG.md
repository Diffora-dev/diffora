# Changelog

**Release notes are generated automatically.** Every `v*` tag creates a
[GitHub release](https://github.com/Diffora-dev/diffora/releases) whose notes
list the merged pull requests by title. That list is the complete record.

This file is the short, hand-written version: what a user would notice, and any
breaking change to `pkg/`, the station file or the command line. Versions follow
[Semantic Versioning](https://semver.org); before 1.0, a minor version may break
things.

## Unreleased

### Added

- `-backend openai` for OpenAI-compatible chat completion APIs, including local model servers
  (`OPENAI_API_KEY`, `OPENAI_BASE_URL`, and a required `-model`). It is never picked by `auto`.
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

### Fixed

- Broken station files are repaired instead of stopping the build.

## [0.1.0] - 2026-12-01

First tagged release.

### Added

- `init`, `check`, `match`, `map`, `view`, `serve`, `scan`, `stats` and `verify`.
- Call tracing for TypeScript, Python, Java and Go.
- Pull request comments and reviews synced with GitHub.
- Docs served at `/docs`, with `/llms.txt` for agents.
- Homebrew install: `brew install Diffora-dev/tap/diffora`.

[0.1.0]: https://github.com/Diffora-dev/diffora/releases/tag/v0.1.0
