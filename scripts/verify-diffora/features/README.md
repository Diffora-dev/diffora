# diffora verification map

This directory is the maintained source for verifying diffora's user-facing behavior. Read this index before driving, then use the matching feature file as the recipe.

## Baseline preconditions

- `eval "$(.claude/skills/verify-diffora/scripts/launch.sh)"` has run in this shell, so `DV_RUN`, `DV_BIN`, `DV_FX` and `DV_EVIDENCE` are set.
- `scripts/doctor.sh` prints only `ok` lines.
- The fixture `$DV_FX` is untouched: branches `main` and `pr`, clean working tree (`git -C $DV_FX status --short` prints nothing). A recipe that changes it restores it, or you rerun `launch.sh`.
- `DV_NODE_MODULES=$HOME/.cache/diffora-verify/node/node_modules` for `page.mjs`.
- Never drive a `diffora serve` or `view -edit` this run did not start.

## Driving conventions

- Run the binary as `$DV_BIN`, never a `diffora` on `PATH`: that one may be an old Homebrew build.
- Pass `-no-stories` to `map`, `view` and `serve` unless the feature is the LLM route itself.
- Prefer accessible names and visible labels with `page.mjs`; never coordinates.
- Commands are literal; keep flags and quoted names unchanged.

## Proof and skip reporting

- CLI proof: the command, stdout, stderr and exit code in one transcript under `$DV_EVIDENCE`.
- Page proof: `page.mjs` PNGs (read the one where the behavior shows) and its JSON with zero errors.
- File side effects: a second, read-only view of what was written (`ls -l`, `git diff`).
- Name evidence `<feature-id>-<what>` and record the entry point used.
- Report an unreachable path with the attempted command and the unmet precondition. Do not report it as verified through a different path.

## Feature entry contract

Each feature file has an H1 and one paragraph, then exactly four H2s in order: `Sub-features`, `How to get to it (user POV)`, `Driving it with <harness>` (starting with `Preconditions:`), `Gotchas`.

## Features

- [Check a station file](./station-check.md): `diffora check`, warnings vs errors, exit codes, `-sha`.
- [Match a PR to stations](./pr-match.md): `diffora match`, text and `-json`, unowned files, crossed lines.
- [Map page](./map-page.md): `diffora map` output in a browser: route, map levels, Classic Diff, Before/After, Unowned zone.
- [Serve home and docs](./serve-home-docs.md): `diffora serve` home page, `/docs`, `/llms.txt`, GitHub-style redirects.
- [GitHub PR views](./github-pr.md): `view`, `view -edit`, PR pages under `serve`, comments. Needs GitHub and `gh`; not offline.
