# diffora — notes for foreman's workers

foreman (super-board on a Kanzo board) builds, tests and reviews diffora tasks. Read these
before changing anything:

- `CLAUDE.md`: agent rules for this repo.
- `docs/development.md`: how to build and test; `CONTRIBUTING.md` for how changes land.
- `docs/agents/issue-tracker.md`: work lives on the local Kanzo board, project `diffora`.
  GitHub issues are only outside reports.
- `docs/agents/domain.md` and `GLOSSARY.md`: the words this project uses.

## Checks

`bash scripts/verify.sh` runs every check CI runs (Go, web, template). Run a group alone while
working (`bash scripts/verify.sh go`), and the whole script before handing off.

## Cards

- A card is a Kanzo task such as `diffora#20`, not a GitHub issue. Read and write it with
  `.claude/bin/super-board-issue.sh`; never `gh issue`.
- Name it in commits and PR bodies with the lines from
  `.claude/bin/super-board-card.sh --config .claude/super-board/configs/diffora.json ref <N>`.
  Never write `Closes #N` for a Kanzo number.

## Merging

The user merges every PR and sets tasks to done. A finished card goes to Done, which on Kanzo
is `review` with escalated set and the PR in its url, plus a comment saying what was done and
how it was verified.
