# GitHub PR views

`diffora view <PR>` fetches a GitHub pull request and builds the map page for it (running `init` first if the repo has no station file); `view -edit` serves that page on 127.0.0.1 so the user can give unowned files an owner and edit the review; `diffora serve` builds the same page at `/owner/repo/pull/N` for public repos; served pages read and post the PR's GitHub comments as the user's `gh` login.

## Sub-features

- `view-page` writes or opens the map page for a PR number or URL.
- `view-edit-assign` drags an unowned file onto a station (or uses `Give an owner…`), previews the station-file change, saves it, rebuilds the page, and offers `Undo`.
- `serve-pr` shows the opening state, clones into the cache, builds the page and reloads into it; `?refresh=1` rebuilds.
- `serve-private` shows the same "could not find" page for a private repo as for a missing one.
- `comments` lists, posts and replies to PR comments and submits a review from Classic Diff.

## How to get to it (user POV)

- `diffora view 123 -open`, `diffora view <PR URL> -edit`.
- `diffora serve`, paste a PR link on the home page, or open `http://127.0.0.1:<port>/<owner>/<repo>/pull/<n>`.
- In a served page: `Comment on PR`, `+` on a diff line, `Submit review`, the panel's `Edit` button.

## Driving it with page.mjs, curl and gh

Preconditions:

- `gh auth status` succeeds, and network access to github.com.
- A **public** repo and PR that is safe to read. For anything that writes (comments, reviews), a PR in a repo the user owns and has said may be written to. Ask the user before posting anything to GitHub: comments and reviews are public and immediate.
- For `view` on a repo without a station file, and for `serve` without `-no-stories`, an LLM backend (`claude` CLI login or `ANTHROPIC_API_KEY`); prefer a repo that already has `.diffora/stations.yaml` and keep `-no-stories`.
- Run `view` from a clone inside `$DV_RUN/work` (e.g. `gh repo clone <owner>/<repo> "$DV_RUN/work/<repo>"`), never from the user's own checkouts: `view -edit` saves to the clone's station file.

- **Serve a public PR.** With `serve-up.sh` running, run `node $S/page.mjs "$DV_URL/<owner>/<repo>/pull/<n>" "$DV_EVIDENCE/serve-pr" wait:30000 "text:files changed"`. The first screenshot shows the opening state; the last shows the map. `ls "$DV_RUN/work/serve-cache"` shows the clone.
- **View.** Run `$DV_BIN view <n> -C "$DV_RUN/work/<repo>" -no-stories -out "$DV_EVIDENCE/view.html"`, then drive it as in map-page.md.
- **Edit mode.** Run `$DV_BIN view <n> -C "$DV_RUN/work/<repo>" -no-stories -edit` in the background; it prints `the page is editable at http://127.0.0.1:<port>`. Drive `Give an owner…`, save, then prove with `git -C "$DV_RUN/work/<repo>" diff .diffora/stations.yaml` and `$DV_BIN check -C "$DV_RUN/work/<repo>"`. Stop it by its pid.
- **Proof.** Screenshots of each state, the `git diff` of any saved station file, and for comments the `gh api` read-back of what was posted.

## Gotchas

- None of this is covered by the offline fixture. If the preconditions are not met, report each sub-feature as not verified, with the missing precondition; do not cite the offline map page as proof.
- `serve` answers a private repo with the not-found page on purpose. A not-found page for a private repo is a pass, not a failure.
- Writes are accepted only from the page the same process served. A `curl -X POST` to `/api/edit/...` is rejected and is not a user path anyway.
- Comment drafts (`Add to review`) live in the browser's storage; a fresh `page.mjs` run starts with none.
