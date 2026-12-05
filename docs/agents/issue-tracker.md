# Issue tracker: Kanzo for work, GitHub for outside requests

Work tasks for this repo live on the local Kanzo board, project `diffora`. Agents use the Kanzo MCP tools (`list_tasks`, `get_task`, `next_task`, `create_task`, `update_task`). GitHub issues are only where people outside the project send bugs and feature requests.

## Kanzo: where the work is

- **Create a task**: `create_task` with `project: "diffora"`, a title, a Markdown description with acceptance criteria, tags (`bug`, `security`, `web`, `test`, `simplification`, ...) and a priority (P0 highest to P3).
- **Read a task**: `get_task` with an id like `diffora#12`; it returns the comments too.
- **List tasks**: `list_tasks` with `project: "diffora"` and a `filter` such as `tag:bug -status:done` or `is:waiting`.
- **Take the next task**: `next_task` with `project: "diffora"`. It takes the top `todo` task, P0 first, and moves it to `doing`.
- **Blocking**: `waits_on` on the dependent task, like `diffora#1, diffora#3`. `next_task` skips a task until everything it waits on is done.
- **Comment, retag, move**: `update_task` with `comment`, `tags`, `status`. A handoff comment says Completed, Remaining, Verified, Next step.
- **Hand off**: when you finish or get stuck, move the task to `review` with `escalated: true` and a comment. Put the PR link in `url`.
- **Never** set a task to `done` and never work on a `human` task. Those are the user's.

Problems found while working on something else (for example during QA) become new Kanzo tasks tagged `source:qa`, never GitHub issues.

## GitHub issues: outside requests only

Outside users file bugs and feature requests as GitHub issues in Diffora-dev/diffora. Read them with `gh issue view <number> --json number,title,body,labels,comments` and `gh issue list`. Do not file new GitHub issues for work.

The user decides which outside issues to accept and copies them into Kanzo with a link to the issue. A PR for such a task includes `Fixes #<number>` so that merging it closes the issue.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

GitHub shares one number space across issues and PRs, so a bare `#42` may be either: resolve with `gh pr view 42` and fall back to `gh issue view 42`. Kanzo ids always carry the project, like `diffora#42`.

## When a skill says "publish to the issue tracker"

Create a Kanzo task in project `diffora`.

## When a skill says "fetch the relevant ticket"

`get_task` for a Kanzo id (`diffora#12`); `gh issue view` for a GitHub issue number.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single Kanzo task with child tasks as tickets.

- **Map**: a task tagged `wayfinder:map`, holding the Notes / Decisions-so-far / Fog in its description.
- **Child ticket**: a task tagged `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`) plus `map-<map number>`, with `Part of diffora#<map>` at the top of its description.
- **Blocking**: `waits_on`, as above.
- **Frontier query**: `list_tasks` with `filter: "tag:map-<map number> status:todo"`. Drop any that `is:waiting`. The first in board order wins.
- **Claim**: move it to `doing` with `update_task`, the session's first write.
- **Resolve**: comment the answer, move it to `review`, then add a context pointer (gist + id) to the map's Decisions-so-far.
